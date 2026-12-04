package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pocketd/internal/cloud"
	"pocketd/internal/ops"
	"pocketd/internal/state"
	"pocketd/internal/statedb"
	"pocketd/internal/terminal"
)

const cliSecret = "refresh-secret-123"

type cliAPI struct {
	*httptest.Server
	pending  atomic.Int32
	expired  atomic.Bool
	noLink   atomic.Bool
	codeGate atomic.Pointer[chan struct{}]
	mu       sync.Mutex
	puts     []string
}

func newCLIAPI(t *testing.T) *cliAPI {
	t.Helper()
	a := &cliAPI{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/device/code":
			if gate := a.codeGate.Load(); gate != nil {
				<-*gate
			}
			io.WriteString(w, `{"device_code":"dc","user_code":"WDJ-MJH","verification_uri":"`+a.URL+`/device",`+a.complete()+`"interval":1,"expires_in":600}`)
		case r.URL.Path == "/device/token" && a.expired.Load():
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"expired_token"}`)
		case r.URL.Path == "/device/token" && a.pending.Add(-1) >= 0:
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"authorization_pending"}`)
		case r.URL.Path == "/device/token":
			io.WriteString(w, `{"refresh_token":"`+cliSecret+`","device_id":"dev-1"}`)
		case r.URL.Path == "/token":
			io.WriteString(w, `{"access_token":"access-1","expires_in":900}`)
		case r.URL.Path == "/account":
			io.WriteString(w, `{"login":"mingo023","provider":"github","created_at":"2026-12-01T10:00:00.000Z"}`)
		default:
			a.mu.Lock()
			a.puts = append(a.puts, r.Method+" "+r.URL.Path+" "+string(body))
			a.mu.Unlock()
		}
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *cliAPI) complete() string {
	if a.noLink.Load() {
		return ""
	}
	return `"verification_uri_complete":"` + a.URL + `/device?code=WDJ-MJH",`
}

func (a *cliAPI) reports() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.puts...)
}

func fast(t *testing.T) {
	t.Helper()
	loginTick = 5 * time.Millisecond
	loginClock = cloud.Clock{After: func(time.Duration) <-chan time.Time { return time.After(5 * time.Millisecond) }}
	t.Cleanup(func() { loginTick, loginClock = time.Second, cloud.Clock{} })
}

func cliName() string {
	host, _ := os.Hostname()
	return cloud.CleanName(computerName(host))
}

func noDaemon(t *testing.T) string { return filepath.Join(t.TempDir(), "none.sock") }

func readRow(t *testing.T, home string) (cloud.Row, string) {
	t.Helper()
	db, err := statedb.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hostID, _ := state.HostID(db)
	row, err := cloud.NewStore(db).Get()
	if err != nil {
		t.Fatal(err)
	}
	return row, hostID
}

func TestLoginPrintsTheLinkAndCodeStoresTheDeviceAndReportsOnce(t *testing.T) {
	fast(t)
	api, home := newCLIAPI(t), t.TempDir()
	var out bytes.Buffer
	if err := loginCmd(noDaemon(t), home, []string{"--api", api.URL}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{api.URL + "/device", "WDJ-MJH", api.URL + "/device?code=WDJ-MJH", "Signed in to " + api.URL + " as device " + cliName(), "Reported this machine"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	row, hostID := readRow(t, home)
	if row.DeviceID != "dev-1" || row.RefreshToken != cliSecret || row.API != api.URL {
		t.Fatalf("row %+v", row)
	}
	puts := api.reports()
	if len(puts) != 1 || !strings.HasPrefix(puts[0], "PUT /machines/"+hostID+" ") {
		t.Fatalf("reports %v", puts)
	}
	if strings.Contains(out.String(), cliSecret) {
		t.Fatalf("the output has the refresh token:\n%s", out.String())
	}
}

func TestLoginWaitsThroughPendingAndTakesTheApiFromTheEnvironment(t *testing.T) {
	fast(t)
	api, home := newCLIAPI(t), t.TempDir()
	api.pending.Store(3)
	t.Setenv("ZOES_API", api.URL)
	var out bytes.Buffer
	if err := loginCmd(noDaemon(t), home, nil, &out); err != nil {
		t.Fatal(err)
	}
	if row, _ := readRow(t, home); row.DeviceID != "dev-1" || row.API != api.URL {
		t.Fatalf("row %+v", row)
	}
}

func TestLoginWithAnExpiredCodeFailsAndStoresNothing(t *testing.T) {
	fast(t)
	api, home := newCLIAPI(t), t.TempDir()
	api.expired.Store(true)
	err := loginCmd(noDaemon(t), home, []string{"--api", api.URL}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err %v", err)
	}
	if row, _ := readRow(t, home); row.DeviceID != "" || row.RefreshToken != "" {
		t.Fatalf("row %+v", row)
	}
	if len(api.reports()) != 0 {
		t.Fatal("reported without signing in")
	}
}

func TestLoginThroughARunningPocketdWithAnExpiredCodeFailsAndSaysSo(t *testing.T) {
	fast(t)
	api := newCLIAPI(t)
	api.expired.Store(true)
	sock, svc := aDaemon(t, api)
	err := loginCmd(sock, t.TempDir(), []string{"--api", api.URL}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err %v", err)
	}
	if st, _ := svc.Status(); st.Error != "" || st.SignedIn {
		t.Fatalf("status %+v", st)
	}
}

func TestLoginWhileSignedInSaysSoAndExitsCleanUnlessForced(t *testing.T) {
	fast(t)
	api, home := newCLIAPI(t), t.TempDir()
	if err := loginCmd(noDaemon(t), home, []string{"--api", api.URL}, io.Discard); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := loginCmd(noDaemon(t), home, []string{"--api", api.URL}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Already signed in to "+api.URL+" as device "+cliName()) || strings.Contains(out.String(), "WDJ") {
		t.Fatalf("output:\n%s", out.String())
	}
	out.Reset()
	if err := loginCmd(noDaemon(t), home, []string{"--api", api.URL, "--force"}, &out); err != nil || !strings.Contains(out.String(), "WDJ-MJH") {
		t.Fatalf("err %v, output:\n%s", err, out.String())
	}
}

func TestLoginRefusesAnApiThatIsNotAUrlAndAnUnknownFlag(t *testing.T) {
	for _, args := range [][]string{{"--api", "api.zoes.app"}, {"--api"}, {"--nope"}} {
		if err := loginCmd(noDaemon(t), t.TempDir(), args, io.Discard); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

func TestCtrlCCancelsALoginAndSignsNothingIn(t *testing.T) {
	api, home := newCLIAPI(t), t.TempDir()
	api.pending.Store(1 << 20)
	var out bytes.Buffer
	err := withCloudStore(home, func(store *cloud.Store, _ string) error {
		svc := &cloud.Service{Store: store, API: api.URL, Name: func() string { return "Mac" },
			Clock: cloud.Clock{After: func(time.Duration) <-chan time.Time { return time.After(5 * time.Millisecond) }}}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(50 * time.Millisecond); cancel() }()
		err := login(ctx, inProcess{svc}, api.URL, false, &out, 5*time.Millisecond)
		if st, _ := svc.Status(); st.Pending != nil {
			t.Error("the pending login lives on")
		}
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("err %v", err)
	}
	if row, _ := readRow(t, home); row.RefreshToken != "" {
		t.Fatalf("row %+v", row)
	}
}

func TestLogoutForgetsTheDeviceButKeepsTheMachineKeyAndHostID(t *testing.T) {
	fast(t)
	api, home := newCLIAPI(t), t.TempDir()
	loginCmd(noDaemon(t), home, []string{"--api", api.URL}, io.Discard)
	var keyBefore, keyAfter string
	var hostBefore string
	withCloudStore(home, func(s *cloud.Store, h string) error { keyBefore, _, _ = s.Identity(); hostBefore = h; return nil })
	var out bytes.Buffer
	if err := logoutCmd(noDaemon(t), home, nil, &out); err != nil {
		t.Fatal(err)
	}
	row, hostAfter := readRow(t, home)
	withCloudStore(home, func(s *cloud.Store, _ string) error { keyAfter, _, _ = s.Identity(); return nil })
	if row.SignedIn() || row.DeviceID != "" || keyAfter != keyBefore || keyBefore == "" || hostAfter != hostBefore {
		t.Fatalf("row %+v, key kept %v, host kept %v", row, keyAfter == keyBefore, hostAfter == hostBefore)
	}
	if !strings.Contains(out.String(), "Signed out") {
		t.Fatal(out.String())
	}
}

func aDaemon(t *testing.T, api *cliAPI) (sock string, svc *cloud.Service) {
	t.Helper()
	sock = sockPath(t)
	home := t.TempDir()
	db, err := statedb.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc = &cloud.Service{Store: cloud.NewStore(db), API: api.URL, Name: func() string { return "Mac" }, Ctx: ctx,
		Clock: cloud.Clock{After: func(time.Duration) <-chan time.Time { return time.After(5 * time.Millisecond) }}}
	ln, err := ops.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	srv := &ops.Server{Terminals: terminal.NewManager(), Cloud: cloudOps(svc)}
	go srv.Serve(ln)
	return sock, svc
}

func TestLoginThroughARunningPocketdLetsTheDaemonStoreIt(t *testing.T) {
	fast(t)
	api := newCLIAPI(t)
	api.pending.Store(2)
	sock, svc := aDaemon(t, api)
	var out bytes.Buffer
	if err := loginCmd(sock, t.TempDir(), []string{"--api", api.URL}, &out); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.Store.Get()
	if row.DeviceID != "dev-1" || row.RefreshToken != cliSecret || !strings.Contains(out.String(), "WDJ-MJH") {
		t.Fatalf("row %+v\n%s", row, out.String())
	}
	if strings.Contains(out.String(), cliSecret) {
		t.Fatal("the output has the refresh token")
	}
	out.Reset()
	if err := loginCmd(sock, t.TempDir(), []string{"--api", api.URL}, &out); err != nil || !strings.Contains(out.String(), "Already signed in") {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	if err := logoutCmd(sock, t.TempDir(), nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if row, _ := svc.Store.Get(); row.SignedIn() {
		t.Fatal("still signed in")
	}
}

func TestCloudOpsSecondLoginGetsTheSameCodeAndCancelEndsIt(t *testing.T) {
	api := newCLIAPI(t)
	api.pending.Store(1 << 20)
	_, svc := aDaemon(t, api)
	do := func(ctx context.Context, m ops.Msg) ops.Msg { return cloudOps(svc)(m)(ctx) }
	a := do(context.Background(), ops.Msg{Op: "cloud.login"})
	b := do(context.Background(), ops.Msg{Op: "cloud.login"})
	if a.Cloud == nil || a.Cloud.Pending == nil || b.Cloud.Pending == nil || *a.Cloud.Pending != *b.Cloud.Pending {
		t.Fatalf("%+v %+v", a, b)
	}
	if m := do(context.Background(), ops.Msg{Op: "cloud.cancel"}); m.Cloud == nil || m.Cloud.Pending != nil {
		t.Fatalf("%+v", m)
	}
	svc.Store.SaveLogin(api.URL, "dev-9", cliSecret)
	if m := do(context.Background(), ops.Msg{Op: "cloud.login"}); m.Ev != "error" || !strings.Contains(m.Error, "already signed in") {
		t.Fatalf("%+v", m)
	}
}

func TestLoginWithoutACompleteLinkPrintsTheLinkAndTheCode(t *testing.T) {
	fast(t)
	api := newCLIAPI(t)
	api.noLink.Store(true)
	var out bytes.Buffer
	if err := loginCmd(noDaemon(t), t.TempDir(), []string{"--api", api.URL}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), api.URL+"/device\n") || !strings.Contains(out.String(), "enter the code WDJ-MJH") || strings.Contains(out.String(), "?code=") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestALoginReplyKeepsTheCodeTheLoginReturnedWhenTheStatusHasMovedOn(t *testing.T) {
	signedIn := cloud.Status{SignedIn: true, API: "https://api.zoes.app", DeviceID: "dev-1"}
	code := cloud.Pending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device", ExpiresAt: 1800000600000}
	got := loginReply(signedIn, code)
	if got.Pending == nil || got.Pending.UserCode != "WDJ-MJH" || got.Pending.ExpiresAt != code.ExpiresAt || !got.SignedIn || got.DeviceID != "dev-1" {
		t.Fatalf("%+v %+v", got, got.Pending)
	}
}

func TestCtrlCWhileTheDaemonWaitsOnTheApiCancelsAtOnce(t *testing.T) {
	fast(t)
	api := newCLIAPI(t)
	gate := make(chan struct{})
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	api.codeGate.Store(&gate)
	sock, svc := aDaemon(t, api)
	ctx, interrupt := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- login(ctx, viaDaemon{sock}, api.URL, false, io.Discard, loginTick) }()
	time.Sleep(200 * time.Millisecond)
	interrupt()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "cancelled") {
			t.Fatalf("err %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("login waited for the daemon's reply")
	}
	release.Do(func() { close(gate) })
	time.Sleep(100 * time.Millisecond)
	if st, _ := svc.Status(); st.Pending != nil || st.SignedIn {
		t.Fatalf("the daemon went on with the login: %+v", st)
	}
}

func TestACLIThatLeavesBeforeTheCodeComesBackEndsTheLogin(t *testing.T) {
	api := newCLIAPI(t)
	gate := make(chan struct{})
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	api.codeGate.Store(&gate)
	sock, svc := aDaemon(t, api)
	c, err := dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send(ops.Msg{Op: "cloud.login", API: api.URL}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	c.Close()
	time.Sleep(100 * time.Millisecond)
	release.Do(func() { close(gate) })
	time.Sleep(100 * time.Millisecond)
	if st, _ := svc.Status(); st.Pending != nil || st.SignedIn {
		t.Fatalf("the daemon went on with a login nobody waits for: %+v", st)
	}
}

func TestACancelSentRightAfterALoginOnOneOpsConnEndsIt(t *testing.T) {
	for i := range 30 {
		api := newCLIAPI(t)
		api.pending.Store(1 << 20)
		sock, svc := aDaemon(t, api)
		c, err := dial(sock)
		if err != nil {
			t.Fatal(err)
		}
		c.Send(ops.Msg{Op: "cloud.login", ID: "l1"})
		c.Send(ops.Msg{Op: "cloud.cancel", ID: "c1"})
		for range 2 {
			if _, err := c.Recv(); err != nil {
				t.Fatal(err)
			}
		}
		c.Close()
		// The login may get its code before the cancel lands; either way the cancel ends it.
		if st, _ := svc.Status(); st.Pending != nil {
			t.Fatalf("run %d: the login outlived the cancel sent after it: %+v", i, st.Pending)
		}
	}
}

func TestTheGeneralStatusNeverCarriesAPendingCode(t *testing.T) {
	st := cloud.Status{SignedIn: true, API: "https://api.zoes.app", DeviceID: "dev-1", Pending: &cloud.Pending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device"}}
	got := statusCloud(st)
	if got == nil || got.Pending != nil || !got.SignedIn || got.DeviceID != "dev-1" {
		t.Fatalf("%+v", got)
	}
	if statusCloud(cloud.Status{}) != nil {
		t.Fatal("a machine that never signed in shows a cloud line")
	}
}

func TestALoginSentAfterALogoutIsNotCancelledByIt(t *testing.T) {
	api := newCLIAPI(t)
	api.pending.Store(1 << 20)
	_, svc := aDaemon(t, api)
	do := cloudOps(svc)
	logout := do(ops.Msg{Op: "cloud.logout", ID: "o1"})
	login := do(ops.Msg{Op: "cloud.login", ID: "l1"})
	if m := logout(context.Background()); m.Ev != "cloud" {
		t.Fatalf("%+v", m)
	}
	if m := login(context.Background()); m.Ev != "cloud" || m.Cloud.Pending == nil {
		t.Fatalf("the logout before it cancelled the login: %+v", m)
	}
}
