package wsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/cloud"
	"pocketd/internal/cloud/cloudtest"
	"pocketd/internal/config/configtest"
	"pocketd/internal/launch"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
	"pocketd/internal/push"
)

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWaiter
}

type fakeWaiter struct {
	at time.Time
	ch chan time.Time
}

func (c *fakeClock) clock() cloud.Clock { return cloud.Clock{Now: c.Now, After: c.After} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, fakeWaiter{c.now.Add(d), ch})
	return ch
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	left := c.waiters[:0]
	for _, w := range c.waiters {
		if w.at.After(c.now) {
			left = append(left, w)
		} else {
			w.ch <- c.now
		}
	}
	c.waiters = left
}

func (c *fakeClock) waitFor(t *testing.T, n int) {
	t.Helper()
	for range 500 {
		c.mu.Lock()
		got := len(c.waiters)
		c.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %d timers", n)
}

type directEnv struct {
	t   *testing.T
	sg  *cloudtest.Signer
	clk *fakeClock
	svc *cloud.Service
	srv *Server
	url string
}

const directHost = "host-abc"

func newDirect(t *testing.T, opts ...func(*Server)) *directEnv {
	t.Helper()
	e := &directEnv{t: t, sg: cloudtest.NewSigner(t), clk: &fakeClock{now: time.Unix(1_800_000_000, 0)}}
	e.sg.Now = e.clk.Now
	opt, svc := withCloud(t, &cloudStub{Server: e.sg.Server})
	svc.Clock = e.clk.clock()
	e.svc = svc
	if err := svc.Store.SaveLogin(e.sg.URL, "dev-1", cloudSecret); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.SetUser("dev-1", "user-1"); err != nil {
		t.Fatal(err)
	}
	setup(t, append([]func(*Server){opt}, append(opts, func(s *Server) {
		s.Tokens = &cloud.Verifier{Store: svc.Store, Clock: e.clk.clock(), HostID: directHost}
		s.Clock = e.clk.clock()
		e.srv = s
	})...)...)
	hs := httptest.NewServer(e.srv.DirectHandler())
	t.Cleanup(hs.Close)
	e.url = "ws" + strings.TrimPrefix(hs.URL, "http")
	return e
}

func (e *directEnv) token(mod map[string]any) string {
	now := e.clk.Now()
	c := map[string]any{"iss": e.sg.URL, "sub": "user-1", "dev": "dev-9", "kind": "desktop", "aud": directHost, "iat": now.Unix(), "exp": now.Add(15 * time.Minute).Unix()}
	for k, v := range mod {
		c[k] = v
	}
	return e.sg.Sign("k1", "EdDSA", c)
}

func (e *directEnv) dial(token string) (*phone, *http.Response, error) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	ws, resp, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		return nil, resp, err
	}
	e.t.Cleanup(func() { ws.CloseNow() })
	return &phone{t: e.t, ws: ws, url: e.url}, resp, nil
}

func (e *directEnv) connect(token string) *phone {
	e.t.Helper()
	p, _, err := e.dial(token)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func helloScopes(p *phone) []any {
	p.t.Helper()
	p.send(`{"type":"hello","id":"h","clientId":"desktop","protocolVersion":3,"caps":["scopes.v1","registry.v2","cloud.v1"]}`)
	ok := p.recv()
	if ok["type"] != "hello.ok" {
		p.t.Fatalf("%v", ok)
	}
	p.recv()
	scopes, _ := ok["scopes"].([]any)
	return scopes
}

func TestADesktopTokenGetsTheOwnersVerbs(t *testing.T) {
	e := newDirect(t)
	p := e.connect(e.token(nil))
	scopes := helloScopes(p)
	if !slices.Contains(scopes, any("owner")) {
		t.Fatalf("scopes %v", scopes)
	}
	p.send(`{"type":"cloud.status","id":"c1"}`)
	if m := p.recvAnswer("cloud.status", "c1"); m["signedIn"] != true {
		t.Fatalf("%v", m)
	}
}

func (p *phone) recvAnswer(typ, id string) map[string]any {
	p.t.Helper()
	for range 20 {
		if m := p.recv(); m["type"] == typ && m["id"] == id {
			return m
		}
	}
	p.t.Fatalf("no %s answering %s", typ, id)
	return nil
}

func TestAPhoneTokenGetsAPhonesScopesAndNoOwnerVerbs(t *testing.T) {
	e := newDirect(t)
	p := e.connect(e.token(map[string]any{"kind": "phone"}))
	scopes := helloScopes(p)
	want := []any{"observe", "drive", "approve", "spawn"}
	if !slices.Equal(scopes, want) {
		t.Fatalf("scopes %v, want %v", scopes, want)
	}
	for _, msg := range []string{`{"type":"cloud.status","id":"c1"}`, `{"type":"cloud.machines","id":"c2"}`, `{"type":"cloud.token","id":"c3","hostId":"host-b"}`} {
		p.send(msg)
		if m := p.recvType("error"); m["code"] != "scope_denied" {
			t.Fatalf("%s: %v", msg, m)
		}
	}
}

func TestAHelloCantChangeWhatTheTokenSays(t *testing.T) {
	e := newDirect(t)
	p := e.connect(e.token(map[string]any{"kind": "phone"}))
	p.send(`{"type":"hello","id":"h","token":"tok","ownerToken":"anything","clientId":"desktop","protocolVersion":3,"caps":["scopes.v1","registry.v2","cloud.v1"]}`)
	ok := p.recv()
	if scopes, _ := ok["scopes"].([]any); !slices.Equal(scopes, []any{"observe", "drive", "approve", "spawn"}) {
		t.Fatalf("%v", ok)
	}
	p.recv()
	p.send(`{"type":"cloud.status","id":"c1"}`)
	if m := p.recvType("error"); m["code"] != "scope_denied" {
		t.Fatalf("%v", m)
	}
}

func TestTheTLSPortRefusesATokenThatIsWrongInAnyWay(t *testing.T) {
	cases := map[string]func(e *directEnv) string{
		"none":             func(*directEnv) string { return "" },
		"another hostId":   func(e *directEnv) string { return e.token(map[string]any{"aud": "host-other"}) },
		"another account":  func(e *directEnv) string { return e.token(map[string]any{"sub": "user-2"}) },
		"an expired token": func(e *directEnv) string { return e.token(map[string]any{"exp": e.clk.Now().Add(-time.Second).Unix()}) },
		"alg HS256":        func(e *directEnv) string { return e.sg.Sign("k1", "HS256", claimsOf(e)) },
		"alg none":         func(e *directEnv) string { return e.sg.Sign("k1", "none", claimsOf(e)) },
		"an unknown kid": func(e *directEnv) string {
			e.sg.AddKey("k9", false)
			return e.sg.Sign("k9", "EdDSA", claimsOf(e))
		},
		"another issuer": func(e *directEnv) string { return e.token(map[string]any{"iss": "https://api.evil.example"}) },
		"signed out": func(e *directEnv) string {
			e.svc.Store.ClearRefresh("dev-1")
			return e.token(nil)
		},
		"an account not yet known": func(e *directEnv) string {
			e.svc.Store.SaveLogin(e.sg.URL, "dev-1", cloudSecret)
			return e.token(nil)
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			e := newDirect(t)
			_, resp, err := e.dial(mk(e))
			if err == nil {
				t.Fatal("connected")
			}
			if resp == nil || resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("answered %v", resp)
			}
		})
	}
}

func TestTheTLSPortChecksATokenOnlyWithAFreePreauthSlot(t *testing.T) {
	e := newDirect(t)
	e.srv.preauth.Store(maxPreauth)
	_, resp, err := e.dial(e.token(map[string]any{"aud": "another-host"}))
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("err %v, resp %v", err, resp)
	}
	e.srv.preauth.Store(0)
	helloScopes(e.connect(e.token(nil)))
	if n := e.srv.preauth.Load(); n != 0 {
		t.Fatalf("%d preauth slots held after an authed conn", n)
	}
}

func TestATokenInTheURLOrASchemeOtherThanBearerIsNotRead(t *testing.T) {
	e := newDirect(t)
	tok := e.token(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, h := range []http.Header{{"Authorization": {"Basic " + tok}}, {"Authorization": {tok}}, {"Sec-WebSocket-Protocol": {tok}}} {
		if _, _, err := websocket.Dial(ctx, e.url+"?token="+tok+"&access_token="+tok, &websocket.DialOptions{HTTPHeader: h}); err == nil {
			t.Fatalf("connected with %v", h)
		}
	}
}

func claimsOf(e *directEnv) map[string]any {
	now := e.clk.Now()
	return map[string]any{"iss": e.sg.URL, "sub": "user-1", "dev": "dev-9", "kind": "desktop", "aud": directHost, "iat": now.Unix(), "exp": now.Add(15 * time.Minute).Unix()}
}

func TestAConnectionClosesWhenItsTokenExpires(t *testing.T) {
	e := newDirect(t)
	p := e.connect(e.token(nil))
	helloScopes(p)
	e.clk.waitFor(t, 1)
	e.clk.advance(14 * time.Minute)
	p.send(`{"type":"cloud.status","id":"c1"}`)
	p.recvAnswer("cloud.status", "c1")
	e.clk.advance(time.Minute)
	if ce := p.closedWith(); ce.Code != statusTokenExpired {
		t.Fatalf("closed with %d %q", ce.Code, ce.Reason)
	}
}

func TestAFreshTokenFromTheDeviceKeepsTheConnectionOpenPastTheFirstExpiry(t *testing.T) {
	for _, kind := range []string{"desktop", "phone"} {
		t.Run(kind, func(t *testing.T) {
			e := newDirect(t)
			p := e.connect(e.token(map[string]any{"kind": kind}))
			helloScopes(p)
			e.clk.waitFor(t, 1)
			e.clk.advance(14 * time.Minute)
			fresh := e.token(map[string]any{"kind": kind})
			p.send(`{"type":"cloud.token","id":"t1","token":"` + fresh + `"}`)
			m := p.recvType("cloud.token")
			if m["id"] != "t1" || m["token"] != nil || m["expiresAt"] != float64(e.clk.Now().Add(15*time.Minute).UnixMilli()) {
				t.Fatalf("%v", m)
			}
			e.clk.advance(2 * time.Minute)
			p.send(`{"type":"agent.list","id":"a1"}`)
			p.recvType("agent.list")
			e.clk.waitFor(t, 1)
			e.clk.advance(14 * time.Minute)
			if ce := p.closedWith(); ce.Code != statusTokenExpired {
				t.Fatalf("closed with %d %q", ce.Code, ce.Reason)
			}
		})
	}
}

func TestATokenThatFailsTheChecksDoesNotExtendTheConnection(t *testing.T) {
	cases := map[string]map[string]any{
		"another hostId":        {"aud": "host-other"},
		"another account":       {"sub": "user-2"},
		"another device":        {"dev": "dev-other"},
		"the other kind":        {"kind": "phone"},
		"an already stale one":  {"exp": time.Unix(1_800_000_000, 0).Add(time.Minute).Unix()},
		"an expiry that shrank": {"exp": time.Unix(1_800_000_000, 0).Add(5 * time.Minute).Unix()},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			e := newDirect(t)
			p := e.connect(e.token(nil))
			helloScopes(p)
			e.clk.waitFor(t, 1)
			e.clk.advance(2 * time.Minute)
			p.send(`{"type":"cloud.token","id":"t1","token":"` + e.token(mod) + `"}`)
			if m := p.recvType("error"); m["id"] != "t1" || m["code"] != "token_refused" {
				t.Fatalf("%v", m)
			}
			e.clk.advance(13 * time.Minute)
			if ce := p.closedWith(); ce.Code != statusTokenExpired {
				t.Fatalf("closed with %d %q", ce.Code, ce.Reason)
			}
		})
	}
}

func TestSigningOutClosesTheOpenConnections(t *testing.T) {
	e := newDirect(t)
	p := e.connect(e.token(nil))
	helloScopes(p)
	p.recvType("cloud.status")
	e.svc.Store.ClearRefresh("dev-1")
	e.svc.Poke()
	if ce := p.closedWith(); ce.Code != statusUnpaired {
		t.Fatalf("closed with %d %q", ce.Code, ce.Reason)
	}
}

func TestTheLocalOwnerMintsATokenForAMachineOfTheAccount(t *testing.T) {
	e := newDirect(t)
	var mu sync.Mutex
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(writerFunc(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(b)
	}))
	t.Cleanup(func() { log.SetOutput(old) })
	logs := func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}

	opt := func(s *Server) { s.Cloud = e.svc }
	p := ownerWith(t, opt)
	p.send(`{"type":"cloud.token","id":"t1","hostId":"host-b"}`)
	m := p.recvType("cloud.token")
	token, _ := m["token"].(string)
	if m["id"] != "t1" || token == "" || m["expiresAt"] != float64(e.clk.Now().Add(15*time.Minute).UnixMilli()) {
		t.Fatalf("%v", m)
	}
	if got := e.sg.Audiences(); !slices.Equal(got, []string{"host-b"}) {
		t.Fatalf("audiences %v", got)
	}
	if strings.Contains(logs(), token) || strings.Contains(logs(), cloudSecret) {
		t.Fatalf("a token reached the log:\n%s", logs())
	}
	raw, _ := json.Marshal(m)
	if strings.Contains(string(raw), cloudSecret) {
		t.Fatal("the refresh token is on the wire")
	}
}

func ownerWith(t *testing.T, opt func(*Server)) *phone {
	t.Helper()
	_, _, p := local(t, peer.OwnerOf(1), opt)
	cloudHello(p)
	return p
}

func pairedPhoneWith(t *testing.T, opt func(*Server)) *phone {
	t.Helper()
	_, _, p := setup(t, opt)
	p.send(`{"type":"hello","id":"h","token":"tok","clientId":"c","protocolVersion":3,"caps":["scopes.v1","cloud.v1"]}`)
	p.recv()
	p.recv()
	return p
}

func TestOnlyTheOwnerOnAConnectionThatIsntADirectOneMints(t *testing.T) {
	e := newDirect(t)
	for name, p := range map[string]*phone{
		"a paired phone": pairedPhoneWith(t, func(s *Server) { s.Cloud = e.svc }),
		"a direct desktop": func() *phone {
			p := e.connect(e.token(nil))
			helloScopes(p)
			return p
		}(),
	} {
		p.send(`{"type":"cloud.token","id":"t1","hostId":"host-b"}`)
		m := p.recvType("error")
		if m["code"] != "scope_denied" {
			t.Errorf("%s: %v", name, m)
		}
	}
	if got := e.sg.Audiences(); len(got) != 0 {
		t.Fatalf("minted for %v", got)
	}
}

func TestARefreshOnAConnectionThatCameInAnotherWayIsAnError(t *testing.T) {
	e := newDirect(t)
	p := ownerWith(t, func(s *Server) { s.Cloud = e.svc })
	p.send(`{"type":"cloud.token","id":"t1","token":"` + e.token(nil) + `"}`)
	if m := p.recvType("error"); m["id"] != "t1" {
		t.Fatalf("%v", m)
	}
}

func TestALoginAsAnotherAccountClosesTheOpenConnections(t *testing.T) {
	for name, learn := range map[string]func(e *directEnv){
		"before the new account is known": func(*directEnv) {},
		"once the new account is known":   func(e *directEnv) { e.svc.Store.SetUser("dev-2", "user-2") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newDirect(t)
			p := e.connect(e.token(nil))
			helloScopes(p)
			p.recvType("cloud.status")
			e.svc.Store.SaveLogin(e.sg.URL, "dev-2", cloudSecret)
			learn(e)
			e.svc.Poke()
			if ce := p.closedWith(); ce.Code != statusUnpaired {
				t.Fatalf("closed with %d %q", ce.Code, ce.Reason)
			}
		})
	}
}

func TestAnUnreachableKeyServerAnswers503AndNeverLocksTheAddressOut(t *testing.T) {
	e := newDirect(t)
	tok := e.token(nil)
	e.sg.Close()
	for range 6 {
		_, resp, err := e.dial(tok)
		if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%v, %v", resp, err)
		}
	}
}

type pushSpy struct{ registered int }

func (s *pushSpy) Register(string, push.Registration) error               { s.registered++; return nil }
func (s *pushSpy) Activity(string, string, *proto.PushHandle, bool) error { return nil }
func (s *pushSpy) Prefs(string, proto.PushPrefs) error                    { return nil }
func (s *pushSpy) Forget(string) error                                    { return nil }
func (s *pushSpy) Test(context.Context, string) error                     { return nil }

func TestADirectPhoneIsHeldToAPairedPhonesLimits(t *testing.T) {
	servingPhoneCaps(t)
	set := configtest.Settings(t)
	set.Set("phone.terminals", "off")
	spy := &pushSpy{}
	e := newDirect(t, func(s *Server) {
		s.Settings = set
		s.Launch = launch.New(nil, nil, set, nil)
		s.Push = spy
	})
	p := e.connect(e.token(map[string]any{"kind": "phone"}))
	helloWith(p, proto.CapTerminal, proto.CapLaunch, proto.CapPush)
	p.send(`{"type":"terminal.create","id":"t","requestId":"r"}`)
	if m := p.recvAnswer("error", "t"); m["code"] != proto.CodeTerminalsOff {
		t.Fatalf("a terminal: %v", m)
	}
	p.send(`{"type":"agent.create","id":"a","requestId":"r","spec":{"project":"/p","checkout":{"new":{"branch":"main"}},"provider":"claude","model":"opus","effort":"high","access":"edits","plan":false,"prompt":"x"}}`)
	if m := p.recvAnswer("error", "a"); m["code"] != "access_not_allowed" {
		t.Fatalf("a branch pick: %v", m)
	}
	p.send(`{"type":"push.register","id":"p","key":"q83vEjRWeJCrze8SNFZ4kKvN7xI0VniQq83vEjRWeJA=","env":"production",` +
		`"alert":{"handle":"c3RvbGVu","secret":"c2VjcmV0","expiresAt":1800000000},"prefs":{"needsYou":true,"done":true,"failed":true,"automations":true,"details":true}}`)
	m := p.recvAnswer("error", "p")
	if spy.registered != 0 || m["message"] == nil || strings.Contains(strings.ToLower(m["message"].(string)), "foreign") {
		t.Fatalf("push from the TLS port: %v, %d registered", m, spy.registered)
	}
}
