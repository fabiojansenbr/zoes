package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const DefaultAPI = "https://api.zoes.app"

const (
	minInterval  = 1
	maxInterval  = 60
	maxExpiresIn = 3600
)

var (
	ErrPending        = errors.New("authorization pending")
	ErrExpired        = errors.New("the code expired")
	ErrSignedOut      = errors.New("signed out of Zoes Cloud")
	ErrForbidden      = errors.New("the api refused this machine")
	ErrBoundElsewhere = fmt.Errorf("%w: another device owns it", ErrForbidden)
	ErrDesktopOnly    = fmt.Errorf("%w: only a desktop device may report", ErrForbidden)
	ErrUnknownMachine = errors.New("this account has no such machine")
	ErrRelayFull      = errors.New("both relay slots are in use")
)

var userCode = regexp.MustCompile(`^[A-Z]{3}-[A-Z]{3}$`)

// errorCode is the shape of an OAuth error code. Anything else is dropped, so an api that echoes a token in its
// error can't put one in a log line.
var errorCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// StatusError is an answer the client doesn't act on. It holds the api's error code and never its body, which
// could echo what we sent.
type StatusError struct {
	Op     string
	Status int
	Code   string
	// by and at are the signed_out answer's own fields, kept apart from Error.
	by *string
	at string
}

func (e *StatusError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %d %s", e.Op, e.Status, e.Code)
	}
	return fmt.Sprintf("%s: %d", e.Op, e.Status)
}

// Client's refresh token goes only in AccessToken's body.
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

func ValidBase(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(base, "?#") {
		return fmt.Errorf("%q isn't a plain https URL", base)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && isLoopback(u.Hostname()):
	default:
		return fmt.Errorf("%q isn't https, nor http on this computer", base)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	// VerificationURIComplete has the code filled in; an api that doesn't send it leaves the user to type the code.
	VerificationURIComplete string `json:"verification_uri_complete"`
	Interval                int    `json:"interval"`
	ExpiresIn               int    `json:"expires_in"`
}

type Grant struct {
	RefreshToken string `json:"refresh_token"`
	DeviceID     string `json:"device_id"`
}

// Machine's UpdatedAt and LastSeenAt are Unix milliseconds, LastSeenAt 0 when the api sent none. Route is "network",
// "relay", or "" when none is chosen yet.
type Machine struct {
	HostID     string   `json:"hostId"`
	Name       string   `json:"name"`
	PublicKey  string   `json:"publicKey"`
	Addresses  []string `json:"addresses"`
	UpdatedAt  int64    `json:"updatedAt"`
	OS         string   `json:"os,omitempty"`
	LastSeenAt int64    `json:"lastSeenAt,omitempty"`
	Route      string   `json:"route"`
}

type Relay struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

type MachineList struct {
	Machines []Machine
	Relay    Relay
}

// Account's Since is Unix milliseconds.
type Account struct {
	Login    string
	Provider string
	Since    int64
}

// Device's LastSeenAt is Unix milliseconds.
type Device struct {
	ID         string
	Kind       string
	Name       string
	LastSeenAt int64
	Current    bool
}

// SignedOut is who signed this device out, and when in Unix milliseconds. By is empty when the api named no one.
type SignedOut struct {
	By string
	At int64
}

// SignedOutError is the api's answer to a refresh from a device another device signed out. It is ErrSignedOut with
// the notice that came with it.
type SignedOutError struct{ SignedOut }

func (e *SignedOutError) Error() string        { return ErrSignedOut.Error() }
func (e *SignedOutError) Is(target error) bool { return target == ErrSignedOut }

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
			Error string  `json:"error"`
			By    *string `json:"by"`
			At    string  `json:"at"`
		}
		json.Unmarshal(raw, &e)
		if !errorCode.MatchString(e.Error) {
			e.Error = ""
		}
		return &StatusError{Op: method + " " + strings.SplitN(path, "/", 3)[1], Status: resp.StatusCode, Code: e.Error, by: e.By, at: e.At}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) DeviceCode(ctx context.Context, name string) (DeviceCode, error) {
	var dc DeviceCode
	err := c.do(ctx, "POST", "/device/code", "", map[string]string{"kind": "desktop", "name": name}, &dc)
	if err != nil {
		return dc, err
	}
	if dc.DeviceCode == "" || dc.UserCode == "" || dc.VerificationURI == "" {
		return dc, errors.New("POST device: incomplete answer")
	}
	if !userCode.MatchString(dc.UserCode) {
		return dc, errors.New("POST device: the api gave a code that isn't of the form WDJ-MJH")
	}
	for _, link := range []string{dc.VerificationURI, dc.VerificationURIComplete} {
		if link != "" && !c.sameSite(link) {
			return dc, errors.New("POST device: the api gave a sign-in link that isn't on the api's own site")
		}
	}
	dc.Interval = min(max(dc.Interval, minInterval), maxInterval)
	dc.ExpiresIn = min(max(dc.ExpiresIn, 1), maxExpiresIn)
	return dc, nil
}

func (c *Client) sameSite(link string) bool {
	l, err := url.Parse(link)
	b, berr := url.Parse(c.Base)
	return err == nil && berr == nil && l.User == nil && l.Scheme == b.Scheme && l.Host != "" && strings.EqualFold(l.Host, b.Host)
}

func (c *Client) DeviceToken(ctx context.Context, deviceCode string) (Grant, error) {
	var g Grant
	err := c.do(ctx, "POST", "/device/token", "", map[string]string{"device_code": deviceCode}, &g)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusBadRequest {
		switch se.Code {
		case "authorization_pending":
			return g, ErrPending
		case "expired_token":
			return g, ErrExpired
		}
	}
	if err == nil && (g.RefreshToken == "" || g.DeviceID == "") {
		err = errors.New("POST device: incomplete answer")
	}
	return g, err
}

func (c *Client) AccessToken(ctx context.Context, refreshToken string) (string, error) {
	return c.AccessFor(ctx, refreshToken, "api")
}

// AccessFor reads only the api's own invalid_grant, invalid_token and signed_out as signed out; another 401 may be a
// proxy's. signed_out comes back as a *SignedOutError.
func (c *Client) AccessFor(ctx context.Context, refreshToken, audience string) (string, error) {
	var out struct {
		AccessToken string `json:"access_token"`
	}
	err := c.do(ctx, "POST", "/token", "", map[string]string{"refresh_token": refreshToken, "audience": audience}, &out)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusUnauthorized {
		switch se.Code {
		case "invalid_grant", "invalid_token":
			return "", ErrSignedOut
		case "signed_out":
			notice := SignedOut{}
			if se.by != nil {
				notice.By = cleanName(*se.by)
			}
			if at, err := time.Parse(time.RFC3339Nano, se.at); err == nil {
				notice.At = at.UnixMilli()
			}
			return "", &SignedOutError{notice}
		}
	}
	if errors.As(err, &se) && se.Status == http.StatusForbidden && se.Code == "unknown_audience" {
		return "", ErrUnknownMachine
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
	OS        string   `json:"os,omitempty"`
}

// PutMachine's os is empty when unknown, and then isn't sent.
func (c *Client) PutMachine(ctx context.Context, access, hostID, name, publicKey string, addrs []string, os string) error {
	if addrs == nil {
		addrs = []string{}
	}
	err := c.do(ctx, "PUT", "/machines/"+url.PathEscape(hostID), access, machineBody{name, publicKey, addrs, os}, nil)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusForbidden {
		switch se.Code {
		case "bound_to_another_device":
			return ErrBoundElsewhere
		case "desktop_only":
			return ErrDesktopOnly
		}
		return ErrForbidden
	}
	return err
}

type machineList struct {
	Machines []struct {
		HostID     string    `json:"host_id"`
		Name       string    `json:"name"`
		PublicKey  string    `json:"public_key"`
		Addresses  []string  `json:"addresses"`
		UpdatedAt  time.Time `json:"updated_at"`
		OS         *string   `json:"os"`
		LastSeenAt time.Time `json:"last_seen_at"`
		Route      *string   `json:"route"`
	} `json:"machines"`
	Relay Relay `json:"relay"`
}

func (l machineList) list() MachineList {
	out := MachineList{Machines: make([]Machine, len(l.Machines)), Relay: l.Relay}
	for i, m := range l.Machines {
		out.Machines[i] = Machine{HostID: m.HostID, Name: m.Name, PublicKey: m.PublicKey, Addresses: m.Addresses, UpdatedAt: millis(m.UpdatedAt)}
		if out.Machines[i].Addresses == nil {
			out.Machines[i].Addresses = []string{}
		}
		out.Machines[i].LastSeenAt = millis(m.LastSeenAt)
		if m.OS != nil {
			out.Machines[i].OS = cleanName(*m.OS)
		}
		if m.Route != nil && (*m.Route == "network" || *m.Route == "relay") {
			out.Machines[i].Route = *m.Route
		}
	}
	return out
}

// millis is 0 for a time the api left out.
func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func (c *Client) Machines(ctx context.Context, access string) (MachineList, error) {
	var out machineList
	if err := c.do(ctx, "GET", "/machines", access, nil, &out); err != nil {
		return MachineList{}, err
	}
	return out.list(), nil
}

// SetRoute answers with the account's fresh machine list. from, when set, is the machine whose relay slot moves to
// hostID. A relay with no free slot, or whose from no longer holds one, is ErrRelayFull.
func (c *Client) SetRoute(ctx context.Context, access, hostID, route, from string) (MachineList, error) {
	body := map[string]string{"route": route}
	if from != "" {
		body["from"] = from
	}
	var out machineList
	err := c.do(ctx, "PUT", "/machines/"+url.PathEscape(hostID)+"/route", access, body, &out)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusConflict && se.Code == "relay_full" {
		return MachineList{}, ErrRelayFull
	}
	if err != nil {
		return MachineList{}, err
	}
	return out.list(), nil
}

func (c *Client) Account(ctx context.Context, access string) (Account, error) {
	var out struct {
		Login     string    `json:"login"`
		Provider  string    `json:"provider"`
		CreatedAt time.Time `json:"created_at"`
	}
	if err := c.do(ctx, "GET", "/account", access, nil, &out); err != nil {
		return Account{}, err
	}
	if out.Login == "" {
		return Account{}, errors.New("GET account: incomplete answer")
	}
	return Account{Login: cleanName(out.Login), Provider: cleanName(out.Provider), Since: millis(out.CreatedAt)}, nil
}

func (c *Client) DeleteAccount(ctx context.Context, access string) error {
	return c.do(ctx, "DELETE", "/account", access, nil, nil)
}

func (c *Client) Devices(ctx context.Context, access string) ([]Device, error) {
	var out struct {
		Devices []struct {
			ID         string    `json:"id"`
			Kind       string    `json:"kind"`
			Name       string    `json:"name"`
			LastSeenAt time.Time `json:"last_seen_at"`
			Current    bool      `json:"current"`
		} `json:"devices"`
	}
	if err := c.do(ctx, "GET", "/devices", access, nil, &out); err != nil {
		return nil, err
	}
	list := make([]Device, len(out.Devices))
	for i, d := range out.Devices {
		list[i] = Device{ID: d.ID, Kind: d.Kind, Name: cleanName(d.Name), LastSeenAt: millis(d.LastSeenAt), Current: d.Current}
	}
	return list, nil
}

// DeleteDevice signs a device of the account out. The api drops the machines that device reported, so the next
// login can bind them again.
func (c *Client) DeleteDevice(ctx context.Context, access, deviceID string) error {
	return c.do(ctx, "DELETE", "/devices/"+url.PathEscape(deviceID), access, nil, nil)
}
