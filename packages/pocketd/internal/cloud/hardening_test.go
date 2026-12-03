package cloud

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestA401WithoutTheApisErrorBodyBacksOffAndKeepsTheToken(t *testing.T) {
	for name, reply := range map[string]stubReply{
		"captive portal": {401, `<html><body>Sign in to the Wi-Fi</body></html>`},
		"empty":          {401, ``},
		"other json":     {401, `{"message":"nope"}`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			buf := logs(t)
			e.api.token = reply
			if err := e.r.Step(context.Background()); err == nil {
				t.Fatal("no error to back off on")
			}
			if row, _ := e.store.Get(); !row.SignedIn() {
				t.Fatal("the token was cleared")
			}
			if strings.Contains(buf.String(), "signed out") {
				t.Fatalf("log %q", buf)
			}
		})
	}
}

func TestBothOfTheApisSignedOutCodesClearTheToken(t *testing.T) {
	for _, code := range []string{"invalid_grant", "invalid_token"} {
		e := newEnv(t)
		logs(t)
		e.api.token = stubReply{401, `{"error":"` + code + `"}`}
		if err := e.r.Step(context.Background()); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if row, _ := e.store.Get(); row.SignedIn() {
			t.Fatalf("%s: token kept", code)
		}
	}
}

func TestAHugeIntervalOrExpiryIsClampedToSixtySecondsAndAnHour(t *testing.T) {
	api := newStub(t)
	api.code = &stubReply{200, `{"device_code":"dc","user_code":"WDJ-MJH","verification_uri":"` + api.URL + `/device","interval":9223372036854775807,"expires_in":9223372036854775807}`}
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, _, clk := newService(t, api)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Ctx, clk.end, clk.stop = ctx, cancel, 500
	s.Clock = clk.Clock()
	start := clk.now
	p, err := s.Login(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if limit := start.Add(time.Hour).UnixMilli(); p.ExpiresAt > limit {
		t.Fatalf("expires at %d, past an hour from now (%d)", p.ExpiresAt, limit)
	}
	waitStatus(t, s, func(st Status) bool { return st.Pending == nil })
	waits := clk.durations()
	for _, d := range waits {
		if d < time.Second || d > time.Minute {
			t.Fatalf("polled after %v", d)
		}
	}
	if len(waits) >= 500 || len(waits) < 50 {
		t.Fatalf("%d polls before the code expired", len(waits))
	}
}

func TestAZeroOrNegativeIntervalPollsEverySecondAndExpiryNeverUnderASecond(t *testing.T) {
	api := newStub(t)
	api.code = &stubReply{200, `{"device_code":"dc","user_code":"WDJ-MJH","verification_uri":"` + api.URL + `/device","interval":-5,"expires_in":0}`}
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, _, clk := newService(t, api)
	s.Clock = clk.Clock()
	start := clk.now
	p, err := s.Login(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, s, func(st Status) bool { return st.Pending == nil })
	if p.ExpiresAt <= start.UnixMilli() {
		t.Fatalf("expires at %d", p.ExpiresAt)
	}
	for _, d := range clk.durations() {
		if d != time.Second {
			t.Fatalf("polled after %v", d)
		}
	}
}

func TestALoginWhoseLinksOrCodeTheApiGotWrongFailsWithoutPrintingThem(t *testing.T) {
	good := func(api *stubAPI, uri, complete, user string) *stubReply {
		extra := ""
		if complete != "" {
			extra = `"verification_uri_complete":"` + complete + `",`
		}
		return &stubReply{200, `{"device_code":"dc","user_code":"` + user + `","verification_uri":"` + uri + `",` + extra + `"interval":5,"expires_in":600}`}
	}
	for name, mk := range map[string]func(*stubAPI) *stubReply{
		"another host": func(a *stubAPI) *stubReply { return good(a, "https://evil.example/device", "", "WDJ-MJH") },
		"another host, complete": func(a *stubAPI) *stubReply {
			return good(a, a.URL+"/device", "https://evil.example/device?code=WDJ-MJH", "WDJ-MJH")
		},
		"another scheme": func(a *stubAPI) *stubReply {
			return good(a, "https://"+a.Listener.Addr().String()+"/device", "", "WDJ-MJH")
		},
		"no host": func(a *stubAPI) *stubReply { return good(a, "/device", "", "WDJ-MJH") },
		"credentials in the link": func(a *stubAPI) *stubReply {
			return good(a, "http://evil@"+a.Listener.Addr().String()+"/device", "", "WDJ-MJH")
		},
		"a lowercase code":        func(a *stubAPI) *stubReply { return good(a, a.URL+"/device", "", "wdj-mjh") },
		"a code with no dash":     func(a *stubAPI) *stubReply { return good(a, a.URL+"/device", "", "WDJMJH") },
		"a code with an escape":   func(a *stubAPI) *stubReply { return good(a, a.URL+"/device", "", `WDJ-MJ\u001b[`) },
		"a code that is too long": func(a *stubAPI) *stubReply { return good(a, a.URL+"/device", "", "WDJ-MJHX") },
		"an 8-letter code":        func(a *stubAPI) *stubReply { return good(a, a.URL+"/device", "", "ABCD-EFGH") },
	} {
		t.Run(name, func(t *testing.T) {
			api := newStub(t)
			api.code = mk(api)
			s, _, _ := newService(t, api)
			_, err := s.Login(context.Background(), "", false)
			if err == nil || strings.Contains(err.Error(), "evil") || strings.Contains(err.Error(), "\\u001b") {
				t.Fatalf("err %v", err)
			}
			if st, _ := s.Status(); st.Pending != nil {
				t.Fatalf("pending %+v", st.Pending)
			}
			if api.count("/device/token") != 0 {
				t.Fatal("polled a code it refused")
			}
		})
	}
}

func TestALoginKeepsTheLinksOnTheApisHost(t *testing.T) {
	api := newStub(t)
	api.complete = "/device?code=WDJ-MJH"
	s, _, _ := newService(t, api)
	p, err := s.Login(context.Background(), "", false)
	if err != nil || p.VerificationURIComplete == "" {
		t.Fatalf("%+v, %v", p, err)
	}
}

func TestValidBaseTakesHTTPSOrLoopbackHTTPAndNothingElse(t *testing.T) {
	for base, ok := range map[string]bool{
		"https://api.zoes.app":           true,
		"https://api.zoes.app/":          true,
		"https://api.zoes.app:8443":      true,
		"http://127.0.0.1:8787":          true,
		"http://localhost:8787":          true,
		"http://[::1]:8787":              true,
		"http://api.zoes.app":            false,
		"http://10.0.0.5":                false,
		"https://user:pass@api.zoes.app": false,
		"https://user@api.zoes.app":      false,
		"https://api.zoes.app?x=1":       false,
		"https://api.zoes.app#frag":      false,
		"https://api.zoes.app?":          false,
		"ftp://api.zoes.app":             false,
		"api.zoes.app":                   false,
		"":                               false,
		"https://":                       false,
		"http://127.0.0.1.evil.example":  false,
	} {
		if err := ValidBase(base); (err == nil) != ok {
			t.Errorf("%q: err %v, want ok=%v", base, err, ok)
		}
	}
}

func TestLogoutEndsALoginStillWaitingForItsCodeSoItCantUndoTheLogout(t *testing.T) {
	api := newStub(t)
	api.gate = make(chan struct{})
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	done := make(chan error, 1)
	go func() { _, err := s.Login(context.Background(), "", true); done <- err }()
	for range 200 {
		if api.count("/device/code") > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(api.gate)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the login went on after the logout")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the login never ended")
	}
	time.Sleep(50 * time.Millisecond)
	if st, _ := s.Status(); st.Pending != nil || st.SignedIn {
		t.Fatalf("status %+v", st)
	}
	if api.count("/device/token") != 0 {
		t.Fatal("polled for a login that was ended")
	}
}

func TestCancelEndsALoginStillWaitingForItsCode(t *testing.T) {
	api := newStub(t)
	api.gate = make(chan struct{})
	s, _, _ := newService(t, api)
	done := make(chan error, 1)
	go func() { _, err := s.Login(context.Background(), "", false); done <- err }()
	for range 200 {
		if api.count("/device/code") > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.Cancel()
	close(api.gate)
	if err := <-done; err == nil {
		t.Fatal("the login went on after the cancel")
	}
	if st, _ := s.Status(); st.Pending != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestTheDeviceAndMachineNamesLoseControlAndBidiCharactersAreTrimmedAndCapped(t *testing.T) {
	dirty := "  Min\u202ego's\u200f Mac\u061c\u2028\u2029\u202a\u202b\u202c\u202d\u2066\u2067\u2068\u2069\x1b[31m\n\x00" + strings.Repeat("é", 300) + "  "
	clean := func(raw string) {
		t.Helper()
		if strings.TrimSpace(raw) != raw || utf8.RuneCountInString(raw) == 0 || utf8.RuneCountInString(raw) > 100 || !strings.HasPrefix(raw, "Mingo's Mac[31m") {
			t.Fatalf("name %q", raw)
		}
		for _, r := range raw {
			if r < 0x20 || r == 0x7f || r == 0x061c || r == 0x200e || r == 0x200f || r >= 0x2028 && r <= 0x2029 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
				t.Fatalf("name %q still has %U", raw, r)
			}
		}
	}
	api := newStub(t)
	s, _, _ := newService(t, api)
	s.Name = func() string { return dirty }
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	clean(jsonBody(t, api.last("/device/code").Body)["name"].(string))
	e := newEnv(t)
	e.r.Name = func() string { return dirty }
	if err := e.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	clean(jsonBody(t, e.api.last("/machines/host-abc").Body)["name"].(string))
}

func TestAnEmptyNameFallsBackToTheHostname(t *testing.T) {
	host, _ := os.Hostname()
	if host == "" {
		t.Skip("no hostname")
	}
	e := newEnv(t)
	e.r.Name = func() string { return " \u202e\n " }
	if err := e.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := jsonBody(t, e.api.last("/machines/host-abc").Body)["name"]; got == "" || !strings.Contains(host, got.(string)) && got != host {
		t.Fatalf("name %q, hostname %q", got, host)
	}
}

func TestA403SaysWhyAccordingToTheApisCode(t *testing.T) {
	for code, want := range map[string]string{
		"bound_to_another_device": "another device owns it",
		"desktop_only":            "only a desktop device may report",
		"something_else":          "refused this machine",
	} {
		e := newEnv(t)
		buf := logs(t)
		e.api.put = stubReply{403, `{"error":"` + code + `"}`}
		if err := e.r.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), want) {
			t.Errorf("%s: log %q lacks %q", code, buf, want)
		}
		e.r.Step(context.Background())
		if n := e.api.count("/machines/host-abc"); n != 1 {
			t.Errorf("%s: %d PUTs", code, n)
		}
	}
}

func TestALoginThatLandsWhileLogoutWaitsOnTheApiIsNotErasedByIt(t *testing.T) {
	api := newStub(t)
	gate := make(chan struct{})
	api.signOut = gate
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	s, store, _ := newService(t, api)
	if err := store.SaveLogin(api.URL, "dev-old", secret); err != nil {
		t.Fatal(err)
	}
	loggedOut := make(chan error, 1)
	go func() { loggedOut <- s.Logout(context.Background()) }()
	for range 200 {
		if api.count("/devices/dev-old") > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := s.Login(context.Background(), "", true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if st, _ := s.Status(); st.SignedIn {
		t.Fatalf("status %+v: the login was stored while the api still bound the machine to the old device", st)
	}
	release.Do(func() { close(gate) })
	waitStatus(t, s, func(st Status) bool { return st.SignedIn && st.DeviceID == "dev-1" })
	if err := <-loggedOut; err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Status(); !st.SignedIn || st.DeviceID != "dev-1" {
		t.Fatalf("status %+v: the logout erased the newer login", st)
	}
}

func TestALoginQueuedBehindOneWaitingForItsCodeIsCancelledWithIt(t *testing.T) {
	api := newStub(t)
	gate := make(chan struct{})
	api.gate = gate
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate) }) })
	s, _, _ := newService(t, api)
	errs := make(chan error, 2)
	login := func() { _, err := s.Login(context.Background(), "", false); errs <- err }
	go login()
	for range 200 {
		if api.count("/device/code") > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	go login()
	time.Sleep(100 * time.Millisecond)
	s.Cancel()
	release.Do(func() { close(gate) })
	for range 2 {
		select {
		case err := <-errs:
			if err == nil {
				t.Fatal("a login went on after the cancel")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a login never ended")
		}
	}
	if st, _ := s.Status(); st.Pending != nil {
		t.Fatalf("status %+v", st)
	}
	if n := api.count("/device/code"); n != 1 {
		t.Fatalf("%d code requests", n)
	}
}

func TestACancelWhileTheLoginReadsTheDatabaseEndsIt(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	held, err := store.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 1)
	go func() { _, err := s.Login(context.Background(), "", false); errs <- err }()
	time.Sleep(100 * time.Millisecond)
	s.Cancel()
	held.Close()
	select {
	case err := <-errs:
		if err == nil {
			t.Fatal("the login went on after the cancel")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the login never ended")
	}
	if st, _ := s.Status(); st.Pending != nil {
		t.Fatalf("status %+v", st)
	}
	if n := api.count("/device/code"); n != 0 {
		t.Fatalf("%d code requests after the cancel", n)
	}
}
