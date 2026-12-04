package cloud

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"pocketd/internal/cloud/cloudtest"
)

type env struct {
	api   *stubAPI
	store *Store
	clk   *clock
	r     *Reporter
	addrs []string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{api: newStub(t), store: newStore(t), clk: newClock(), addrs: []string{"100.64.0.5", "192.168.1.20"}}
	if err := e.store.SaveLogin(e.api.URL, "dev-1", secret); err != nil {
		t.Fatal(err)
	}
	e.r = &Reporter{Store: e.store, Clock: e.clk.Clock(), HostID: "host-abc", Name: func() string { return "Mingo's Mac" }, Addrs: func() []string { return e.addrs }}
	return e
}

func logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return &buf
}

func TestAReportSendsTheMachineWithAFreshAccessToken(t *testing.T) {
	e := newEnv(t)
	if err := e.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := e.api.paths(); !slices.Equal(got, []string{"POST /token", "PUT /machines/host-abc"}) {
		t.Fatalf("calls %v", got)
	}
	tok := jsonBody(t, e.api.calls[0].Body)
	if tok["refresh_token"] != secret || tok["audience"] != "api" {
		t.Fatalf("token body %v", tok)
	}
	put := e.api.calls[1]
	if put.Auth != "Bearer access-1" {
		t.Fatalf("auth %q", put.Auth)
	}
	body := jsonBody(t, put.Body)
	pub, _, _ := e.store.Identity()
	if body["name"] != "Mingo's Mac" || body["public_key"] != pub {
		t.Fatalf("body %v", body)
	}
	if got, _ := json.Marshal(body["addresses"]); string(got) != `["100.64.0.5","192.168.1.20"]` {
		t.Fatalf("addresses %s", got)
	}
	der, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(der) < 80 {
		t.Fatalf("public key isn't base64 DER: %v", err)
	}
	if strings.Contains(put.Body, secret) || strings.Contains(put.Auth, secret) {
		t.Fatal("the refresh token went to /machines")
	}
}

func TestAnAddressChangeReportsAgainAndNoChangeDoesNot(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.r.Step(ctx)
	e.r.Step(ctx)
	e.clk.advance(time.Hour)
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 1 {
		t.Fatalf("%d reports with nothing changed", n)
	}
	e.addrs = []string{"100.64.0.5", "192.168.1.99"}
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 2 {
		t.Fatalf("%d reports after a change", n)
	}
	if got := jsonBody(t, e.api.last("/machines/host-abc").Body)["addresses"]; got.([]any)[1] != "192.168.1.99" {
		t.Fatalf("sent %v", got)
	}
}

func TestAReportRepeatsAfterSixHours(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.r.Step(ctx)
	e.clk.advance(6*time.Hour - time.Minute)
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 1 {
		t.Fatalf("%d reports before 6h", n)
	}
	e.clk.advance(2 * time.Minute)
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 2 {
		t.Fatalf("%d reports after 6h", n)
	}
}

func TestAReporterThatIsSignedOutAsksTheApiNothing(t *testing.T) {
	e := newEnv(t)
	e.store.Logout("dev-1")
	if err := e.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.api.paths()) != 0 {
		t.Fatalf("calls %v", e.api.paths())
	}
}

func TestA401FromTokenClearsTheRefreshTokenAndStops(t *testing.T) {
	e := newEnv(t)
	buf := logs(t)
	signedOut := 0
	e.r.OnSignedOut = func() { signedOut++ }
	e.api.token = stubReply{401, `{"error":"invalid_grant"}`}
	ctx := context.Background()
	if err := e.r.Step(ctx); err != nil {
		t.Fatal(err)
	}
	row, _ := e.store.Get()
	if row.SignedIn() || signedOut != 1 {
		t.Fatalf("row %+v, signedOut %d", row, signedOut)
	}
	if !strings.Contains(buf.String(), "signed out of Zoes Cloud") {
		t.Fatalf("log %q", buf)
	}
	e.r.Step(ctx)
	if n := e.api.count("/token"); n != 1 {
		t.Fatalf("asked for a token %d times", n)
	}
	if e.api.count("/machines/host-abc") != 0 {
		t.Fatal("reported after being signed out")
	}
}

func TestASignedOutClearLeavesALaterLoginAlone(t *testing.T) {
	e := newEnv(t)
	e.store.SaveLogin(e.api.URL, "dev-2", "newer-token")
	e.store.ClearRefresh("dev-1")
	if row, _ := e.store.Get(); !row.SignedIn() {
		t.Fatal("cleared the newer login's token")
	}
}

func TestA403FromTheMachineStopsUntilTheNextLogin(t *testing.T) {
	e := newEnv(t)
	buf := logs(t)
	e.api.put = stubReply{403, `{"error":"bound_to_another_device"}`}
	ctx := context.Background()
	if err := e.r.Step(ctx); err != nil {
		t.Fatal(err)
	}
	e.addrs = []string{"10.0.0.2"}
	e.r.Step(ctx)
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 1 {
		t.Fatalf("%d PUTs after a 403", n)
	}
	if !strings.Contains(buf.String(), "another device owns it") {
		t.Fatalf("log %q", buf)
	}
	e.api.put = stubReply{200, `{}`}
	e.store.SaveLogin(e.api.URL, "dev-2", "token-2")
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 2 {
		t.Fatalf("%d PUTs after a new login", n)
	}
}

func TestAServerErrorBacksOffFromOneSecondToFiveMinutes(t *testing.T) {
	e := newEnv(t)
	logs(t)
	e.api.put = stubReply{503, `down`}
	ctx, cancel := context.WithCancel(context.Background())
	e.clk.end, e.clk.stop = cancel, 11
	e.r.Run(ctx)
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, 64 * time.Second, 128 * time.Second, 256 * time.Second, 5 * time.Minute, 5 * time.Minute}
	if got := e.clk.durations(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("waits %v, want %v", got, want)
	}
}

func TestABackoffEndsWithTheFirstReportThatWorks(t *testing.T) {
	e := newEnv(t)
	logs(t)
	e.api.put = stubReply{503, `down`}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	e.clk.end, e.clk.stop = func() {
		calls++
		if calls == 2 {
			e.api.set(func() { e.api.put = stubReply{200, `{}`} })
		}
		if calls == 4 {
			cancel()
		}
	}, 1
	e.r.Run(ctx)
	if got := e.clk.durations(); got[0] != time.Second || got[1] != 2*time.Second || got[2] != time.Minute || got[3] != time.Minute {
		t.Fatalf("waits %v", got)
	}
}

func TestAWakeReportsWithoutWaitingForTheNextCheck(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.r.Wake()
	done := make(chan struct{})
	go func() { e.r.Run(ctx); close(done) }()
	for range 200 {
		if e.api.count("/machines/host-abc") > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no report")
}

func TestTheRefreshTokenIsInNoLogLineAndNoStatusWhateverTheApiAnswers(t *testing.T) {
	for name, set := range map[string]func(*stubAPI){
		"5xx on token": func(a *stubAPI) { a.token = stubReply{500, `{"error":"` + secret + `","echo":"` + secret + `"}`} },
		"5xx on put":   func(a *stubAPI) { a.put = stubReply{502, secret} },
		"401":          func(a *stubAPI) { a.token = stubReply{401, secret} },
		"403":          func(a *stubAPI) { a.put = stubReply{403, secret} },
		"bad json":     func(a *stubAPI) { a.token = stubReply{200, secret} },
		"long error":   func(a *stubAPI) { a.put = stubReply{400, `{"error":"` + strings.Repeat(secret, 20) + `"}`} },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			buf := logs(t)
			set(e.api)
			e.r.Step(context.Background())
			e.api.Close()
			e.store.SaveLogin(e.api.URL, "dev-1", secret)
			e.r.Step(context.Background())
			s := &Service{Store: e.store, Clock: e.clk.Clock(), API: e.api.URL}
			st, _ := s.Status()
			out, _ := json.Marshal(st)
			_, merr := s.Machines(context.Background())
			if strings.Contains(buf.String(), secret) || strings.Contains(string(out), secret) || merr != nil && strings.Contains(merr.Error(), secret) {
				t.Fatalf("token leaked\nlog: %s\nstatus: %s\nmachines: %v", buf, out, merr)
			}
		})
	}
}

func TestARunReportsAtStartEvenWhenNothingChanged(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	e.clk.end, e.clk.stop = cancel, 1
	e.r.Run(ctx)
	if n := e.api.count("/machines/host-abc"); n != 1 {
		t.Fatalf("%d reports", n)
	}
	ctx, cancel = context.WithCancel(context.Background())
	e.clk.end, e.clk.stop = cancel, len(e.clk.durations())+1
	e.r.Run(ctx)
	if n := e.api.count("/machines/host-abc"); n != 2 {
		t.Fatalf("%d reports after a restart with nothing changed", n)
	}
}

func TestAStartThatCouldntReachTheApiKeepsTryingUntilItDoes(t *testing.T) {
	e := newEnv(t)
	logs(t)
	e.store.SetReported("dev-1", e.addrs, mustFingerprint(t, e.store), e.clk.Clock().Now())
	e.api.put = stubReply{503, `down`}
	ctx := context.Background()
	e.r.atStart = true
	e.r.Step(ctx)
	e.r.Step(ctx)
	e.api.put = stubReply{200, `{}`}
	e.r.Step(ctx)
	e.r.Step(ctx)
	if n := e.api.count("/machines/host-abc"); n != 3 {
		t.Fatalf("%d PUTs, want 2 failures and 1 success", n)
	}
}

func mustFingerprint(t *testing.T, s *Store) string {
	t.Helper()
	_, fp, err := s.Identity()
	if err != nil {
		t.Fatal(err)
	}
	return fp
}

func TestAReportLearnsTheAccountFromTheAccessTokensSub(t *testing.T) {
	e := newEnv(t)
	sg := cloudtest.NewSigner(t)
	e.api.token = stubReply{200, `{"access_token":"` + sg.Access("user-7", "dev-1", "desktop", "api", 15*time.Minute) + `","expires_in":900}`}
	if err := e.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if row, _ := e.store.Get(); row.UserID != "user-7" {
		t.Fatalf("user_id %q", row.UserID)
	}
}

func TestAReportTheApiRefusesStillLearnsTheAccount(t *testing.T) {
	e := newEnv(t)
	sg := cloudtest.NewSigner(t)
	e.api.token = stubReply{200, `{"access_token":"` + sg.Access("user-7", "dev-1", "desktop", "api", 15*time.Minute) + `","expires_in":900}`}
	e.api.put = stubReply{403, `{"error":"bound_to_another_device"}`}
	e.r.Step(context.Background())
	if row, _ := e.store.Get(); row.UserID != "user-7" {
		t.Fatalf("user_id %q", row.UserID)
	}
}

func TestATokenThatIsNotAJWTLeavesTheAccountUnknown(t *testing.T) {
	e := newEnv(t)
	e.r.Step(context.Background())
	if row, _ := e.store.Get(); row.UserID != "" {
		t.Fatalf("user_id %q from an opaque token", row.UserID)
	}
}

func TestAReportTellsTheListenerOnlyWhenTheAccountChanges(t *testing.T) {
	e := newEnv(t)
	sg := cloudtest.NewSigner(t)
	var changes int
	e.r.OnAccount = func() { changes++ }
	report := func(user string) {
		e.api.token = stubReply{200, `{"access_token":"` + sg.Access(user, "dev-1", "desktop", "api", 15*time.Minute) + `","expires_in":900}`}
		e.clk.advance(7 * time.Hour)
		if err := e.r.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	report("user-7")
	report("user-7")
	if changes != 1 {
		t.Fatalf("%d changes after the first account, twice", changes)
	}
	report("user-8")
	if changes != 2 {
		t.Fatalf("%d changes after another account", changes)
	}
}

func TestAWakeDuringStartupIsNotLost(t *testing.T) {
	for range 50 {
		r := &Reporter{Store: newStore(t), Clock: Clock{After: func(time.Duration) <-chan time.Time { return nil }}}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { r.Run(ctx); close(done) }()
		r.Wake()
		cancel()
		<-done
	}
}
