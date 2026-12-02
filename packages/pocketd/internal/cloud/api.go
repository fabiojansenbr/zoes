package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const DefaultAPI = "https://api.zoes.app"

var (
	ErrPending  = errors.New("authorization pending")
	ErrSlowDown = errors.New("polling too fast")
	ErrExpired  = errors.New("the code expired")
	// ErrSignedOut is a 401 from /token: the device was signed out.
	ErrSignedOut = errors.New("signed out of Zoes Cloud")
	// ErrForbidden is a 403 from PUT /machines: another device owns this machine.
	ErrForbidden = errors.New("another device owns this machine")
)

// errorCode is the shape of an OAuth error code. Anything else is dropped, so an api that echoes a token in its
// error can't put one in a log line.
var errorCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// StatusError is an answer the client doesn't act on. It holds the api's error code and never its body, which
// could echo what we sent.
type StatusError struct {
	Op     string
	Status int
	Code   string
}

func (e *StatusError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %d %s", e.Op, e.Status, e.Code)
	}
	return fmt.Sprintf("%s: %d", e.Op, e.Status)
}

// Client speaks the api's JSON. The refresh token goes only in Token's body.
type Client struct {
	Base string
	HTTP *http.Client
}

// NewClient refuses to follow redirects, which would replay a POST body (a refresh token) at another host.
func NewClient(base string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	cp := *hc
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &cp}
}

// ValidBase accepts an http(s) URL with a host.
func ValidBase(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("%q isn't an http(s) URL", base)
	}
	return nil
}

type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
}

type Grant struct {
	RefreshToken string `json:"refresh_token"`
	DeviceID     string `json:"device_id"`
}

// Machine is what the api lists for the account.
type Machine struct {
	HostID    string   `json:"hostId"`
	Name      string   `json:"name"`
	PublicKey string   `json:"publicKey"`
	Addresses []string `json:"addresses"`
	UpdatedAt int64    `json:"updatedAt"`
}

func (c *Client) do(ctx context.Context, method, path, bearer string, in, out any) error {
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
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal(raw, &e)
		if !errorCode.MatchString(e.Error) {
			e.Error = ""
		}
		return &StatusError{Op: method + " " + strings.SplitN(path, "/", 3)[1], Status: resp.StatusCode, Code: e.Error}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) DeviceCode(ctx context.Context, name string) (DeviceCode, error) {
	var dc DeviceCode
	err := c.do(ctx, "POST", "/device/code", "", map[string]string{"kind": "desktop", "name": name}, &dc)
	if err == nil && (dc.DeviceCode == "" || dc.UserCode == "" || dc.VerificationURI == "") {
		err = errors.New("POST device: incomplete answer")
	}
	return dc, err
}

// DeviceToken is ErrPending until the user approves, ErrExpired once the code is gone.
func (c *Client) DeviceToken(ctx context.Context, deviceCode string) (Grant, error) {
	var g Grant
	err := c.do(ctx, "POST", "/device/token", "", map[string]string{"device_code": deviceCode}, &g)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusBadRequest {
		switch se.Code {
		case "authorization_pending":
			return g, ErrPending
		case "slow_down":
			return g, ErrSlowDown
		case "expired_token":
			return g, ErrExpired
		}
	}
	if err == nil && (g.RefreshToken == "" || g.DeviceID == "") {
		err = errors.New("POST device: incomplete answer")
	}
	return g, err
}

// AccessToken trades a refresh token for an access token for the api. 401 is ErrSignedOut.
func (c *Client) AccessToken(ctx context.Context, refreshToken string) (string, error) {
	var out struct {
		AccessToken string `json:"access_token"`
	}
	err := c.do(ctx, "POST", "/token", "", map[string]string{"refresh_token": refreshToken, "audience": "api"}, &out)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusUnauthorized {
		return "", ErrSignedOut
	}
	if err == nil && out.AccessToken == "" {
		err = errors.New("POST token: incomplete answer")
	}
	return out.AccessToken, err
}

type machineBody struct {
	Name      string   `json:"name"`
	PublicKey string   `json:"public_key"`
	Addresses []string `json:"addresses"`
}

// PutMachine reports this machine. 403 is ErrForbidden.
func (c *Client) PutMachine(ctx context.Context, access, hostID, name, publicKey string, addrs []string) error {
	if addrs == nil {
		addrs = []string{}
	}
	err := c.do(ctx, "PUT", "/machines/"+url.PathEscape(hostID), access, machineBody{name, publicKey, addrs}, nil)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusForbidden {
		return ErrForbidden
	}
	return err
}

// Machines lists the account's machines. The api's field names aren't pinned yet, so both snake and camel case read.
func (c *Client) Machines(ctx context.Context, access string) ([]Machine, error) {
	var raw json.RawMessage
	if err := c.do(ctx, "GET", "/machines", access, nil, &raw); err != nil {
		return nil, err
	}
	var wrapped struct {
		Machines json.RawMessage `json:"machines"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && wrapped.Machines != nil {
		raw = wrapped.Machines
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make([]Machine, 0, len(list))
	for _, f := range list {
		m := Machine{Addresses: []string{}}
		field := func(dst any, keys ...string) {
			for _, k := range keys {
				if v, ok := f[k]; ok {
					json.Unmarshal(v, dst)
					return
				}
			}
		}
		field(&m.HostID, "hostId", "host_id")
		field(&m.Name, "name")
		field(&m.PublicKey, "publicKey", "public_key")
		field(&m.Addresses, "addresses")
		var at json.RawMessage
		field(&at, "updatedAt", "updated_at")
		m.UpdatedAt = unixMilli(at)
		out = append(out, m)
	}
	return out, nil
}

// unixMilli reads an RFC 3339 string or a Unix time in seconds or milliseconds; anything else is 0.
func unixMilli(raw json.RawMessage) int64 {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UnixMilli()
		}
		return 0
	}
	var n float64
	if json.Unmarshal(raw, &n) != nil {
		return 0
	}
	if n < 1e11 {
		n *= 1000
	}
	return int64(n)
}
