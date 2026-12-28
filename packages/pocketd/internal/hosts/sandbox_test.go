//go:build unix

package hosts

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pocketd/internal/instabox"
	"pocketd/internal/instabox/instaboxtest"
	"pocketd/internal/ops"
)

// sandboxRig is a started Manager on a fake Instabox account, with stand-ins for ssh and ssh-keygen: ssh logs each run,
// answers the probe with no pocketd running, and fails anything else.
type sandboxRig struct {
	m   *Manager
	srv *instaboxtest.Server
	bin string
	// signedOut drops the account while the host supervisors keep reading it.
	signedOut *atomic.Bool
}

func newSandboxRig(t *testing.T) *sandboxRig {
	t.Helper()
	bin := t.TempDir()
	scripts := map[string]string{
		"ssh": `#!/bin/sh
printf '%s\n' "$*" >> '` + bin + `/ssh.log'
case "$*" in
*pocketd.sock*) printf '/home/user\nstopped\n'; exit 0 ;;
esac
exit 1
`,
		"ssh-keygen": `#!/bin/sh
while [ "$1" != "-f" ]; do shift; done
echo PRIVATE > "$2"
echo 'ssh-ed25519 AAAATEST zoes' > "$2.pub"
`,
	}
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m, err := openManager(t, Paths{Home: t.TempDir(), RemoteDir: ".cp"}, func() []string { return []string{"PATH=" + bin + ":/bin:/usr/bin"} }, "1.2.0", "Mac")
	if err != nil {
		t.Fatal(err)
	}
	srv := instaboxtest.New("ibk_k")
	t.Cleanup(srv.Close)
	c := instabox.New(srv.URL, "ibk_k")
	signedOut := new(atomic.Bool)
	m.Instabox = func() *instabox.Client {
		if signedOut.Load() {
			return nil
		}
		return c
	}
	m.sandboxPoll = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		m.settle(t)
	})
	m.Start(ctx)
	return &sandboxRig{m, srv, bin, signedOut}
}

// settle waits for m's supervisors and installs to end after its context did, as their ssh writes in the test's temp
// dirs, which can't be removed meanwhile.
func (m *Manager) settle(t *testing.T) {
	t.Helper()
	m.mu.Lock()
	sups := slices.Collect(maps.Values(m.sups))
	m.mu.Unlock()
	for _, s := range sups {
		<-s.done
	}
	m.mu.Lock()
	// A create still waiting to install gives up once its host is gone.
	m.hosts = nil
	m.notify()
	m.mu.Unlock()
	eventually(t, "installs to end", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.creating) == 0 && len(m.work) == 0
	})
}

func (r *sandboxRig) ssh() []string {
	b, _ := os.ReadFile(filepath.Join(r.bin, "ssh.log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (r *sandboxRig) link(id string) Link {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.m.links[id]
}

var size = instabox.Spec{Size: instabox.Size{VCPUs: 4, MemMiB: 8192}}

func (r *sandboxRig) create(t *testing.T) Host {
	t.Helper()
	id, err := r.m.CreateSandbox(context.Background(), "req-1", "Fix the login", size, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := r.m.host(id)
	return h
}

// installed waits until ssh has reached the sandbox and an install was tried.
func (r *sandboxRig) installed(t *testing.T, id string) {
	t.Helper()
	eventually(t, "the install to end", func() bool {
		r.m.mu.Lock()
		defer r.m.mu.Unlock()
		return !r.m.creating[id] && !r.m.installs[id]
	})
}

func TestANewSandboxIsReachedThroughTheGatewayWithASignedKey(t *testing.T) {
	r := newSandboxRig(t)
	h := r.create(t)
	if h.Sandbox.Provider != ProviderInstabox || h.Sandbox.ID == "" || h.Name != "Fix the login" {
		t.Fatalf("host = %+v", h)
	}
	r.installed(t, h.ID)
	sb, _ := r.srv.Get(h.Sandbox.ID)
	if !slices.Contains(sb.Keys, "ssh-ed25519 AAAATEST zoes") || sb.VCPUs != 4 || sb.MemMiB != 8192 {
		t.Fatalf("sandbox = %+v", sb)
	}
	h, _ = r.m.host(h.ID)
	if (h.Target != Target{Kind: KindAddress, Addr: "127.0.0.1", Port: 2222, User: h.Sandbox.ID}) {
		t.Fatalf("target = %+v", h.Target)
	}
	known, _ := os.ReadFile(r.m.paths.KnownHosts(h.ID))
	if string(known) != "@cert-authority [127.0.0.1]:2222 ssh-ed25519 GATEWAYCA\n" {
		t.Fatalf("known_hosts = %q", known)
	}
	cert, _ := os.ReadFile(r.m.paths.Certificate(h.ID))
	if !strings.Contains(string(cert), "CERT"+h.Sandbox.ID) {
		t.Fatalf("certificate = %q", cert)
	}
	for _, run := range r.ssh() {
		if !strings.Contains(run, "StrictHostKeyChecking=yes") || !strings.Contains(run, "-i "+r.m.paths.Key(h.ID)) {
			t.Fatalf("ssh takes any host key, or not the sandbox's own: %q", run)
		}
	}
}

func TestTheSameKeyGivesTheSameHostSoAStartCutShortGoesOn(t *testing.T) {
	r := newSandboxRig(t)
	first := r.create(t)
	if again := r.create(t); again.ID != first.ID || r.srv.Count() != 1 {
		t.Fatalf("made %q then %q, %d sandboxes", first.ID, again.ID, r.srv.Count())
	}
}

func TestANewSandboxSaysWhyItsInstallFailed(t *testing.T) {
	r := newSandboxRig(t)
	why := make(chan error, 4)
	if _, err := r.m.CreateSandbox(context.Background(), "req-1", "x", size, func(err error) { why <- err }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-why:
		if err == nil || err.Error() == "" {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no word of the install that can't work")
	}
}

func TestACommandOnASandboxLinkedForADayRenewsItsCertificateFirst(t *testing.T) {
	r := newSandboxRig(t)
	h := r.create(t)
	r.installed(t, h.ID)
	cert := r.m.paths.Certificate(h.ID)
	for _, c := range []struct {
		age     time.Duration
		renewed bool
	}{{22 * time.Hour, false}, {24 * time.Hour, true}} {
		if err := os.WriteFile(cert, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-c.age)
		os.Chtimes(cert, at, at)
		r.m.Run(t.Context(), h.ID, "true", nil)
		if b, _ := os.ReadFile(cert); (string(b) != "old") != c.renewed {
			t.Fatalf("after %s the certificate is %q", c.age, b)
		}
	}
}

func TestAPausedSandboxIsAsleepAndNeverRunsSSH(t *testing.T) {
	r := newSandboxRig(t)
	r.srv.Hold()
	h := r.create(t)
	eventually(t, "waking while it starts", func() bool { return r.link(h.ID).State == StateWaking })
	// Paused before it ever ran: nobody asks it to wake again, since the create's wish ends only once it runs.
	r.m.mu.Lock()
	delete(r.m.awake, h.ID)
	r.m.mu.Unlock()
	r.srv.SetState(h.Sandbox.ID, "suspended")
	eventually(t, "asleep", func() bool { return r.link(h.ID).State == StateAsleep })
	if got := r.ssh(); len(got) != 1 || got[0] != "" {
		t.Fatalf("ssh ran: %q", got)
	}
}

func (r *sandboxRig) asleep(t *testing.T) Host {
	t.Helper()
	h := r.create(t)
	r.installed(t, h.ID)
	if err := r.m.Sleep(context.Background(), h.ID, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "asleep after Sleep", func() bool { return r.link(h.ID).State == StateAsleep })
	return h
}

func TestWakeResumesTheSandboxAndTrustsWhereTheGatewayIsNow(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	if sb, _ := r.srv.Get(h.Sandbox.ID); sb.State != "suspended" {
		t.Fatalf("sandbox = %q", sb.State)
	}
	r.srv.Host, r.srv.Port, r.srv.CA = "gw2.example", 22, "ssh-ed25519 NEWCA"
	if err := r.m.Wake(h.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new address", func() bool { h, _ := r.m.host(h.ID); return h.Target.Addr == "gw2.example" })
	if sb, _ := r.srv.Get(h.Sandbox.ID); sb.State != "running" {
		t.Fatalf("sandbox = %q", sb.State)
	}
	known, _ := os.ReadFile(r.m.paths.KnownHosts(h.ID))
	if string(known) != "@cert-authority gw2.example ssh-ed25519 NEWCA\n" {
		t.Fatalf("known_hosts = %q", known)
	}
	eventually(t, "the wish to end", func() bool {
		r.m.mu.Lock()
		defer r.m.mu.Unlock()
		return !r.m.awake[h.ID]
	})
}

func TestASandboxInstaboxWontResumeFailsAtOnce(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	r.srv.Refuse("card_required")
	if err := r.m.Wake(h.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a failure", func() bool { return r.link(h.ID).Failure == FailOther })
}

func TestASandboxInstaboxBrieflyWontSignAKeyForIsTriedAgain(t *testing.T) {
	r := newSandboxRig(t)
	r.srv.RefuseKeys("unavailable")
	h := r.create(t)
	eventually(t, "a failure", func() bool { return r.link(h.ID).Failure != "" })
	if l := r.link(h.ID); l.Failure != FailTimedOut {
		t.Fatalf("link = %+v", l)
	}
	r.srv.RefuseKeys("")
	r.installed(t, h.ID)
	if sb, _ := r.srv.Get(h.Sandbox.ID); len(sb.Keys) == 0 {
		t.Fatal("never signed")
	}
}

func TestOnlyWakingASandboxCountsAsUsingIt(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	before := r.m.LastUsed(h.ID)
	if err := r.m.Rouse(h.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.m.LastUsed(h.ID); !got.Equal(before) {
		t.Fatal("a look counted as use")
	}
	r.m.heardIdle(h.ID, time.Hour)
	if got := r.m.LastUsed(h.ID); !got.Equal(before) {
		t.Fatal("an idle sandbox took its use back an hour")
	}
	if err := r.m.Wake(h.ID); err != nil {
		t.Fatal(err)
	}
	if !r.m.LastUsed(h.ID).After(before) {
		t.Fatal("a wake didn't count as use")
	}
}

func TestRemovingASandboxDeletesItAndKeepsTheHostWithoutAnAccount(t *testing.T) {
	r := newSandboxRig(t)
	h := r.create(t)
	r.signedOut.Store(true)
	if err := r.m.Remove(h.ID, false); !errors.Is(err, ErrNoSandboxAccount) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := r.m.host(h.ID); !ok {
		t.Fatal("the host went though its sandbox stays")
	}
	r.signedOut.Store(false)
	if err := r.m.Remove(h.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.srv.Get(h.Sandbox.ID); ok {
		t.Fatal("the sandbox stays")
	}
}

func TestWakeAndSleepRefuseAHostThatIsntASandbox(t *testing.T) {
	r := newSandboxRig(t)
	devbox, err := r.m.Add(alias("devbox"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.Wake(devbox.ID); !errors.Is(err, ErrNotSandbox) {
		t.Fatalf("wake: %v", err)
	}
	if err := r.m.Sleep(context.Background(), devbox.ID, false); !errors.Is(err, ErrNotSandbox) {
		t.Fatalf("sleep: %v", err)
	}
}

func TestAMessageToAnAsleepSandboxWakesItAndWaitsInsteadOfFailingOffline(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := r.m.Send(ctx, h.ID, map[string]any{"type": "agent.prompt"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want a wait for the machine", err)
	}
	if sb, _ := r.srv.Get(h.Sandbox.ID); sb.State != "running" {
		t.Fatalf("sandbox = %q, want woken", sb.State)
	}
}

func TestAMessageSentAsTheSandboxDropsOffWakesItOnceItTurnsOutPaused(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	set := func(state LinkState) { r.m.mu.Lock(); r.m.links[h.ID] = Link{State: state}; r.m.mu.Unlock() }
	set(StateConnecting)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() { time.Sleep(300 * time.Millisecond); set(StateAsleep) }()
	r.m.Send(ctx, h.ID, map[string]any{"type": "agent.prompt"})
	if sb, _ := r.srv.Get(h.Sandbox.ID); sb.State != "running" {
		t.Fatalf("sandbox = %q, want woken", sb.State)
	}
}

func TestWhatZoesReadsOnItsOwnLeavesAPausedSandboxAsleep(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	_, stats := r.m.Operation(context.Background(), h.ID, ops.Msg{Op: "stats"})
	_, projects := r.m.Projects(context.Background(), h.ID)
	_, list := r.m.Call(context.Background(), h.ID, "agent.list", map[string]any{"type": "agent.list"})
	for _, err := range []error{stats, projects, list} {
		if _, offline := errors.AsType[Offline](err); !offline {
			t.Fatalf("err = %v, want Offline", err)
		}
	}
	if sb, _ := r.srv.Get(h.Sandbox.ID); sb.State != "suspended" {
		t.Fatalf("sandbox = %q, want it left paused", sb.State)
	}
}

func TestAMessageToAnOfflineSSHHostStillFailsAtOnce(t *testing.T) {
	r := newSandboxRig(t)
	devbox, err := r.m.Add(alias("devbox"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, offline := errors.AsType[Offline](r.m.Send(context.Background(), devbox.ID, map[string]any{})); !offline {
		t.Fatal("want Offline")
	}
}

func TestAMessageToAnAsleepSandboxFailsAtOnceWithoutAnAccount(t *testing.T) {
	r := newSandboxRig(t)
	h := r.asleep(t)
	r.signedOut.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, offline := errors.AsType[Offline](r.m.Send(ctx, h.ID, map[string]any{})); !offline {
		t.Fatal("want Offline at once")
	}
}

func TestAnAuthorityWithANewlineIsNeverTrusted(t *testing.T) {
	r := newSandboxRig(t)
	r.srv.CA = "ssh-ed25519 OK\n@cert-authority * ssh-ed25519 EVIL"
	h := r.create(t)
	eventually(t, "the wake to fail", func() bool { s := r.link(h.ID).State; return s == StateFailed || s == StateRetrying })
	known, _ := os.ReadFile(r.m.paths.KnownHosts(h.ID))
	if strings.Contains(string(known), "EVIL") {
		t.Fatalf("known_hosts = %q", known)
	}
}

func TestASandboxInLineIsWaitedForAndSaysItsPlace(t *testing.T) {
	r := newSandboxRig(t)
	r.srv.Busy(true)
	var failures atomic.Int32
	id, err := r.m.CreateSandbox(context.Background(), "req-1", "zoes-2", instabox.Spec{Kind: instabox.Kind{GPU: "l4", Count: 1}, Wait: true}, func(error) { failures.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "its place in line", func() bool { return r.link(id) == Link{State: StateWaking, Queue: 2} })
	h, _ := r.m.host(id)
	if slices.Contains(r.srv.Calls(), "POST start") {
		t.Fatal("a sandbox in line was started, as if it were paused")
	}
	r.srv.Place(h.Sandbox.ID, 0)
	r.installed(t, id)
	if r.link(id).Queue != 0 {
		t.Fatalf("link = %+v", r.link(id))
	}
}

func TestAStoppedGPUSandboxWaitsInLineToWake(t *testing.T) {
	r := newSandboxRig(t)
	id, err := r.m.CreateSandbox(context.Background(), "req-1", "zoes-2", instabox.Spec{Kind: instabox.Kind{GPU: "rtx4090", Count: 1}}, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	r.installed(t, id)
	if err := r.m.Sleep(context.Background(), id, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it to stop", func() bool { return r.link(id).State == StateAsleep })
	r.srv.Busy(true)
	r.m.Wake(id)
	eventually(t, "its place in line", func() bool { return r.link(id).Queue == 2 })

	if fresh, err := r.m.LeaveLine(context.Background(), id); fresh || err != nil {
		t.Fatalf("leaving the line: made anew %v, %v", fresh, err)
	}
	eventually(t, "it to sleep on", func() bool { return r.link(id) == Link{State: StateAsleep} })
	h, _ := r.m.host(id)
	if b, there := r.srv.Get(h.Sandbox.ID); !there || b.Queue != 0 || b.State != "stopped" {
		t.Fatalf("on Instabox: %+v, there %v", b, there)
	}
	if _, err := r.m.LeaveLine(context.Background(), id); !errors.Is(err, ErrNotInLine) {
		t.Fatalf("out of line already: %v", err)
	}
}

func TestAGPUOrMacNeverMadeGoesWhenItLeavesTheLine(t *testing.T) {
	r := newSandboxRig(t)
	r.srv.Busy(true)
	for key, kind := range map[string]instabox.Kind{"gpu": {GPU: "l4", Count: 1}, "mac": {OS: instabox.MacOS}} {
		id, err := r.m.CreateSandbox(context.Background(), key, key, instabox.Spec{Kind: kind, Wait: true}, func(error) {})
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, "its place in line", func() bool { return r.link(id).Queue == 2 })
		if fresh, err := r.m.LeaveLine(context.Background(), id); !fresh || err != nil || r.srv.Count() != 0 {
			t.Fatalf("%s: made anew %v, %v, %d left", key, fresh, err, r.srv.Count())
		}
	}
}
