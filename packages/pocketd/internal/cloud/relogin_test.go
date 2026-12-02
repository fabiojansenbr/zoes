package cloud

import (
	"context"
	"strings"
	"testing"
	"time"
)

// reLogin is a service and a reporter on one store against an api that binds each machine to its first device.
type reLogin struct {
	api *stubAPI
	svc *Service
	r   *Reporter
}

func newReLogin(t *testing.T) *reLogin {
	t.Helper()
	api := newStub(t)
	api.enforce = true
	svc, store, clk := newService(t, api)
	return &reLogin{api, svc, &Reporter{Store: store, Clock: clk.Clock(), HostID: "host-abc", Name: func() string { return "Mac" }, Addrs: func() []string { return []string{"100.64.0.5"} }}}
}

func (e *reLogin) login(t *testing.T, force bool, wantDevice string) {
	t.Helper()
	if _, err := e.svc.Login(context.Background(), "", force); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.svc, func(st Status) bool { return st.SignedIn && st.DeviceID == wantDevice })
}

func TestLogoutThenLoginReportsWithoutA403AgainstAnApiThatBindsMachines(t *testing.T) {
	e := newReLogin(t)
	ctx := context.Background()
	e.login(t, false, "dev-1")
	if err := e.r.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	e.login(t, false, "dev-2")
	if err := e.r.Step(ctx); err != nil {
		t.Fatalf("the new device's report: %v", err)
	}
	if e.r.blocked != "" {
		t.Fatal("the reporter stopped on a 403")
	}
	if got := e.api.last("/machines/host-abc").Auth; got != "Bearer access-dev-2" {
		t.Fatalf("auth %q", got)
	}
	del := e.api.last("/devices/dev-1")
	if del.Method != "DELETE" || del.Auth != "Bearer access-dev-1" {
		t.Fatalf("sign-out call %+v", del)
	}
}

func TestAForcedLoginSignsTheOldDeviceOutSoTheNewOneCanReport(t *testing.T) {
	e := newReLogin(t)
	ctx := context.Background()
	e.login(t, false, "dev-1")
	e.r.Step(ctx)
	e.login(t, true, "dev-2")
	if err := e.r.Step(ctx); err != nil || e.r.blocked != "" {
		t.Fatalf("report: %v, blocked %q", err, e.r.blocked)
	}
	if e.api.last("/devices/dev-1").Method != "DELETE" {
		t.Fatal("the old device wasn't signed out")
	}
}

func TestLogoutForgetsTheDeviceEvenWhenTheApiIsUnreachableOrAlreadySignedItOut(t *testing.T) {
	for name, set := range map[string]func(*stubAPI){
		"unreachable": func(a *stubAPI) { a.Close() },
		"401":         func(a *stubAPI) { a.token = stubReply{401, `{"error":"invalid_grant"}`} },
		"5xx":         func(a *stubAPI) { a.token = stubReply{503, secret} },
	} {
		t.Run(name, func(t *testing.T) {
			api := newStub(t)
			s, store, _ := newService(t, api)
			buf := logs(t)
			store.SaveLogin(api.URL, "dev-1", secret)
			set(api)
			start := time.Now()
			if err := s.Logout(context.Background()); err != nil {
				t.Fatal(err)
			}
			if row, _ := store.Get(); row.SignedIn() || row.DeviceID != "" {
				t.Fatalf("row %+v", row)
			}
			if time.Since(start) > 7*time.Second {
				t.Fatal("logout waited on the api")
			}
			if !strings.Contains(buf.String(), "signing this device out") || strings.Contains(buf.String(), secret) {
				t.Fatalf("log %q", buf)
			}
		})
	}
}
