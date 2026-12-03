package cloud

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSigningInReadsTheAccountAndKeepsIt(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	st := waitStatus(t, s, func(st Status) bool { return st.SignedIn })
	want := Account{Login: "mingo023", Provider: "github", Since: 1796119200000}
	if st.Account == nil || *st.Account != want || st.DeviceName != "Mingo's Mac" {
		t.Fatalf("status %+v", st)
	}
	if got := api.last("/account").Auth; got != "Bearer access-1" {
		t.Fatalf("auth %q", got)
	}
	if row, _ := store.Get(); row.Account != want {
		t.Fatalf("row %+v", row)
	}
}

func TestALoginStillSucceedsWhenTheAccountCantBeRead(t *testing.T) {
	api := newStub(t)
	api.account = stubReply{500, `{}`}
	s, _, _ := newService(t, api)
	s.Login(context.Background(), "", false)
	st := waitStatus(t, s, func(st Status) bool { return st.SignedIn })
	if st.Account != nil || st.Error != "" {
		t.Fatalf("status %+v", st)
	}
}

func TestTheStatusNamesTheDeviceBeforeAnyLogin(t *testing.T) {
	s, _, _ := newService(t, newStub(t))
	if st, _ := s.Status(); st.DeviceName != "Mingo's Mac" || st.Account != nil || st.SignedOut != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestALogoutForgetsTheAccount(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	store.SetAccount("dev-1", Account{Login: "mingo023", Provider: "github", Since: 1})
	if err := s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Status(); st.Account != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestADeviceAnotherDeviceSignedOutSaysWhoAndWhen(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{401, `{"error":"signed_out","by":"Work Laptop","at":"2026-12-03T09:00:00.000Z"}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	store.SetAccount("dev-1", Account{Login: "mingo023", Provider: "github", Since: 1})
	if _, err := s.Machines(context.Background()); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("err %v", err)
	}
	st, _ := s.Status()
	if st.SignedIn || st.Account != nil || st.SignedOut == nil || *st.SignedOut != (SignedOut{By: "Work Laptop", At: 1796288400000}) {
		t.Fatalf("status %+v", st)
	}
}

func TestASignedOutNoticeWithoutANameHasNoBy(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{401, `{"error":"signed_out","by":null,"at":"2026-12-03T09:00:00.000Z"}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	s.Machines(context.Background())
	if st, _ := s.Status(); st.SignedOut == nil || st.SignedOut.By != "" || st.SignedOut.At != 1796288400000 {
		t.Fatalf("status %+v", st)
	}
}

func TestAnUnknownTokenIsSignedOutWithNoNotice(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{401, `{"error":"invalid_grant"}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	s.Machines(context.Background())
	if st, _ := s.Status(); st.SignedIn || st.SignedOut != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestANoticeNeverCarriesControlCharactersFromTheApi(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{401, `{"error":"signed_out","by":"Lap\u001b[2Jtop","at":"2026-12-03T09:00:00Z"}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	s.Machines(context.Background())
	if st, _ := s.Status(); st.SignedOut == nil || strings.ContainsRune(st.SignedOut.By, 0x1b) {
		t.Fatalf("status %+v", st)
	}
}

func TestTheReporterRecordsWhoSignedItOut(t *testing.T) {
	e := newEnv(t)
	e.api.token = stubReply{401, `{"error":"signed_out","by":"Work Laptop","at":"2026-12-03T09:00:00.000Z"}`}
	if err := e.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, _ := e.store.Get()
	if row.SignedIn() || row.SignedOut != (SignedOut{By: "Work Laptop", At: 1796288400000}) {
		t.Fatalf("row %+v", row)
	}
}

func TestTheNextLoginClearsTheNotice(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	store.DropSignedOut("dev-1", &SignedOutError{By: "Work Laptop", At: 5}, time.Unix(1_800_000_000, 0))
	if st, _ := s.Status(); st.SignedOut == nil {
		t.Fatalf("status %+v", st)
	}
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	st := waitStatus(t, s, func(st Status) bool { return st.SignedIn })
	if st.SignedOut != nil {
		t.Fatalf("status %+v", st)
	}
}

const machinesBody = `{"machines":[
{"host_id":"h1","device_id":"d1","name":"A","public_key":"k1","addresses":["100.1.1.1"],"updated_at":"2026-12-02T10:00:00.000Z","os":"macOS 15.1","last_seen_at":"2026-12-03T09:00:00.000Z","route":"relay"},
{"host_id":"h2","device_id":"d1","name":"B","public_key":"k2","addresses":[],"updated_at":"2026-12-02T10:00:01.500Z","os":null,"last_seen_at":"2026-12-03T09:00:01.500Z","route":null}],
"relay":{"used":1,"limit":2}}`

func signedInService(t *testing.T, api *stubAPI) *Service {
	t.Helper()
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	return s
}

func TestMachinesCarryOSLastSeenRouteAndRelayUse(t *testing.T) {
	api := newStub(t)
	api.list = stubReply{200, machinesBody}
	list, err := signedInService(t, api).Machines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a, b := list.Machines[0], list.Machines[1]
	if a.OS != "macOS 15.1" || a.LastSeenAt != 1796288400000 || a.Route != "relay" || b.OS != "" || b.LastSeenAt != 1796288401500 || b.Route != "" {
		t.Fatalf("machines %+v", list.Machines)
	}
	if list.Relay != (Relay{Used: 1, Limit: 2}) {
		t.Fatalf("relay %+v", list.Relay)
	}
}

func TestRoutingAMachineSendsItAndReturnsTheFreshList(t *testing.T) {
	api := newStub(t)
	api.route = stubReply{200, machinesBody}
	list, refused, err := signedInService(t, api).Route(context.Background(), "h1", "relay", "h9")
	if err != nil || refused || len(list.Machines) != 2 {
		t.Fatalf("%+v, %v, %v", list, refused, err)
	}
	c := api.last("/machines/h1/route")
	if c.Method != "PUT" || c.Auth != "Bearer access-1" {
		t.Fatalf("call %+v", c)
	}
	if body := jsonBody(t, c.Body); body["route"] != "relay" || body["from"] != "h9" || len(body) != 2 {
		t.Fatalf("body %v", body)
	}
}

func TestRoutingWithoutAMachineToMoveFromSendsNoFrom(t *testing.T) {
	api := newStub(t)
	api.route = stubReply{200, machinesBody}
	signedInService(t, api).Route(context.Background(), "h1", "network", "")
	if body := jsonBody(t, api.last("/machines/h1/route").Body); body["route"] != "network" || len(body) != 1 {
		t.Fatalf("body %v", body)
	}
}

func TestAFullRelayIsRefusedAndTheListIsFetchedAgain(t *testing.T) {
	api := newStub(t)
	api.route = stubReply{409, `{"error":"relay_full","relay":["h1","h2"]}`}
	api.list = stubReply{200, machinesBody}
	list, refused, err := signedInService(t, api).Route(context.Background(), "h3", "relay", "")
	if err != nil || !refused || len(list.Machines) != 2 || list.Relay.Used != 1 {
		t.Fatalf("%+v, %v, %v", list, refused, err)
	}
	if api.count("/machines") != 1 {
		t.Fatalf("calls %v", api.paths())
	}
}

func TestRoutingAMachineTheAccountLacksIsAnError(t *testing.T) {
	api := newStub(t)
	api.route = stubReply{404, `{"error":"not_found"}`}
	if _, refused, err := signedInService(t, api).Route(context.Background(), "nope", "relay", ""); err == nil || refused {
		t.Fatalf("%v, %v", refused, err)
	}
}

func TestDevicesAreReadWithTheCurrentOneMarked(t *testing.T) {
	api := newStub(t)
	api.devices = stubReply{200, `{"devices":[{"id":"d1","kind":"desktop","name":"Mac","created_at":"2026-12-01T10:00:00.000Z","last_seen_at":"2026-12-03T09:00:00.000Z","current":true},{"id":"d2","kind":"phone","name":"iPhone","created_at":"2026-12-01T10:00:00.000Z","last_seen_at":"2026-12-02T09:00:00.000Z","current":false}]}`}
	got, err := signedInService(t, api).Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Device{{ID: "d1", Kind: "desktop", Name: "Mac", LastSeenAt: 1796288400000, Current: true}, {ID: "d2", Kind: "phone", Name: "iPhone", LastSeenAt: 1796202000000}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("devices %+v", got)
	}
}

func TestRevokingADeviceDeletesIt(t *testing.T) {
	api := newStub(t)
	api.put = stubReply{204, ""}
	if self, err := signedInService(t, api).Revoke(context.Background(), "d2"); err != nil || self {
		t.Fatalf("%v, %v", self, err)
	}
	if c := api.last("/devices/d2"); c.Method != "DELETE" || c.Auth != "Bearer access-1" {
		t.Fatalf("call %+v", c)
	}
}

func TestRevokingThisDeviceSignsOutHereWithoutAskingTheApiAgain(t *testing.T) {
	api := newStub(t)
	api.put = stubReply{204, ""}
	s := signedInService(t, api)
	self, err := s.Revoke(context.Background(), "dev-1")
	if err != nil || !self {
		t.Fatalf("%v, %v", self, err)
	}
	if api.count("/token") != 1 {
		t.Fatalf("calls %v", api.paths())
	}
	if st, _ := s.Status(); st.SignedIn || st.SignedOut != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestARevocationThatLandsAfterANewLoginStartedDoesNotCancelIt(t *testing.T) {
	api := newStub(t)
	api.put = stubReply{204, ""}
	api.device = []stubReply{{400, `{"error":"authorization_pending"}`}}
	s := signedInService(t, api)
	held := make(chan struct{})
	api.set(func() { api.signOut = held })
	done := make(chan error, 1)
	go func() { _, err := s.Revoke(context.Background(), "dev-1"); done <- err }()
	for api.count("/devices/dev-1") == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if err := s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(context.Background(), "", false); err != nil {
		t.Fatal(err)
	}
	close(held)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Status(); st.Pending == nil {
		t.Fatalf("status %+v", st)
	}
}

func TestDeletingTheAccountDeletesItThenSignsOutHere(t *testing.T) {
	api := newStub(t)
	api.put = stubReply{204, ""}
	s := signedInService(t, api)
	if err := s.DeleteAccount(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := api.last("/account"); c.Method != "DELETE" {
		t.Fatalf("call %+v", c)
	}
	if api.count("/devices/dev-1") != 0 {
		t.Fatal("signed the device out of an account that is gone")
	}
	st, _ := s.Status()
	if st.SignedIn || st.SignedOut != nil {
		t.Fatalf("status %+v", st)
	}
}

func TestAFailedAccountDeleteStaysSignedIn(t *testing.T) {
	api := newStub(t)
	api.put = stubReply{500, `{}`}
	s := signedInService(t, api)
	if err := s.DeleteAccount(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if st, _ := s.Status(); !st.SignedIn {
		t.Fatalf("status %+v", st)
	}
}

func TestEveryNewVerbNeedsASignIn(t *testing.T) {
	s, _, _ := newService(t, newStub(t))
	ctx := context.Background()
	_, _, rerr := s.Route(ctx, "h", "relay", "")
	_, derr := s.Devices(ctx)
	_, rvErr := s.Revoke(ctx, "d")
	for name, err := range map[string]error{"route": rerr, "devices": derr, "revoke": rvErr, "delete": s.DeleteAccount(ctx)} {
		if !errors.Is(err, ErrNotSignedIn) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAReportSendsTheOSAndOmitsItWhenUnknown(t *testing.T) {
	e := newEnv(t)
	e.r.OS = func() string { return "macOS 15.1" }
	e.r.Step(context.Background())
	if got := jsonBody(t, e.api.last("/machines/host-abc").Body)["os"]; got != "macOS 15.1" {
		t.Fatalf("os %v", got)
	}
	e = newEnv(t)
	e.r.Step(context.Background())
	if body := jsonBody(t, e.api.last("/machines/host-abc").Body); body["os"] != nil {
		t.Fatalf("body %v", body)
	}
}
