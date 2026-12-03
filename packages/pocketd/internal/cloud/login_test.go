package cloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func newService(t *testing.T, api *stubAPI) (*Service, *Store, *clock) {
	t.Helper()
	store := newStore(t)
	clk := newClock()
	return &Service{Store: store, Clock: clk.Clock(), API: api.URL, Name: func() string { return "Mingo's Mac" }}, store, clk
}

func waitStatus(t *testing.T, s *Service, ok func(Status) bool) Status {
	t.Helper()
	for range 200 {
		st, err := s.Status()
		if err != nil {
			t.Fatal(err)
		}
		if ok(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("status never reached the wanted state")
	return Status{}
}

func TestALoginApprovedOnTheFirstPollStoresTheDevice(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	p, err := s.Login(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if p.UserCode != "WDJ-MJH" || !strings.HasSuffix(p.VerificationURI, "/device") {
		t.Fatalf("pending %+v", p)
	}
	waitStatus(t, s, func(st Status) bool { return st.SignedIn })
	row, _ := store.Get()
	if row.DeviceID != "dev-1" || row.RefreshToken != secret || row.API != api.URL {
		t.Fatalf("row %+v", row)
	}
	body := jsonBody(t, api.last("/device/code").Body)
	if body["kind"] != "desktop" || body["name"] != "Mingo's Mac" {
		t.Fatalf("device/code body %v", body)
	}
	if got := jsonBody(t, api.last("/device/token").Body)["device_code"]; got != "dc-1" {
		t.Fatalf("device/token body %v", got)
	}
}

func TestALoginWaitsThroughPendingAtTheIntervalTheApiGave(t *testing.T) {
	api := newStub(t)
	pending := stubReply{400, `{"error":"authorization_pending"}`}
	api.device = []stubReply{pending, pending, {200, `{"refresh_token":"` + secret + `","device_id":"dev-1"}`}}
	clk := newClock()
	g, err := Poll(context.Background(), NewClient(api.URL, nil), DeviceCode{DeviceCode: "dc-1", Interval: 5, ExpiresIn: 600}, clk.Clock())
	if err != nil || g.DeviceID != "dev-1" {
		t.Fatalf("grant %+v, err %v", g, err)
	}
	if want := []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second}; !slices.Equal(clk.durations(), want) {
		t.Fatalf("waits %v, want %v", clk.durations(), want)
	}
	if api.count("/device/token") != 3 {
		t.Fatalf("polled %d times", api.count("/device/token"))
	}
}

func TestALoginWhoseCodeExpiredFailsAndStoresNothing(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"expired_token"}`}}
	s, store, _ := newService(t, api)
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	st := waitStatus(t, s, func(st Status) bool { return st.Pending == nil })
	if st.SignedIn || st.Error != "" || !st.Expired {
		t.Fatalf("status %+v", st)
	}
	if row, _ := store.Get(); row.DeviceID != "" || row.RefreshToken != "" {
		t.Fatalf("row %+v", row)
	}
}

func TestACodeThatPassesItsOwnDeadlineEndsQuietlyToo(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, _, _ := newService(t, api)
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	st := waitStatus(t, s, func(st Status) bool { return st.Pending == nil })
	if st.SignedIn || st.Error != "" || !st.Expired {
		t.Fatalf("status %+v", st)
	}
}

func TestTheNextLoginForgetsThatTheLastCodeExpired(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"expired_token"}`}}
	s, _, _ := newService(t, api)
	s.Login(context.Background(), "", false)
	waitStatus(t, s, func(st Status) bool { return st.Expired })
	api.set(func() { api.device = []stubReply{{400, `{"error":"authorization_pending"}`}} })
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Status(); st.Expired || st.Pending == nil {
		t.Fatalf("status %+v", st)
	}
}

func TestALoginGivesUpOnceItsOwnDeadlinePasses(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	clk := newClock()
	_, err := Poll(context.Background(), NewClient(api.URL, nil), DeviceCode{DeviceCode: "dc", Interval: 100, ExpiresIn: 250}, clk.Clock())
	if !errors.Is(err, ErrCodeExpired) {
		t.Fatalf("err %v", err)
	}
}

func TestALoginKeepsPollingThroughAServerError(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{503, `down`}, {200, `{"refresh_token":"r","device_id":"d"}`}}
	g, err := Poll(context.Background(), NewClient(api.URL, nil), DeviceCode{DeviceCode: "dc", Interval: 1, ExpiresIn: 600}, newClock().Clock())
	if err != nil || g.DeviceID != "d" {
		t.Fatalf("grant %+v, err %v", g, err)
	}
}

func TestACancelledLoginStoresNothing(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, store, _ := newService(t, api)
	ctx, cancel := context.WithCancel(context.Background())
	s.Ctx = ctx
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	cancel()
	time.Sleep(50 * time.Millisecond)
	if row, _ := store.Get(); row.RefreshToken != "" {
		t.Fatalf("row %+v", row)
	}
}

func TestALoginWhileSignedInIsRefusedUnlessForced(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "old", "old-token")
	if _, err := s.Login(context.Background(), "", false); !errors.Is(err, ErrAlreadySignedIn) {
		t.Fatalf("err %v", err)
	}
	if api.count("/device/code") != 0 {
		t.Fatal("asked the api for a code")
	}
	if _, err := s.Login(context.Background(), "", true); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, s, func(st Status) bool { return st.DeviceID == "dev-1" })
}

func TestASecondLoginWhilePendingGetsTheSameCode(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, _, _ := newService(t, api)
	first, err := s.Login(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Login(context.Background(), "http://elsewhere.invalid", false)
	if err != nil || second != first {
		t.Fatalf("second %+v, %v; first %+v", second, err, first)
	}
	if api.count("/device/code") != 1 {
		t.Fatalf("asked for %d codes", api.count("/device/code"))
	}
	st, _ := s.Status()
	if st.Pending == nil || *st.Pending != first {
		t.Fatalf("status %+v", st)
	}
}

func TestLoginTellsWhoWaitsOnChangedWhenItEnds(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}, {200, `{"refresh_token":"r","device_id":"d"}`}}
	s, _, _ := newService(t, api)
	changed := s.Changed()
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("no change announced for the pending code")
	}
	changed = s.Changed()
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("no change announced for the sign-in")
	}
}

func TestALoginNamesAnApiThatIsNotAUrlBeforeAskingIt(t *testing.T) {
	api := newStub(t)
	s, _, _ := newService(t, api)
	if _, err := s.Login(context.Background(), "api.zoes.app", false); err == nil {
		t.Fatal("accepted a base with no scheme")
	}
}

func TestLogoutForgetsTheDeviceButKeepsTheMachineKey(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	pubBefore, _, _ := store.Identity()
	if err := s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, _ := store.Get()
	if row.SignedIn() || row.DeviceID != "" || row.API != "" {
		t.Fatalf("row %+v", row)
	}
	if pubAfter, _, _ := store.Identity(); pubAfter != pubBefore {
		t.Fatal("logout replaced the machine key")
	}
}

func TestLogoutEndsAPendingLogin(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, _, _ := newService(t, api)
	s.Login(context.Background(), "", false)
	s.Logout(context.Background())
	st, _ := s.Status()
	if st.Pending != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestARedirectIsNotFollowedSoARefreshTokenStaysWithTheApi(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 512)
		n, _ := r.Body.Read(b)
		leaked = string(b[:n])
	}))
	defer other.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer api.Close()
	_, err := NewClient(api.URL, nil).AccessToken(context.Background(), secret)
	if err == nil || leaked != "" {
		t.Fatalf("err %v, leaked %q", err, leaked)
	}
}

func TestMachinesReadTheApisList(t *testing.T) {
	api := newStub(t)
	api.list = stubReply{200, `{"machines":[{"host_id":"h1","device_id":"d1","name":"A","public_key":"k1","addresses":["100.1.1.1"],"updated_at":"2026-12-02T10:00:00.000Z"},{"host_id":"h2","device_id":"d1","name":"B","public_key":"k2","addresses":[],"updated_at":"2026-12-02T10:00:01.500Z"}]}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	list, err := s.Machines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ms := list.Machines
	if len(ms) != 2 || ms[0].HostID != "h1" || ms[0].PublicKey != "k1" || ms[0].UpdatedAt != 1796205600000 || ms[1].HostID != "h2" || ms[1].UpdatedAt != 1796205601500 {
		t.Fatalf("machines %+v", ms)
	}
	if got := api.last("/machines").Auth; got != "Bearer access-1" {
		t.Fatalf("auth %q", got)
	}
	if body := jsonBody(t, api.last("/token").Body); body["audience"] != "api" || body["refresh_token"] != secret {
		t.Fatalf("token body %v", body)
	}
}

func TestMachinesWhileSignedOutAsksNothing(t *testing.T) {
	api := newStub(t)
	s, _, _ := newService(t, api)
	if _, err := s.Machines(context.Background()); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("err %v", err)
	}
	if len(api.paths()) != 0 {
		t.Fatalf("calls %v", api.paths())
	}
}

func TestMachinesFromADeviceTheApiSignedOutClearTheToken(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{401, `{"error":"invalid_grant"}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	if _, err := s.Machines(context.Background()); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("err %v", err)
	}
	if row, _ := store.Get(); row.SignedIn() {
		t.Fatal("token kept")
	}
}

func TestAPendingLoginCarriesTheLinkWithTheCodeWhenTheApiSendsOne(t *testing.T) {
	api := newStub(t)
	api.complete = "/device?code=WDJ-MJH"
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, _, _ := newService(t, api)
	p, err := s.Login(context.Background(), "", false)
	if err != nil || p.VerificationURIComplete != api.URL+"/device?code=WDJ-MJH" || p.VerificationURI != api.URL+"/device" {
		t.Fatalf("%+v, %v", p, err)
	}
	s.Cancel()
	api.complete = ""
	if p, err = s.Login(context.Background(), "", false); err != nil || p.VerificationURIComplete != "" || p.VerificationURI == "" {
		t.Fatalf("without the field: %+v, %v", p, err)
	}
}

func TestAnUnknownDeviceCodeEndsTheLoginAtOnce(t *testing.T) {
	api := newStub(t)
	api.device = []stubReply{{400, `{"error":"invalid_grant"}`}}
	_, err := Poll(context.Background(), NewClient(api.URL, nil), DeviceCode{DeviceCode: "dc", Interval: 1, ExpiresIn: 600}, newClock().Clock())
	var se *StatusError
	if !errors.As(err, &se) || se.Code != "invalid_grant" || api.count("/device/token") != 1 {
		t.Fatalf("err %v after %d polls", err, api.count("/device/token"))
	}
}
