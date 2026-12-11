package boat_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketd/internal/boat"
	"pocketd/internal/boat/boattest"
)

func client(t *testing.T) (*boat.Client, *boattest.Server) {
	t.Helper()
	srv := boattest.New("boat_good")
	t.Cleanup(srv.Close)
	return boat.New(srv.URL+"/api/v1", boat.Static("boat_good")), srv
}

func TestASandboxGoesFromCreatedToStoppedToRunningToGone(t *testing.T) {
	c, srv := client(t)
	ctx := context.Background()
	sb, err := c.Create(ctx, "cloud-1", "")
	if err != nil || sb.State() != boat.Running || sb.Name != "cloud-1" {
		t.Fatalf("create = %+v, %v", sb, err)
	}
	if got, _ := srv.Get(sb.ID); got.Labels[boat.Label] != "1" {
		t.Fatalf("labels = %v", got.Labels)
	}
	if err := c.Stop(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Get(ctx, sb.ID); got.State() != boat.Stopped {
		t.Fatalf("after stop: %q", got.Raw)
	}
	if err := c.Resume(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Get(ctx, sb.ID); got.State() != boat.Running {
		t.Fatalf("after resume: %q", got.Raw)
	}
	if err := c.Delete(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, sb.ID); err != nil {
		t.Fatalf("deleting a deleted sandbox: %v", err)
	}
}

func TestATrialAccountGetsASandboxThatStopsWithinTwoHours(t *testing.T) {
	c, srv := client(t)
	srv.Trial = true
	sb, err := c.Create(context.Background(), "a", "")
	if err != nil || sb.ID == "" {
		t.Fatalf("create = %+v, %v", sb, err)
	}
	if len(srv.TTLs) != 1 || srv.TTLs[0] != float64(boat.TrialTTL) {
		t.Fatalf("ttls = %v", srv.TTLs)
	}
}

func TestAStoppedSandboxRefusesAKeyAsNotReady(t *testing.T) {
	c, srv := client(t)
	ctx := context.Background()
	sb, _ := c.Create(ctx, "a", "")
	srv.SetState(sb.ID, "archived")
	_, err := c.Authorize(ctx, sb.ID, []byte("ssh-ed25519 AAAA me\n"))
	if !boat.NotReady(err) {
		t.Fatalf("err = %v, want not ready", err)
	}
	srv.SetState(sb.ID, "ready")
	a, err := c.Authorize(ctx, sb.ID, []byte("ssh-ed25519 AAAA me\n"))
	if err != nil || a.User != "user" || !strings.HasSuffix(a.HostKey, sb.ID) {
		t.Fatalf("access = %+v, %v", a, err)
	}
	if got, _ := srv.Get(sb.ID); got.Keys[0] != "ssh-ed25519 AAAA me" {
		t.Fatalf("keys = %q", got.Keys)
	}
}

func TestAWrongKeyIsUnauthorized(t *testing.T) {
	_, srv := client(t)
	_, err := boat.New(srv.URL+"/api/v1", boat.Static("boat_bad")).Account(context.Background())
	if !boat.Unauthorized(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestTheAccountReadsThePlanAndWallet(t *testing.T) {
	c, _ := client(t)
	a, err := c.Account(context.Background())
	if err != nil || a.Plan != "plan_20" || a.Wallet.Balance != 14.8 {
		t.Fatalf("account = %+v, %v", a, err)
	}
}

func TestAnErrorKeepsTheCodeButNeverTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`{"code":"Bearer boat_secret leaked","message":"boat_secret"}`))
	}))
	defer srv.Close()
	_, err := boat.New(srv.URL, boat.Static("boat_secret")).Get(context.Background(), "bx_1")
	var e *boat.Error
	if !errors.As(err, &e) || e.Code != "" || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestAccessPrefersTheEndpointAndRefusesABadOne(t *testing.T) {
	for _, tc := range []struct {
		a       boat.Access
		host    string
		port    int
		wantErr bool
	}{
		{boat.Access{IP: "2a01::5"}, "2a01::5", 22, false},
		{boat.Access{IP: "1.2.3.4", Endpoint: "relay.boat.dev:40022"}, "relay.boat.dev", 40022, false},
		{boat.Access{Endpoint: "[2a01::5]:2222"}, "2a01::5", 2222, false},
		{boat.Access{Endpoint: "relay.boat.dev:0"}, "", 0, true},
		{boat.Access{Endpoint: "nope"}, "", 0, true},
		{boat.Access{}, "", 0, true},
	} {
		h, p, err := tc.a.Address()
		if (err != nil) != tc.wantErr || h != tc.host || p != tc.port {
			t.Errorf("%+v → %q %d %v", tc.a, h, p, err)
		}
	}
}

func TestStatesFoldIntoWhatZoesActsOn(t *testing.T) {
	for raw, want := range map[string]boat.State{
		"init": boat.Starting, "provisioning": boat.Starting, "cloning": boat.Starting,
		"ready": boat.Running, "idle": boat.Running, "running": boat.Running,
		"archiving": boat.Stopped, "archived": boat.Stopped, "error": boat.Failed, "cancelled": boat.Failed,
	} {
		if got := (boat.Sandbox{Raw: raw}).State(); got != want {
			t.Errorf("%s → %s, want %s", raw, got, want)
		}
	}
}
