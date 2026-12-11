// Package boattest is a fake Boat API for tests: sandboxes in memory, with the states and answers the client acts on.
package boattest

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
)

// ClientID is the OAuth app the fake knows.
const ClientID = "boatapp_test"

// AllScopes is what the fake's consent screen grants when Grant is empty.
const AllScopes = "account.read sandbox.read sandbox.create sandbox.resume sandbox.stop sandbox.delete ssh"

type Sandbox struct {
	ID, Name, State, Type string
	Labels                map[string]string
	Keys                  []string
}

type Server struct {
	*httptest.Server
	// Key is a bearer that always works, for tests that don't sign in.
	Key string
	// Access is what sshkey answers, with the sandbox's id put into HostKey.
	IP, Endpoint, User string
	// HostKey replaces the host key Authorize reports when set.
	HostKey string
	// Trial refuses a sandbox without an auto-stop of TrialTTL or less, as Boat's free trial does.
	Trial     bool
	TTLs      []any
	mu        sync.Mutex
	sandboxes map[string]*Sandbox
	order     []string
	Calls     []string
	pending   bool

	// Grant is the scope the consent screen gives, whatever was asked; empty gives what was asked.
	Grant string
	// Deny makes the consent screen refuse.
	Deny bool
	// Login names the account /me answers for.
	Login string
	// Reused counts refreshes with a token that had already been rotated, which Boat answers by disconnecting the app.
	Reused int
	// OAuthCalls is each call to the OAuth endpoints, as "grant_type" or the endpoint's name.
	OAuthCalls []string
	oauth      oauthState
}

const TrialTTL = 7200

func New(key string) *Server {
	s := &Server{Key: key, IP: "127.0.0.1", User: "user", Login: "zoes-tester", sandboxes: map[string]*Sandbox{}}
	s.oauth = oauthState{codes: map[string]grant{}, access: map[string]string{}, refresh: map[string]string{}, rotated: map[string]bool{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// OAuthBase is the OAuth endpoints' base url.
func (s *Server) OAuthBase() string { return s.URL + "/api/boat/oauth2" }

// APIBase is the sandbox API's base url.
func (s *Server) APIBase() string { return s.URL + "/api/v1" }

type grant struct {
	challenge, redirect, scope string
}

type oauthState struct {
	codes map[string]grant
	// access and refresh map each live token to its scope.
	access, refresh map[string]string
	rotated         map[string]bool
	n               int
}

// Revoked is whether no refresh token of the account works any more.
func (s *Server) Revoked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.oauth.refresh) == 0
}

// Scope is the scope of the live refresh token, or "" with none.
func (s *Server) Scope() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, scope := range s.oauth.refresh {
		return scope
	}
	return ""
}

// Browse follows an authorize url as a browser would, through the consent screen to the redirect, and says what the
// redirect's server answered.
func (s *Server) Browse(authorizeURL string) (status int, body string, err error) {
	resp, err := http.Get(authorizeURL)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), nil
}

// Hold leaves the next created or resumed sandboxes starting until Settle.
func (s *Server) Hold() { s.mu.Lock(); s.pending = true; s.mu.Unlock() }

func (s *Server) Settle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = false
	for _, b := range s.sandboxes {
		if b.State == "provisioning" {
			b.State = "ready"
		}
	}
}

func (s *Server) Get(id string) (Sandbox, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.sandboxes[id]
	if !ok {
		return Sandbox{}, false
	}
	return *b, true
}

func (s *Server) SetState(id, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sandboxes[id].State = state
}

func (s *Server) CallList() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.Calls...)
}

func fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"ok": false, "type": "sandbox.error", "status": status, "code": code,
		"error": map[string]any{"code": code, "message": code, "status": status}})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) wire(b *Sandbox) map[string]any {
	return map[string]any{"id": b.ID, "name": b.Name, "state": b.State, "type": b.Type, "labels": b.Labels, "desktopAvailable": false, "snapshotAvailable": true}
}

// needs is the scope each call takes of a signed-in token.
func needs(method string, parts []string) string {
	switch {
	case parts[0] == "me":
		return "account.read"
	case parts[0] == "sandboxes" && len(parts) == 1 && method == "POST":
		return "sandbox.create"
	case parts[0] == "sandboxes" && len(parts) == 2 && method == "GET":
		return "sandbox.read"
	case parts[0] == "sandboxes" && len(parts) == 2 && method == "DELETE":
		return "sandbox.delete"
	case parts[0] == "sandboxes" && len(parts) == 3 && parts[2] == "sshkey":
		return "ssh"
	case parts[0] == "sandboxes" && len(parts) == 3 && parts[2] == "stop":
		return "sandbox.stop"
	case parts[0] == "sandboxes" && len(parts) == 3 && parts[2] == "resume":
		return "sandbox.resume"
	}
	return ""
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/boat/oauth2/") {
		s.serveOAuth(w, r)
		return
	}
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	scope, signedIn := s.oauth.access[bearer]
	if bearer == "" || bearer != s.Key && !signedIn {
		fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	s.Calls = append(s.Calls, r.Method+" "+r.URL.Path)
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 || parts[0] != "api" || parts[1] != "v1" {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	parts = parts[2:]
	if need := needs(r.Method, parts); signedIn && bearer != s.Key && need != "" && !strings.Contains(" "+scope+" ", " "+need+" ") {
		fail(w, http.StatusForbidden, "scope_missing")
		return
	}
	var in map[string]any
	json.NewDecoder(r.Body).Decode(&in)
	switch {
	case r.Method == "GET" && parts[0] == "me":
		reply(w, 200, map[string]any{"ok": true, "type": "user.info", "user": map[string]any{"id": "u_1", "login": s.Login, "email": nil, "displayName": "Zoes Tester"}})
	case r.Method == "GET" && parts[0] == "limits":
		plan, billing := "plan_20", "active"
		if s.Trial {
			plan = "trial"
		}
		reply(w, 200, map[string]any{"ok": true, "sandboxPlanKey": plan, "wallet": map[string]any{"balanceDollars": 14.8},
			"activeSandboxes": len(s.order), "maxActiveSandboxes": 2, "canStart": true, "billingStatus": billing})
	case r.Method == "POST" && len(parts) == 1 && parts[0] == "sandboxes":
		id := fmt.Sprintf("bx_%08d", len(s.order)+2)
		labels := map[string]string{}
		if l, ok := in["labels"].(map[string]any); ok {
			for k, v := range l {
				labels[k], _ = v.(string)
			}
		}
		typ, _ := in["type"].(string)
		if typ == "" {
			typ = "default"
		}
		ttl, ok := in["ttlSeconds"]
		if s.Trial {
			if n, _ := ttl.(float64); n < 1 || n > TrialTTL {
				fail(w, 400, "trial_auto_stop_required")
				return
			}
		} else if !ok || ttl != nil {
			fail(w, 400, "test_wants_no_autostop")
			return
		}
		s.TTLs = append(s.TTLs, ttl)
		name, _ := in["name"].(string)
		b := &Sandbox{ID: id, Name: name, State: s.started(), Type: typ, Labels: labels}
		s.sandboxes[id] = b
		s.order = append(s.order, id)
		reply(w, 202, map[string]any{"status": "provisioning", "ttlSeconds": nil, "sandbox": s.wire(b)})
	case parts[0] == "sandboxes" && len(parts) >= 2:
		b, ok := s.sandboxes[parts[1]]
		if !ok {
			fail(w, 404, "sandbox_not_found")
			return
		}
		switch {
		case r.Method == "GET" && len(parts) == 2:
			reply(w, 200, map[string]any{"type": "sandbox.info", "sandbox": s.wire(b)})
		case r.Method == "DELETE" && len(parts) == 2:
			if r.Header.Get("X-Ascii-Confirm-Delete") != b.ID {
				fail(w, 409, "confirm_delete")
				return
			}
			delete(s.sandboxes, b.ID)
			reply(w, 202, map[string]any{"ok": true})
		case r.Method == "POST" && parts[2] == "sshkey":
			if b.State != "ready" && b.State != "running" && b.State != "idle" {
				fail(w, 400, "machine_not_running")
				return
			}
			key, _ := in["key"].(string)
			b.Keys = append(b.Keys, key)
			reply(w, 200, map[string]any{"success": true, "machineIp": s.IP, "sshUser": s.User, "sshEndpoint": nilIfEmpty(s.Endpoint), "hostKey": cmp.Or(s.HostKey, "ssh-ed25519 HOSTKEY"+b.ID)})
		case r.Method == "POST" && parts[2] == "stop":
			b.State = "archived"
			reply(w, 202, map[string]any{"id": b.ID, "status": "archiving"})
		case r.Method == "POST" && parts[2] == "resume":
			b.State = s.started()
			reply(w, 202, map[string]any{"id": b.ID, "status": b.State})
		default:
			fail(w, 404, "not_found")
		}
	default:
		fail(w, 404, "not_found")
	}
}

func (s *Server) started() string {
	if s.pending {
		return "provisioning"
	}
	return "ready"
}

func nilIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func oauthError(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]any{"error": code, "error_description": code})
}

func (s *Server) serveOAuth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch strings.TrimPrefix(r.URL.Path, "/api/boat/oauth2/") {
	case "authorize":
		s.OAuthCalls = append(s.OAuthCalls, "authorize")
		q := r.URL.Query()
		redirect, err := url.Parse(q.Get("redirect_uri"))
		if err != nil || redirect.Host == "" || q.Get("response_type") != "code" || q.Get("client_id") != ClientID || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
			http.Error(w, "bad authorize request", http.StatusBadRequest)
			return
		}
		out := redirect.Query()
		out.Set("state", q.Get("state"))
		out.Set("iss", s.URL)
		if s.Deny {
			out.Set("error", "access_denied")
		} else {
			s.oauth.n++
			code := fmt.Sprintf("code_%d", s.oauth.n)
			s.oauth.codes[code] = grant{q.Get("code_challenge"), q.Get("redirect_uri"), cmp.Or(s.Grant, q.Get("scope"))}
			out.Set("code", code)
		}
		redirect.RawQuery = out.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	case "token":
		r.ParseForm()
		s.OAuthCalls = append(s.OAuthCalls, r.PostForm.Get("grant_type"))
		if r.PostForm.Get("client_id") != ClientID {
			oauthError(w, 401, "invalid_client")
			return
		}
		var scope string
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			g, ok := s.oauth.codes[r.PostForm.Get("code")]
			delete(s.oauth.codes, r.PostForm.Get("code"))
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if !ok || g.redirect != r.PostForm.Get("redirect_uri") || g.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
				oauthError(w, 400, "invalid_grant")
				return
			}
			scope = g.scope
		case "refresh_token":
			old := r.PostForm.Get("refresh_token")
			var ok bool
			if scope, ok = s.oauth.refresh[old]; !ok {
				if s.oauth.rotated[old] {
					s.Reused++
					s.oauth.access, s.oauth.refresh = map[string]string{}, map[string]string{}
				}
				oauthError(w, 400, "invalid_grant")
				return
			}
			delete(s.oauth.refresh, old)
			s.oauth.rotated[old] = true
			s.oauth.access = map[string]string{}
		default:
			oauthError(w, 400, "unsupported_grant_type")
			return
		}
		s.oauth.n++
		access, refresh := fmt.Sprintf("boat_at_%d", s.oauth.n), fmt.Sprintf("boatrt_%d", s.oauth.n)
		s.oauth.access[access], s.oauth.refresh[refresh] = scope, scope
		reply(w, 200, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 3600, "refresh_token": refresh, "scope": scope})
	case "revoke":
		r.ParseForm()
		s.OAuthCalls = append(s.OAuthCalls, "revoke")
		delete(s.oauth.refresh, r.PostForm.Get("token"))
		s.oauth.access = map[string]string{}
		reply(w, 200, map[string]any{})
	default:
		http.NotFound(w, r)
	}
}
