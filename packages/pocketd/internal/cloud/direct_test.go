package cloud

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

type directEnv struct {
	store   *Store
	d       *Direct
	port    atomic.Int64
	enabled atomic.Bool
}

func newDirectEnv(t *testing.T) *directEnv {
	t.Helper()
	e := &directEnv{store: newStore(t)}
	e.port.Store(int64(freePort(t)))
	e.enabled.Store(true)
	e.d = &Direct{
		Store:   e.store,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") }),
		Addrs:   func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("127.0.0.1")} },
		Port:    func() int { return int(e.port.Load()) },
		Enabled: e.enabled.Load,
	}
	t.Cleanup(e.d.Close)
	return e
}

func (e *directEnv) addr() string { return fmt.Sprintf("127.0.0.1:%d", e.port.Load()) }

func TestTheTLSPortOpensOnlyWhileSignedIn(t *testing.T) {
	e := newDirectEnv(t)
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 0 {
		t.Fatalf("bound %v while signed out", got)
	}
	e.store.SaveLogin("http://127.0.0.1:1", "dev-1", secret)
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 1 || got[0] != e.addr() {
		t.Fatalf("bound %v", got)
	}
	e.store.ClearRefresh("dev-1")
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 0 {
		t.Fatalf("bound %v after signing out", got)
	}
	if c, err := net.Dial("tcp", e.addr()); err == nil {
		c.Close()
		t.Fatal("the port still accepts")
	}
}

func TestADirectWithoutSignInOpensItsPortSignedOut(t *testing.T) {
	e := newDirectEnv(t)
	e.d.WithoutSignIn = true
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 1 || got[0] != e.addr() {
		t.Fatalf("bound %v", got)
	}
	e.enabled.Store(false)
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 0 {
		t.Fatalf("bound %v with the listen mode off", got)
	}
}

func TestTheTLSPortFollowsItsSettingAndTheListenMode(t *testing.T) {
	e := newDirectEnv(t)
	e.store.SaveLogin("http://127.0.0.1:1", "dev-1", secret)
	e.d.Refresh()
	old := e.addr()
	e.port.Store(int64(freePort(t)))
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 1 || got[0] != e.addr() || got[0] == old {
		t.Fatalf("bound %v, want %s", got, e.addr())
	}
	e.enabled.Store(false)
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 0 {
		t.Fatalf("bound %v while disabled", got)
	}
}

func TestARefreshThatSawTheOldListenModeCantReopenThePort(t *testing.T) {
	e := newDirectEnv(t)
	e.store.SaveLogin("http://127.0.0.1:1", "dev-1", secret)
	sampled, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	e.d.Addrs = func() []netip.Addr {
		if first.CompareAndSwap(false, true) {
			close(sampled)
			<-release
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	}
	stale, disabled := make(chan struct{}), make(chan struct{})
	go func() { e.d.Refresh(); close(stale) }()
	<-sampled
	e.enabled.Store(false)
	go func() { e.d.Refresh(); close(disabled) }()
	select {
	case <-disabled:
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-stale
	<-disabled
	if got := e.d.Bound(); len(got) != 0 {
		t.Fatalf("bound %v after the listen mode turned the port off", got)
	}
}

func TestAnAddressThatWontBindIsNotReported(t *testing.T) {
	e := newDirectEnv(t)
	e.store.SaveLogin("http://127.0.0.1:1", "dev-1", secret)
	busy, err := net.Listen("tcp", e.addr())
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	e.d.Refresh()
	if got := e.d.Bound(); len(got) != 0 {
		t.Fatalf("bound %v on a taken port", got)
	}
}

func TestAReportWithTheTLSPortAddressesStillSendsTheOS(t *testing.T) {
	e := newDirectEnv(t)
	api := newStub(t)
	e.store.SaveLogin(api.URL, "dev-1", secret)
	r := &Reporter{Store: e.store, Clock: newClock().Clock(), HostID: "host-abc", Name: func() string { return "Mac" }, Addrs: e.d.ReportAddrs, OS: func() string { return "macOS 15.1" }}
	if err := r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	body := jsonBody(t, api.last("/machines/host-abc").Body)
	if body["os"] != "macOS 15.1" || fmt.Sprint(body["addresses"]) != "["+e.addr()+"]" {
		t.Fatalf("body %v", body)
	}
}

func TestTheTLSPortSpeaksOnlyTLS13AndPresentsTheMachineKey(t *testing.T) {
	e := newDirectEnv(t)
	e.store.SaveLogin("http://127.0.0.1:1", "dev-1", secret)
	e.d.Refresh()
	pub, _, err := e.store.Identity()
	if err != nil {
		t.Fatal(err)
	}

	var seen string
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			leaf, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			seen = base64.StdEncoding.EncodeToString(leaf.RawSubjectPublicKeyInfo)
			return leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature)
		},
	}}}
	resp, err := client.Get("https://" + e.addr())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello" || resp.TLS.Version != tls.VersionTLS13 {
		t.Fatalf("body %q, version %x", body, resp.TLS.Version)
	}
	if seen != pub {
		t.Fatalf("the certificate holds key %q, the reported key is %q", seen, pub)
	}

	old := tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}
	if c, err := tls.Dial("tcp", e.addr(), &old); err == nil {
		c.Close()
		t.Fatal("a TLS 1.2 handshake succeeded")
	}
	if c, err := net.Dial("tcp", e.addr()); err == nil {
		c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
		var buf bytes.Buffer
		io.Copy(&buf, c)
		c.Close()
		if bytes.Contains(buf.Bytes(), []byte("hello")) {
			t.Fatal("plain text was answered")
		}
	}
}

func TestAnAcceptedConnectionEndsWhenItsPortCloses(t *testing.T) {
	for name, close := range map[string]func(e *directEnv){
		"listen loopback": func(e *directEnv) { e.enabled.Store(false) },
		"another port":    func(e *directEnv) { e.port.Store(int64(freePort(t))) },
		"signing out":     func(e *directEnv) { e.store.ClearRefresh("dev-1") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newDirectEnv(t)
			e.store.SaveLogin("http://127.0.0.1:1", "dev-1", secret)
			e.d.Refresh()
			conn, err := tls.Dial("tcp", e.addr(), &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			close(e)
			e.d.Refresh()
			conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("the connection outlived its port: %v", err)
			}
		})
	}
}

func TestACertificateErrorIsRetriedNotRemembered(t *testing.T) {
	e := newDirectEnv(t)
	calls := 0
	e.d.cert = func() (tls.Certificate, error) {
		calls++
		if calls == 1 {
			return tls.Certificate{}, errors.New("key unreadable")
		}
		return e.store.Certificate()
	}
	get := e.d.config().GetCertificate
	if _, err := get(nil); err == nil {
		t.Fatal("the first call should fail")
	}
	if cert, err := get(nil); err != nil || len(cert.Certificate) == 0 {
		t.Fatalf("the second call: %v", err)
	}
	if _, err := get(nil); err != nil || calls != 2 {
		t.Fatalf("a good certificate wasn't kept: %v after %d calls", err, calls)
	}
}
