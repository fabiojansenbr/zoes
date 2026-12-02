package wsserver

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pocketd/internal/cloud"
	"pocketd/internal/devices"
	"pocketd/internal/peer"
	"pocketd/internal/statedb/dbtest"
)

const cloudSecret = "refresh-secret-123"

type cloudStub struct {
	*httptest.Server
	approved atomic.Bool
	codes    atomic.Int64
	deleted  atomic.Int64
	mu       sync.Mutex
	list     string
	signOut  chan struct{}
}

func newCloudStub(t *testing.T) *cloudStub {
	t.Helper()
	s := &cloudStub{list: `{"machines":[{"host_id":"h1","name":"Mac","public_key":"k1","addresses":["100.64.0.5"],"updated_at":"2027-01-15T08:00:00.000Z"}]}`}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		switch r.URL.Path {
		case "/device/code":
			s.codes.Add(1)
			fmt.Fprintf(w, `{"device_code":"dc","user_code":"ABCD-EFGH","verification_uri":"%[1]s/device","verification_uri_complete":"%[1]s/device?code=ABCD-EFGH","interval":1,"expires_in":600}`, s.URL)
		case "/device/token":
			if !s.approved.Load() {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"refresh_token":"`+cloudSecret+`","device_id":"dev-1"}`)
		case "/token":
			io.WriteString(w, `{"access_token":"access-1","expires_in":900}`)
		case "/devices/dev-9":
			s.mu.Lock()
			gate := s.signOut
			s.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if r.Context().Err() == nil {
				s.deleted.Add(1)
			}
			w.WriteHeader(204)
		case "/machines":
			s.mu.Lock()
			defer s.mu.Unlock()
			io.WriteString(w, s.list)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func withCloud(t *testing.T, api *cloudStub) (func(*Server), *cloud.Service) {
	t.Helper()
	svc := &cloud.Service{
		Store: cloud.NewStore(dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db"))),
		Clock: cloud.Clock{After: func(time.Duration) <-chan time.Time { return time.After(10 * time.Millisecond) }},
		API:   api.URL,
		Name:  func() string { return "Mac" },
	}
	return func(s *Server) { s.Cloud = svc }, svc
}

func cloudHello(p *phone) {
	p.send(`{"type":"hello","id":"h","clientId":"desktop","protocolVersion":3,"caps":["scopes.v1","registry.v2","cloud.v1"]}`)
	p.recv()
	p.recv()
}

func (p *phone) recvType(typ string) map[string]any {
	p.t.Helper()
	for range 20 {
		if m := p.recv(); m["type"] == typ {
			return m
		}
	}
	p.t.Fatalf("no %s", typ)
	return nil
}

func ownerOnCloud(t *testing.T, api *cloudStub) (*phone, *cloud.Service) {
	t.Helper()
	opt, svc := withCloud(t, api)
	_, _, p := local(t, peer.OwnerOf(1), opt)
	cloudHello(p)
	return p, svc
}

func TestTheOwnerGetsTheCloudStatusOnHelloAndNeverATokenInIt(t *testing.T) {
	p, svc := ownerOnCloud(t, newCloudStub(t))
	m := p.recvType("cloud.status")
	if m["signedIn"] != false || m["apiUrl"] != "" || m["deviceId"] != "" || m["id"] != nil || m["pending"] != nil {
		t.Fatalf("%v", m)
	}
	svc.Store.SaveLogin("https://api.example", "dev-9", cloudSecret)
	svc.Poke()
	m = p.recvType("cloud.status")
	raw, _ := json.Marshal(m)
	if m["signedIn"] != true || m["apiUrl"] != "https://api.example" || m["deviceId"] != "dev-9" || strings.Contains(string(raw), cloudSecret) || strings.Contains(strings.ToLower(string(raw)), "token") {
		t.Fatalf("%s", raw)
	}
}

func TestCloudStatusAnswersItsID(t *testing.T) {
	p, _ := ownerOnCloud(t, newCloudStub(t))
	p.recvType("cloud.status")
	p.send(`{"type":"cloud.status","id":"c1"}`)
	if m := p.recvType("cloud.status"); m["id"] != "c1" || m["signedIn"] != false {
		t.Fatalf("%v", m)
	}
}

func TestCloudLoginRepliesWithTheCodeAndAskingAgainGetsTheSameOne(t *testing.T) {
	api := newCloudStub(t)
	p, _ := ownerOnCloud(t, api)
	p.recvType("cloud.status")
	p.send(`{"type":"cloud.login","id":"l1","api":"` + api.URL + `"}`)
	var first map[string]any
	for range 5 {
		if m := p.recvType("cloud.login"); m["id"] == "l1" {
			first = m
			break
		}
	}
	if first["userCode"] != "ABCD-EFGH" || first["verificationUri"] != api.URL+"/device" || first["verificationUriComplete"] != api.URL+"/device?code=ABCD-EFGH" || first["expiresAt"].(float64) < float64(time.Now().UnixMilli()) {
		t.Fatalf("%v", first)
	}
	p.send(`{"type":"cloud.login","id":"l2"}`)
	for range 5 {
		if m := p.recvType("cloud.login"); m["id"] == "l2" {
			if m["userCode"] != "ABCD-EFGH" || m["expiresAt"] != first["expiresAt"] || api.codes.Load() != 1 {
				t.Fatalf("%v, %d codes", m, api.codes.Load())
			}
			return
		}
	}
	t.Fatal("no answer to the second login")
}

func TestCloudLoginPushesAStatusWithTheCodeWhilePending(t *testing.T) {
	api := newCloudStub(t)
	p, _ := ownerOnCloud(t, api)
	p.send(`{"type":"cloud.login","id":"l1","api":"` + api.URL + `"}`)
	for range 10 {
		m := p.recvType("cloud.status")
		if pending, _ := m["pending"].(map[string]any); pending["userCode"] == "ABCD-EFGH" {
			return
		}
	}
	t.Fatal("no pending status pushed")
}

func TestCloudLoginPushesTheStatusWhenTheCodeIsApproved(t *testing.T) {
	api := newCloudStub(t)
	p, _ := ownerOnCloud(t, api)
	p.send(`{"type":"cloud.login","id":"l1","api":"` + api.URL + `"}`)
	api.approved.Store(true)
	for range 20 {
		m := p.recvType("cloud.status")
		if m["signedIn"] == true {
			if m["deviceId"] != "dev-1" || m["apiUrl"] != api.URL || m["pending"] != nil || m["id"] != nil {
				t.Fatalf("%v", m)
			}
			return
		}
	}
	t.Fatal("never signed in")
}

func TestCloudLoginWhileSignedInIsAnError(t *testing.T) {
	api := newCloudStub(t)
	p, svc := ownerOnCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	p.send(`{"type":"cloud.login","id":"l1"}`)
	if m := p.recvType("error"); m["id"] != "l1" || !strings.Contains(m["message"].(string), "already signed in") {
		t.Fatalf("%v", m)
	}
}

func TestCloudLogoutSignsOutAndKeepsTheKey(t *testing.T) {
	api := newCloudStub(t)
	p, svc := ownerOnCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	before, _, _ := svc.Store.Identity()
	p.send(`{"type":"cloud.logout","id":"o1"}`)
	for range 5 {
		if m := p.recvType("cloud.status"); m["id"] == "o1" {
			if m["signedIn"] != false || m["deviceId"] != "" {
				t.Fatalf("%v", m)
			}
			if after, _, _ := svc.Store.Identity(); after != before {
				t.Fatal("logout replaced the key")
			}
			return
		}
	}
	t.Fatal("no answer to logout")
}

func TestCloudMachinesProxiesTheApiList(t *testing.T) {
	api := newCloudStub(t)
	p, svc := ownerOnCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	p.send(`{"type":"cloud.machines","id":"m1"}`)
	m := p.recvType("cloud.machines")
	raw, _ := json.Marshal(m)
	want := `{"id":"m1","machines":[{"addresses":["100.64.0.5"],"hostId":"h1","name":"Mac","publicKey":"k1","updatedAt":1800000000000}],"type":"cloud.machines"}`
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
}

func TestCloudMachinesWhileSignedOutIsAnError(t *testing.T) {
	p, _ := ownerOnCloud(t, newCloudStub(t))
	p.send(`{"type":"cloud.machines","id":"m1"}`)
	if m := p.recvType("error"); m["id"] != "m1" || !strings.Contains(m["message"].(string), "not signed in") {
		t.Fatalf("%v", m)
	}
}

func TestAPairedPhoneIsRefusedEveryCloudVerbAndGetsNoFeed(t *testing.T) {
	api := newCloudStub(t)
	opt, svc := withCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	_, _, p := local(t, peer.FromDevice(devices.Device{ID: "p1", Scopes: devices.PhoneScopes}), opt)
	cloudHello(p)
	for _, raw := range []string{
		`{"type":"cloud.status","id":"1"}`,
		`{"type":"cloud.login","id":"2"}`,
		`{"type":"cloud.logout","id":"3"}`,
		`{"type":"cloud.machines","id":"4"}`,
		`{"type":"cloud.cancel","id":"5"}`,
	} {
		p.send(raw)
		if m := p.recv(); m["type"] != "error" || m["code"] != "scope_denied" {
			t.Fatalf("%s: %v", raw, m)
		}
	}
	if api.codes.Load() != 0 {
		t.Fatal("a phone started a login")
	}
	if row, _ := svc.Store.Get(); !row.SignedIn() {
		t.Fatal("a phone signed the machine out")
	}
}

func TestAnOwnerWithoutTheCloudCapIsToldTheVerbIsMalformed(t *testing.T) {
	opt, _ := withCloud(t, newCloudStub(t))
	_, _, p := local(t, peer.OwnerOf(1), opt)
	helloAs(p)
	p.send(`{"type":"cloud.status","id":"1"}`)
	if m := p.recv(); m["type"] != "error" || m["message"] != "Malformed message" {
		t.Fatalf("%v", m)
	}
}

func TestCloudCancelEndsAPendingLoginAndAnswersWithTheStatus(t *testing.T) {
	p, svc := ownerOnCloud(t, newCloudStub(t))
	p.send(`{"type":"cloud.login","id":"l1"}`)
	p.recvType("cloud.login")
	p.send(`{"type":"cloud.cancel","id":"c1"}`)
	for range 5 {
		if m := p.recvType("cloud.status"); m["id"] == "c1" {
			if m["pending"] != nil || m["signedIn"] != false {
				t.Fatalf("%v", m)
			}
			if st, _ := svc.Status(); st.Pending != nil {
				t.Fatalf("still pending: %+v", st)
			}
			return
		}
	}
	t.Fatal("no answer to cancel")
}

func TestACancelSentRightAfterALoginEndsIt(t *testing.T) {
	for i := range 30 {
		api := newCloudStub(t)
		p, svc := ownerOnCloud(t, api)
		p.send(`{"type":"cloud.login","id":"l1"}`)
		p.send(`{"type":"cloud.cancel","id":"c1"}`)
		var login map[string]any
		for login == nil {
			if m := p.recv(); m["id"] == "l1" {
				login = m
			}
		}
		if login["type"] != "error" {
			t.Fatalf("run %d: the login outlived the cancel sent after it: %v", i, login)
		}
		if st, _ := svc.Status(); st.Pending != nil || api.codes.Load() != 0 {
			t.Fatalf("run %d: pending %+v, %d codes asked", i, st.Pending, api.codes.Load())
		}
	}
}

func TestALoginSentRightAfterALogoutIsNotCancelledByIt(t *testing.T) {
	for i := range 30 {
		p, _ := ownerOnCloud(t, newCloudStub(t))
		p.send(`{"type":"cloud.logout","id":"o1"}`)
		p.send(`{"type":"cloud.login","id":"l1"}`)
		for {
			if m := p.recv(); m["id"] == "l1" {
				if m["type"] != "cloud.login" {
					t.Fatalf("run %d: the logout before it cancelled the login: %v", i, m)
				}
				break
			}
		}
	}
}

func TestALoginSentAfterALogoutDoesNotWaitForTheApiToSignTheOldDeviceOut(t *testing.T) {
	api := newCloudStub(t)
	gate := make(chan struct{})
	api.mu.Lock()
	api.signOut = gate
	api.mu.Unlock()
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	p, svc := ownerOnCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	p.send(`{"type":"cloud.logout","id":"o1"}`)
	p.send(`{"type":"cloud.login","id":"l1"}`)
	for {
		if m := p.recv(); m["id"] == "l1" {
			if m["type"] != "cloud.login" {
				t.Fatalf("the login waited on the old device's sign-out: %v", m)
			}
			break
		}
	}
	release.Do(func() { close(gate) })
}

func TestALogoutSignsTheDeviceOutOfTheAccountEvenIfTheClientLeaves(t *testing.T) {
	api := newCloudStub(t)
	gate := make(chan struct{})
	api.mu.Lock()
	api.signOut = gate
	api.mu.Unlock()
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	p, svc := ownerOnCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	p.send(`{"type":"cloud.logout","id":"o1"}`)
	p.recvType("cloud.status")
	p.ws.CloseNow()
	time.Sleep(100 * time.Millisecond)
	release.Do(func() { close(gate) })
	for range 100 {
		if api.deleted.Load() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the device was never signed out of the account")
}

func TestASlowLogoutDoesNotHoldUpTheConnsOtherMessages(t *testing.T) {
	api := newCloudStub(t)
	gate := make(chan struct{})
	api.mu.Lock()
	api.signOut = gate
	api.mu.Unlock()
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	})
	p, svc := ownerOnCloud(t, api)
	svc.Store.SaveLogin(api.URL, "dev-9", cloudSecret)
	p.send(`{"type":"cloud.logout","id":"o1"}`)
	p.send(`{"type":"cloud.status","id":"s1"}`)
	for range 5 {
		if m := p.recvType("cloud.status"); m["id"] == "s1" {
			close(gate)
			p.recvType("cloud.status")
			return
		}
	}
	t.Fatal("cloud.status waited for the logout")
}
