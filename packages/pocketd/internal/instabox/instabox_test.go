package instabox_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"pocketd/internal/instabox"
	"pocketd/internal/instabox/instaboxtest"
)

func fake(t *testing.T) (*instaboxtest.Server, *instabox.Client) {
	t.Helper()
	srv := instaboxtest.New("ibk_k")
	t.Cleanup(srv.Close)
	return srv, instabox.New(srv.URL, "ibk_k")
}

func TestAskingForTheSameSandboxTwiceMakesOne(t *testing.T) {
	srv, c := fake(t)
	first, err := c.Create(context.Background(), "start-1", "fix-login", instabox.Spec{Size: instabox.Size{VCPUs: 2, MemMiB: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.Create(context.Background(), "start-1", "fix-login", instabox.Spec{Size: instabox.Size{VCPUs: 2, MemMiB: 4096}})
	if err != nil || again != first || srv.Count() != 1 {
		t.Fatalf("again = %q, %v; first = %q; sandboxes = %d", again, err, first, srv.Count())
	}
	if sb, _ := srv.Get(first); sb.VCPUs != 2 || sb.MemMiB != 4096 {
		t.Fatalf("size = %+v", sb)
	}
}

func TestTheAccountListsItsSizesWithoutGPUsAndSaysWhetherItIsFree(t *testing.T) {
	srv, c := fake(t)
	a, err := c.Account(context.Background())
	if err != nil || a.Name != "zoes-tester" || a.Free || len(a.Sizes) != 3 || a.Sizes[0] != (instabox.Size{VCPUs: 4, MemMiB: 8192}) {
		t.Fatalf("paid = %+v, %v", a, err)
	}
	srv.Tier = "free"
	if a, err = c.Account(context.Background()); err != nil || !a.Free || len(a.Sizes) != 1 {
		t.Fatalf("free = %+v, %v", a, err)
	}
}

func TestAFullPlanSaysSoInsteadOfACode(t *testing.T) {
	srv, c := fake(t)
	srv.Tier = "free"
	if _, err := c.Create(context.Background(), "a", "a", instabox.Spec{}); err != nil {
		t.Fatal(err)
	}
	_, err := c.Create(context.Background(), "b", "b", instabox.Spec{})
	if err == nil || !strings.Contains(err.Error(), "no room for another sandbox") {
		t.Fatalf("err = %v", err)
	}
}

func TestARunningSandboxIsStartingUntilItTakesConnections(t *testing.T) {
	var sb instabox.Sandbox
	sb.Raw = "running"
	if sb.State() != instabox.Starting {
		t.Fatalf("not ready = %s", sb.State())
	}
	sb.Runtime.Ready = true
	if sb.State() != instabox.Running {
		t.Fatalf("ready = %s", sb.State())
	}
	for raw, want := range map[string]instabox.State{"suspending": instabox.Paused, "stopped": instabox.Paused, "deleted": instabox.Gone, "error": instabox.Failed, "resuming": instabox.Starting} {
		sb.Raw = raw
		if sb.State() != want {
			t.Errorf("%s = %s, want %s", raw, sb.State(), want)
		}
	}
}

func TestDeletingASandboxAlreadyGoneIsDone(t *testing.T) {
	_, c := fake(t)
	if err := c.Delete(context.Background(), "m_missing"); err != nil {
		t.Fatal(err)
	}
}

func TestAnAnswerEchoingTheKeyNeverReachesTheError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"code":"bad key ` + r.Header.Get("X-API-Key") + `","message":"ibk_secret"}}`))
	}))
	defer srv.Close()
	_, err := instabox.New(srv.URL, "ibk_secret").Get(context.Background(), "m_1")
	if err == nil || strings.Contains(err.Error(), "ibk_") {
		t.Fatalf("err = %v", err)
	}
}

func TestTheKeyIsNeverSentToWhereARedirectPoints(t *testing.T) {
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer srv.Close()
	if _, err := instabox.New(srv.URL, "ibk_secret").Get(context.Background(), "m_1"); err == nil || asked {
		t.Fatalf("err = %v, asked = %v", err, asked)
	}
}

func TestASizeCostsItsRates(t *testing.T) {
	if got := (instabox.Size{VCPUs: 4, MemMiB: 8192}).Hourly(); got < 0.0339 || got > 0.0341 {
		t.Fatalf("hourly = %v", got)
	}
}

func TestEachKindOfMachineIsAskedForAsInstaboxWantsIt(t *testing.T) {
	srv, c := fake(t)
	for name, c := range map[string]struct {
		spec          instabox.Spec
		template, gpu string
		size          instabox.Size
	}{
		"plain":      {instabox.Spec{Size: instabox.Size{VCPUs: 8, MemMiB: 16384}}, "", "", instabox.Size{VCPUs: 8, MemMiB: 16384}},
		"two GPUs":   {instabox.Spec{Kind: instabox.Kind{GPU: "l4", Count: 2}}, "", "l4:2", instabox.Size{VCPUs: 22, MemMiB: 73728}},
		"a Mac":      {instabox.Spec{Kind: instabox.Kind{OS: instabox.MacOS}, Wait: true}, "macos", "", instabox.Size{VCPUs: 12, MemMiB: 24576}},
		"on Windows": {instabox.Spec{Kind: instabox.Kind{OS: instabox.Windows}, Size: instabox.Size{VCPUs: 8, MemMiB: 16384}}, "windows", "", instabox.Size{VCPUs: 8, MemMiB: 16384}},
	} {
		id, err := instabox.New(srv.URL, "ibk_k").Create(context.Background(), name, "zoes-1", c.spec)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, _ := srv.Get(id); got.Template != c.template || got.GPU != c.gpu || (instabox.Size{VCPUs: got.VCPUs, MemMiB: got.MemMiB}) != c.size {
			t.Errorf("%s: %+v", name, got)
		}
	}
	srv.Busy(true)
	l4 := instabox.Spec{Kind: instabox.Kind{GPU: "l4", Count: 1}}
	if _, err := c.Create(context.Background(), "busy", "zoes-2", l4); !instabox.NoCapacity(err) || !instabox.NoneMade(err) {
		t.Fatalf("none free: %v", err)
	}
	l4.Wait = true
	id, err := c.Create(context.Background(), "wait", "zoes-2", l4)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Get(context.Background(), id); got.State() != instabox.Queued || got.Queue.Position != 2 {
		t.Fatalf("in line: %+v", got)
	}
}

func TestOffersAreTheKindsACreateGetsWithTheirWholePrice(t *testing.T) {
	_, c := fake(t)
	all, err := c.Offers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range all {
		got = append(got, fmt.Sprintf("%s%s %d/%d %v $%.3f %dh", o.OS, o.GPU, o.VCPUs, o.MemMiB/1024, o.Counts, o.Hourly, o.Hours))
	}
	want := []string{"l4 11/36 [1 2] $0.765 0h", "pro6000 28/144 [1] $3.126 0h", "rtx4090 12/24 [1] $0.692 0h", "macos 12/24 [] $0.500 24h",
		"windows 4/8 [] $0.194 0h", "windows 8/16 [] $0.388 0h", "windows 16/32 [] $0.776 0h"}
	if !slices.Equal(got, want) {
		t.Fatalf("offers = %q", got)
	}
}
