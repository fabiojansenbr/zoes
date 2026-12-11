// Package boat is a client for Boat's sandbox API (https://docs.boat.dev), signed in with Boat's OAuth.
package boat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const DefaultBase = "https://boat.dev/api/v1"

// Label marks the sandboxes Zoes made, so they can be told apart in the user's Boat account.
const Label = "zoes"

// State is what a sandbox is doing, folded from Boat's states into the four Zoes acts on.
type State string

const (
	Starting State = "starting"
	Running  State = "running"
	Stopped  State = "stopped"
	Failed   State = "failed"
)

// fold maps Boat's sandbox states; a stopping sandbox counts as stopped, since ssh to it is already going away.
func fold(s string) State {
	switch s {
	case "ready", "idle", "running":
		return Running
	case "archiving", "archived":
		return Stopped
	case "error", "cancelled":
		return Failed
	}
	return Starting
}

// codePattern is the shape of a Boat error code; anything else is dropped, so a body echoing a token never reaches a log.
var codePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

// Error is an answer the client doesn't act on, holding Boat's error code and never its body.
type Error struct {
	Op     string
	Status int
	Code   string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("boat %s: %d %s", e.Op, e.Status, e.Code)
	}
	return fmt.Sprintf("boat %s: %d", e.Op, e.Status)
}

// NotReady is true for the answers Boat gives a sandbox that is still starting or restoring, which a retry gets past.
func NotReady(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	switch e.Code {
	case "machine_not_running", "sandbox_starting", "sandbox_not_ready", "sandbox_restoring", "sandbox_securing":
		return true
	}
	return false
}

// Unauthorized is a login Boat refused, or no login.
func Unauthorized(err error) bool {
	var e *Error
	return errors.Is(err, ErrSignedOut) || errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

// Forbidden is a call Boat refused for the login's scope.
func Forbidden(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusForbidden
}

type Client struct {
	Base   string
	Tokens TokenSource
	HTTP   *http.Client
}

// New refuses redirects, which would replay the token at another host.
func New(base string, tokens TokenSource) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Tokens: tokens, HTTP: noRedirects()}
}

type Sandbox struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Raw   string `json:"state"`
	Type  string `json:"type"`
	Error string `json:"error"`
}

func (s Sandbox) State() State { return fold(s.Raw) }

// Access is how ssh reaches a running sandbox: Endpoint, when set, is a host:port that wins over IP on port 22.
type Access struct {
	IP       string `json:"machineIp"`
	User     string `json:"sshUser"`
	Endpoint string `json:"sshEndpoint"`
	HostKey  string `json:"hostKey"`
}

// Address is where ssh connects.
func (a Access) Address() (host string, port int, err error) {
	if a.Endpoint == "" {
		if a.IP == "" {
			return "", 0, errors.New("boat gave no address for the sandbox")
		}
		return a.IP, 22, nil
	}
	h, p, err := net.SplitHostPort(a.Endpoint)
	n, perr := strconv.Atoi(p)
	if err != nil || perr != nil || n < 1 || n > 65535 || h == "" {
		return "", 0, fmt.Errorf("boat gave a bad ssh endpoint %q", a.Endpoint)
	}
	return h, n, nil
}

// Account is what the signed-in account has left, for the settings line.
type Account struct {
	Plan string `json:"sandboxPlanKey"`
	// Wallet is null on an account with no wallet to run out of.
	Wallet *struct {
		Balance float64 `json:"balanceDollars"`
	} `json:"wallet"`
	BillingStatus string `json:"billingStatus"`
	AccessTier    string `json:"accessTier"`
}

// Balance is the wallet's dollars, or nil when there is no wallet.
func (a Account) Balance() *float64 {
	if a.Wallet == nil {
		return nil
	}
	return &a.Wallet.Balance
}

// Trial is Boat's free trial: the plan is still "trial", or billing says it is under way.
func (a Account) Trial() bool {
	return strings.Contains(strings.ToLower(a.Plan), "trial") || a.AccessTier == "trial" || a.BillingStatus == "trialing"
}

// Account reads the plan and wallet.
func (c *Client) Account(ctx context.Context) (Account, error) {
	var out Account
	err := c.do(ctx, "GET", "/limits", nil, nil, &out)
	return out, err
}

// Name is how the account is called: its login, else its display name, else its email. Needs the account.read scope.
func (c *Client) Name(ctx context.Context) (string, error) {
	var raw json.RawMessage
	if err := c.do(ctx, "GET", "/me", nil, nil, &raw); err != nil {
		return "", err
	}
	return parseAccount(raw), nil
}

// TrialTTL is the longest auto-stop Boat allows during its free trial, in seconds.
const TrialTTL = 7200

// Create starts a sandbox named name that never stops on its own: its pocketd stops it when idle. A trial account
// can't turn auto-stop off, so there the sandbox stops TrialTTL after each start, busy or not.
func (c *Client) Create(ctx context.Context, name, size string) (Sandbox, error) {
	body := map[string]any{"name": name, "ttlSeconds": nil, "labels": map[string]string{Label: "1"}}
	if size != "" {
		body["type"] = size
	}
	var out struct {
		Sandbox Sandbox `json:"sandbox"`
	}
	err := c.do(ctx, "POST", "/sandboxes", body, nil, &out)
	var e *Error
	if errors.As(err, &e) && e.Code == "trial_auto_stop_required" {
		body["ttlSeconds"] = TrialTTL
		err = c.do(ctx, "POST", "/sandboxes", body, nil, &out)
	}
	return out.Sandbox, err
}

func (c *Client) Get(ctx context.Context, id string) (Sandbox, error) {
	var out struct {
		Sandbox Sandbox `json:"sandbox"`
	}
	err := c.do(ctx, "GET", "/sandboxes/"+url.PathEscape(id), nil, nil, &out)
	return out.Sandbox, err
}

// Authorize lets key, an OpenSSH public key, sign in to the sandbox, and says how to reach it. The host key changes on
// every resume, so call it again after one.
func (c *Client) Authorize(ctx context.Context, id string, key []byte) (Access, error) {
	var out Access
	err := c.do(ctx, "POST", "/sandboxes/"+url.PathEscape(id)+"/sshkey", map[string]string{"key": strings.TrimSpace(string(key))}, nil, &out)
	return out, err
}

func (c *Client) Stop(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/sandboxes/"+url.PathEscape(id)+"/stop", map[string]any{}, nil, nil)
}

func (c *Client) Resume(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/sandboxes/"+url.PathEscape(id)+"/resume", map[string]any{}, nil, nil)
}

// Delete removes the sandbox and its disk for good. A sandbox already gone counts as deleted.
func (c *Client) Delete(ctx context.Context, id string) error {
	err := c.do(ctx, "DELETE", "/sandboxes/"+url.PathEscape(id), nil, map[string]string{"X-Ascii-Confirm-Delete": id}, nil)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) do(ctx context.Context, method, path string, in any, headers map[string]string, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	token, err := c.Tokens.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	op := method + " " + strings.SplitN(strings.TrimPrefix(path, "/"), "/", 2)[0]
	if resp.StatusCode/100 != 2 {
		var e struct {
			Code  string `json:"code"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		json.Unmarshal(raw, &e)
		code := e.Code
		if code == "" {
			code = e.Error.Code
		}
		if !codePattern.MatchString(code) {
			code = ""
		}
		return &Error{Op: op, Status: resp.StatusCode, Code: code}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}
