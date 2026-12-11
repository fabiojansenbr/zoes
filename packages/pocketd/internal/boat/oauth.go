package boat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ClientID is Zoes' Boat OAuth app, a public client. ZOES_BOAT_CLIENT_ID overrides it.
const ClientID = "boatapp_iWlKbNxjfO3XDeQ3qw7cNrkf"

// DefaultOAuthBase is where Boat's authorize, token and revoke endpoints live.
const DefaultOAuthBase = "https://boat.dev/api/boat/oauth2"

// Scopes are what Zoes asks for; the user may untick any.
var Scopes = []string{"account.read", "sandbox.read", "sandbox.create", "sandbox.resume", "sandbox.stop", "sandbox.delete", "ssh"}

// Missing is what of need the granted scope list lacks.
func Missing(granted string, need ...string) []string {
	have := strings.Fields(granted)
	var out []string
	for _, s := range need {
		if !contains(have, s) {
			out = append(out, s)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// OAuth is Boat's OAuth 2 endpoints for one client: authorization code with PKCE, no client secret.
type OAuth struct {
	ClientID string
	Base     string
	HTTP     *http.Client
}

// NewOAuth uses the client id from ZOES_BOAT_CLIENT_ID, or ClientID. A base of "" is Boat's.
func NewOAuth(base string) OAuth {
	if base == "" {
		base = DefaultOAuthBase
	}
	id := ClientID
	if env := os.Getenv("ZOES_BOAT_CLIENT_ID"); env != "" {
		id = env
	}
	return OAuth{ClientID: id, Base: strings.TrimRight(base, "/"), HTTP: noRedirects()}
}

// noRedirects refuses redirects, which would replay a token at another host.
func noRedirects() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// AuthorizeURL is where the browser goes to let Zoes in.
func (o OAuth) AuthorizeURL(redirect, state, challenge string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {o.ClientID},
		"redirect_uri":          {redirect},
		"scope":                 {strings.Join(Scopes, " ")},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return o.Base + "/authorize?" + q.Encode()
}

// Challenge is the S256 PKCE challenge of verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Random is n random bytes as URL-safe text, for a PKCE verifier or a state.
func Random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Tokens is what the token endpoint gives.
type Tokens struct {
	Access  string
	Refresh string
	Scope   string
	// Lifetime is how long Access works from now.
	Lifetime time.Duration
}

// TokenError is a refusal from the token endpoint, holding Boat's error code and never its body.
type TokenError struct {
	Status int
	Code   string
}

func (e *TokenError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("boat token: %d %s", e.Status, e.Code)
	}
	return fmt.Sprintf("boat token: %d", e.Status)
}

// Dead is a refresh token Boat won't take again, so the user has to sign in again.
func (e *TokenError) Dead() bool { return e.Code == "invalid_grant" }

// Exchange trades the code from the redirect for tokens.
func (o OAuth) Exchange(ctx context.Context, code, redirect, verifier string) (Tokens, error) {
	return o.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}, "client_id": {o.ClientID}})
}

// Refresh trades refresh for new tokens, after which refresh is no good.
func (o OAuth) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	return o.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {o.ClientID}})
}

// Revoke tells Boat the refresh token is done with.
func (o OAuth) Revoke(ctx context.Context, refresh string) error {
	_, err := o.post(ctx, "/revoke", url.Values{"token": {refresh}, "client_id": {o.ClientID}})
	return err
}

func (o OAuth) token(ctx context.Context, form url.Values) (Tokens, error) {
	raw, err := o.post(ctx, "/token", form)
	if err != nil {
		return Tokens{}, err
	}
	var out struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		Scope     string `json:"scope"`
		ExpiresIn int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Access == "" || out.Refresh == "" {
		return Tokens{}, errors.New("boat token: unreadable answer")
	}
	return Tokens{Access: out.Access, Refresh: out.Refresh, Scope: out.Scope, Lifetime: time.Duration(out.ExpiresIn) * time.Second}, nil
}

func (o OAuth) post(ctx context.Context, path string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", o.Base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(raw, &e)
		if !codePattern.MatchString(e.Error) {
			e.Error = ""
		}
		return nil, &TokenError{Status: resp.StatusCode, Code: e.Error}
	}
	return raw, nil
}

// parseAccount names the account from a /me answer: its login, else its display name, else its email.
func parseAccount(raw []byte) string {
	var out struct {
		User struct {
			Login       string `json:"login"`
			DisplayName string `json:"displayName"`
			Email       string `json:"email"`
		} `json:"user"`
	}
	json.Unmarshal(raw, &out)
	for _, v := range []string{out.User.Login, out.User.DisplayName, out.User.Email} {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
