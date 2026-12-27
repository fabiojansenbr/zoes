package hosts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"pocketd/internal/proto"
)

// linkedTo is a Manager with one online host, "devbox", whose pocketd is at socket.
func linkedTo(t *testing.T, socket string) *Manager {
	t.Helper()
	// t.TempDir is past a unix socket path's limit on macOS.
	home, err := os.MkdirTemp(socketBase(), "hm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	db := newDB(t)
	if err := Save(db, nil, []Host{{ID: "devbox", Name: "devbox", Target: alias("devbox")}}); err != nil {
		t.Fatal(err)
	}
	m, err := Open(db, Paths{Home: home}, os.Environ, "1.0.0", "Mac")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, "hosts"), 0o700)
	if err := os.Symlink(socket, m.paths.Socket("devbox")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("making a symlink needs a privilege here: %v", err)
		}
		t.Fatal(err)
	}
	m.Mirror, m.ctx = &stored{sessions: map[string]proto.AgentSummary{}, fed: make(chan string, 8)}, t.Context()
	m.mu.Lock()
	m.links["devbox"] = Link{State: StateOnline}
	m.follow("devbox", m.links["devbox"])
	m.mu.Unlock()
	return m
}

func TestAMachineSaysWhoItIsWhetherAPhoneReachesItAndItsProjects(t *testing.T) {
	socket := fakePocketdSaying(t, map[string]any{"hostId": "h1", "host": map[string]any{"tailnet": true}}, func(read func() map[string]any, send func(any)) {
		if m := read(); m["type"] == "project.list" {
			send(proto.ProjectList{Type: "project.list", ID: m["id"].(string), Projects: make([]proto.Project, 3)})
		}
	})
	m := linkedTo(t, socket)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if got, want := m.Machine(ctx, m.List()[0]), (proto.Machine{ID: machineID("devbox"), Name: "devbox", HostID: "h1", Online: true, Tailnet: true, Projects: 3}); got != want {
		t.Fatalf("got %+v", got)
	}
	down := m.List()[0]
	down.Link = Link{State: StateAsleep}
	if got, want := m.Machine(ctx, down), (proto.Machine{ID: machineID("devbox"), Name: "devbox"}); got != want {
		t.Fatalf("asleep: %+v", got)
	}
}

func TestAHostsPairingCodeOrItsRefusalComesBack(t *testing.T) {
	refuse := false
	socket := fakePocketd(t, func(read func() map[string]any, send func(any)) {
		for m := read(); m != nil; m = read() {
			if m["type"] != "pair.begin" {
				continue
			}
			if refuse {
				send(proto.NewErrorCode(m["id"].(string), proto.CodeTailnetOff, "Tailscale isn't running."))
				continue
			}
			refuse = true
			send(proto.NewPairOffer(m["id"].(string), "anywhere://pair?c=x", "x", 1))
		}
	})
	m := linkedTo(t, socket)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if offer, err := m.PairOffer(ctx, machineID("devbox")); err != nil || offer.URL != "anywhere://pair?c=x" || offer.Code != "x" {
		t.Fatalf("%+v %v", offer, err)
	}
	_, err := m.PairOffer(ctx, machineID("devbox"))
	if e, ok := errors.AsType[*proto.Error](err); !ok || e.Code != proto.CodeTailnetOff {
		t.Fatalf("refusal: %v", err)
	}
	if _, err := m.PairOffer(ctx, "gone"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown host: %v", err)
	}
}
