//go:build unix

package sandbox

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	"pocketd/internal/instabox/instaboxtest"
	"pocketd/internal/move"
	"pocketd/internal/ops"
	"pocketd/internal/proto"
	"pocketd/internal/statedb"
	"pocketd/internal/sysstat"
)

// world is this machine and its sandboxes, each a folder here; there is the first sandbox's.
type world struct {
	t           *testing.T
	here, there string
	project     string
	srv         *instaboxtest.Server

	mu      sync.Mutex
	hosts   []hosts.Entry
	made    int
	changed chan struct{}
	used    time.Time
	idle    time.Duration
	uptime  time.Duration
	repos   []string
	// slow makes the unpushed look hang until its time is up.
	slow bool
	// drops is how many of the next launches find the sandbox paused.
	drops  int
	opened []proto.LaunchSpec
	// launches is each launch's request id; refusals is how many of the next ones fail.
	launches []string
	refusals int
	// broken is why every wake fails, "" when they work.
	broken hosts.Failure
	// halfway is how many of the next launches fail once their worktree is made.
	halfway int
	roused  int
	// agents is each session's folder by its tagged id, keys the session each launch made, and closed those ended.
	agents map[string]string
	keys   map[string]string
	closed []string
	// stuck is how many of the next removals fail.
	stuck int
	// sent is each agent at work on a host that was launched from here.
	sent []string
	// working is what each host last said is at work there, and stats its load.
	working map[string]int
	stats   map[string]sysstat.Stats
	// teardowns is how many of the next worktree deletes fail in their script.
	teardowns int
	// fresh is a machine in line that was never made, and left how many times one left it.
	fresh bool
	left  int
	// stopped is each sleep so far, whether it was a stop.
	stopped []bool
	// commands is every command run, by host.
	commands []string
	// making, when set, gets a value as a create begins, then holds it until another is taken.
	making chan struct{}
	// running, when set, gets a value at each command, which then waits to be cut short. removing, when set, gets one as
	// a removal begins, then holds it until another is taken.
	running, removing chan struct{}
}

func (w *world) env(home string) func() []string {
	return func() []string { return []string{"HOME=" + home, "PATH=" + home + "/bin:/usr/bin:/bin"} }
}

// home is a sandbox's folder.
func (w *world) home(id string) string {
	if id == "h1" {
		return w.there
	}
	return w.there + "-" + id
}

func (w *world) tell() { close(w.changed); w.changed = make(chan struct{}) }

func (w *world) CreateSandbox(ctx context.Context, key, name string, spec instabox.Spec, failed func(error)) (string, error) {
	if w.making != nil {
		w.making <- struct{}{}
		<-w.making
	}
	// As hosts does: what was asked for is made, whoever gave up.
	made, err := instabox.New(w.srv.URL, "ibk_k").Create(context.WithoutCancel(ctx), key, "s-"+key, spec)
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if i := slices.IndexFunc(w.hosts, func(e hosts.Entry) bool { return e.Sandbox.ID == made }); i >= 0 {
		return w.hosts[i].ID, nil
	}
	w.made++
	id := fmt.Sprintf("h%d", w.made)
	os.MkdirAll(w.home(id), 0o755)
	w.t.Cleanup(func() { os.RemoveAll(w.home(id)) })
	w.hosts = append(w.hosts, hosts.Entry{Host: hosts.Host{ID: id, Name: name, Sandbox: hosts.Sandbox{Provider: hosts.ProviderInstabox, ID: made}}, Link: hosts.Link{State: hosts.StateOnline}})
	w.tell()
	return id, nil
}

func (w *world) List() []hosts.Entry {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.hosts)
}

func (w *world) Changed() <-chan struct{} { w.mu.Lock(); defer w.mu.Unlock(); return w.changed }

func (w *world) LastUsed(string) time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.used }

func (w *world) Sent(string) ([]string, error) { w.mu.Lock(); defer w.mu.Unlock(); return w.sent, nil }

func (w *world) Working(id string) (int, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n, ok := w.working[id]; ok {
		return n, time.Now()
	}
	return 0, time.Time{}
}

func (w *world) Stats(_ context.Context, id string) (sysstat.Stats, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats[id], nil
}

func (w *world) link(state hosts.LinkState) { w.linkOf(w.List()[0].ID, state) }

func (w *world) linkOf(id string, state hosts.LinkState) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.hosts {
		if w.hosts[i].ID == id {
			w.hosts[i].Link.State = state
		}
	}
	w.tell()
}

func (w *world) Rouse(id string) error {
	if w.broken != "" {
		// As a real one does, it says so only once it has tried.
		time.AfterFunc(20*time.Millisecond, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			for i := range w.hosts {
				w.hosts[i].Link = hosts.Link{State: hosts.StateFailed, Failure: w.broken}
			}
			w.tell()
		})
		return nil
	}
	w.linkOf(id, hosts.StateOnline)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.roused++
	return nil
}

func (w *world) Sleep(_ context.Context, id string, stop bool) error {
	w.mu.Lock()
	w.stopped = append(w.stopped, stop)
	w.mu.Unlock()
	w.linkOf(id, hosts.StateAsleep)
	return nil
}

func (w *world) LeaveLine(_ context.Context, id string) (bool, error) {
	w.left++
	if !w.fresh {
		w.linkOf(id, hosts.StateAsleep)
	}
	return w.fresh, nil
}

func (w *world) Remove(id string, _ bool) error {
	if w.removing != nil {
		w.removing <- struct{}{}
		<-w.removing
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.hosts, func(e hosts.Entry) bool { return e.ID == id })
	if i < 0 {
		return hosts.ErrUnknown
	}
	if w.stuck > 0 {
		w.stuck--
		return errors.New("Instabox is down")
	}
	w.srv.Forget(w.hosts[i].Sandbox.ID)
	w.hosts = slices.Delete(w.hosts, i, i+1)
	w.tell()
	return nil
}

func (w *world) Run(ctx context.Context, id, command string, stdin []byte) error {
	if w.running != nil {
		w.running <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	w.mu.Lock()
	w.commands = append(w.commands, id)
	w.mu.Unlock()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Env, cmd.Stdin = w.env(w.home(id))(), bytes.NewReader(stdin)
	return cmd.Run()
}

func (w *world) Host(ctx context.Context, id string) (*move.Host, error) {
	if id == "" {
		return move.Local(w.here, w.here+"/.zoes", w.env(w.here)), nil
	}
	h := move.Local(w.home(id), w.home(id)+"/.zoes", w.env(w.home(id)))
	call := h.Call
	h.Call = func(m ops.Msg) (ops.Msg, error) {
		if ctx.Err() != nil {
			return ops.Msg{}, ctx.Err()
		}
		if w.slow && m.Op == "exec" {
			<-ctx.Done()
			return ops.Msg{}, ctx.Err()
		}
		if m.Op == "status" {
			return ops.Msg{Status: &ops.Status{IdleSecs: int64(w.idle.Seconds()), Uptime: int64(w.uptime.Seconds())}}, nil
		}
		return call(m)
	}
	return h, nil
}

func (w *world) Projects(context.Context, string) ([]string, error) { return w.repos, nil }

// Open makes the session's worktree, once per key.
func (w *world) Open(_ context.Context, id, key string, spec proto.LaunchSpec) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.launches = append(w.launches, key)
	i := slices.IndexFunc(w.hosts, func(e hosts.Entry) bool { return e.ID == id })
	if w.drops > 0 {
		w.drops--
		w.hosts[i].Link.State = hosts.StateAsleep
		return "", hosts.Offline{Name: "sandbox"}
	}
	if w.hosts[i].Link.State != hosts.StateOnline {
		return "", hosts.Offline{Name: "sandbox"}
	}
	if w.refusals > 0 {
		w.refusals--
		return "", errors.New("no room on the disk")
	}
	if agent := w.keys[key]; agent != "" {
		return agent, nil
	}
	w.opened = append(w.opened, spec)
	w.repos = []string{spec.Project}
	agent := hosts.Tag(id, fmt.Sprintf("a%d", len(w.keys)+1))
	n := spec.Checkout.New
	tree := w.home(id) + "/trees/" + n.Name
	w.git(spec.Project, "worktree", "add", "-q", "-b", n.Name, tree, n.Base)
	if w.halfway > 0 {
		w.halfway--
		return "", errors.New("setup exited 1")
	}
	w.keys[key], w.agents[agent] = agent, tree
	return agent, nil
}

func (w *world) Folder(_ context.Context, agent string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if at := w.agents[agent]; at != "" {
		return at, nil
	}
	return "", errors.New("not running")
}

// Agents is every session on the host, those Folder can't place among them.
func (w *world) Agents(_ context.Context, id string) ([]proto.AgentSummary, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var all []proto.AgentSummary
	for agent, at := range w.agents {
		if host, theirs := hosts.Untag(agent); host == id {
			all = append(all, proto.AgentSummary{ID: theirs, Cwd: at, Status: "idle"})
		}
	}
	return all, nil
}

func (w *world) Close(_ context.Context, agent string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = append(w.closed, agent)
	delete(w.agents, agent)
	return nil
}

func (w *world) DeleteWorktree(_ context.Context, id, path string, _ []string, d hosts.Deletion) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if d.Teardown && w.teardowns > 0 {
		w.teardowns--
		return errors.New("the teardown script failed")
	}
	repo := w.git(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	branch := w.git(path, "branch", "--show-current")
	w.git(repo, "worktree", "remove", "--force", path)
	w.git(repo, "branch", "-q", "-D", branch)
	return nil
}

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Env = w.env(w.here)()
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (*world, *Service, *sql.DB) {
	t.Helper()
	w := &world{t: t, here: t.TempDir(), there: t.TempDir(), srv: instaboxtest.New("ibk_k"), changed: make(chan struct{}),
		agents: map[string]string{}, keys: map[string]string{}, working: map[string]int{}, stats: map[string]sysstat.Stats{}}
	t.Cleanup(w.srv.Close)
	w.project = w.here + "/code/app"
	os.MkdirAll(w.project, 0o755)
	w.git(w.project, "init", "-q", "-b", "main")
	w.git(w.project, "config", "user.name", "Ada")
	w.git(w.project, "config", "user.email", "ada@example.com")
	write(t, w.project+"/a.txt", "one\n", 0o644)
	w.git(w.project, "add", ".")
	w.git(w.project, "commit", "-qm", "one")
	db, err := statedb.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := Open(db, w, w.srv.URL, ".zoes", w.env(w.here))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(context.Background(), "ibk_k"); err != nil {
		t.Fatal(err)
	}
	s.Store.set("claude_token = ?, github_token = ?", "sk-ant-oat01-x", "gho_x")
	t.Cleanup(func() {
		eventually(t, "sends to end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.sending) == 0 })
	})
	return w, s, db
}

// run serves s until the test ends.
func run(t *testing.T, s *Service) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		<-done
		eventually(t, "starts to end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.jobs)+len(s.sending) == 0 })
	})
	eventually(t, "the service", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.ctx != nil })
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("no %s", what)
}

func (w *world) spec(provider string) proto.LaunchSpec {
	return proto.LaunchSpec{Project: w.project, Provider: provider, Prompt: "Fix the login page on phones today", Checkout: proto.Checkout{New: &proto.NewWorktree{Name: "fix", Base: "main"}}}
}

func state(s *Service, id string) string { sb, _ := s.Get(id); return sb.State }

func machineOf(s *Service, id string) Machine {
	sb, _ := s.Get(id)
	m, _ := s.getMachine(sb.Machine)
	return m
}

func deleteSession(s *Service, id string) error { return s.Delete(context.Background(), id) }

func TestAStartSignsInCopiesTheProjectAndRunsTheSession(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	if n := len(s.List().Sandboxes); n != 1 {
		t.Fatalf("the same start twice made %d", n)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	sb, _ := s.Get("r1")
	if sb.Agent != hosts.Tag("h1", "a1") || sb.Tree != w.there+"/code/app" || w.srv.Count() != 1 {
		t.Fatalf("sandbox = %+v, %d made", sb, w.srv.Count())
	}
	if made, _ := w.srv.Get(w.hosts[0].Sandbox.ID); machineOf(s, "r1").Size != (instabox.Size{VCPUs: 4, MemMiB: 8192}) || made.VCPUs != 4 {
		t.Fatalf("size %+v, made %+v", machineOf(s, "r1").Size, made)
	}
	if len(w.opened) != 1 || w.opened[0].Project != sb.Tree || w.opened[0].Checkout.New.Name != "fix" {
		t.Fatalf("opened = %+v", w.opened)
	}
	if b, _ := os.ReadFile(sb.Tree + "/a.txt"); string(b) != "one\n" {
		t.Fatalf("a.txt = %q", b)
	}
	token := w.there + "/.zoes/claude.token"
	if b, _ := os.ReadFile(token); string(b) != "sk-ant-oat01-x" {
		t.Fatalf("claude.token = %q", b)
	}
	if info, _ := os.Stat(token); info.Mode().Perm() != 0o600 {
		t.Fatalf("claude.token is %v", info.Mode())
	}
	if b, _ := os.ReadFile(w.there + "/.git-credentials"); string(b) != "https://x-access-token:gho_x@github.com\n" {
		t.Fatalf(".git-credentials = %q", b)
	}
	if got := w.git(w.agents[sb.Agent], "config", "--local", "user.email"); got != "ada@example.com" {
		t.Fatalf("commits carry %q", got)
	}
}

func TestAStartNeedsAnAccountAClaudeSignInAndANewWorktree(t *testing.T) {
	w, s, _ := setup(t)
	spec := w.spec("claude")
	spec.Checkout = proto.Checkout{Worktree: w.project}
	if s.Start("r1", spec, "") == nil {
		t.Fatal("started in a folder of this machine")
	}
	s.Store.set("claude_token = ''")
	if s.Start("r1", w.spec("claude"), "") == nil {
		t.Fatal("started Claude without a login")
	}
	s.Disconnect()
	if err := s.Start("r1", w.spec("codex"), ""); !errors.Is(err, hosts.ErrNoSandboxAccount) {
		t.Fatalf("err = %v", err)
	}
	if len(s.List().Sandboxes) != 0 {
		t.Fatal("a refused start left a sandbox")
	}
}

func TestAFailedStartGoesOnFromItsStepOnTheSameSandbox(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	write(t, w.there+"/.bash_profile", "export PATH=\"$HOME/bin:$PATH\"\n", 0o644)
	write(t, w.there+"/bin/codex", "#!/bin/sh\nexit 1\n", 0o755)
	if err := s.Start("r1", w.spec("codex"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failure", func() bool { return state(s, "r1") == proto.SandboxFailed })
	if sb, _ := s.Get("r1"); sb.Code != proto.CodeAgentLogin || sb.Step != proto.SandboxCopying {
		t.Fatalf("sandbox = %+v", sb)
	}
	write(t, w.there+"/bin/codex", "#!/bin/sh\nexit 0\n", 0o755)
	w.link(hosts.StateAsleep)
	if err := s.Retry("r1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	if w.srv.Count() != 1 || w.roused != 1 {
		t.Fatalf("%d sandboxes made, roused %d times", w.srv.Count(), w.roused)
	}
	if s.Retry("r1") == nil {
		t.Fatal("retried a start that worked")
	}
}

func TestALaunchThatFailedIsAskedForAnew(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.refusals = 1
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failure", func() bool { return state(s, "r1") == proto.SandboxFailed })
	if err := s.Retry("r1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	if len(w.launches) != 2 || w.launches[0] == w.launches[1] || w.srv.Count() != 1 {
		t.Fatalf("launches %q on %d machines", w.launches, w.srv.Count())
	}
}

func TestAStartWakesASandboxPausedUnderIt(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.drops = 1
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	if len(w.launches) != 2 || w.launches[0] != w.launches[1] {
		t.Fatalf("launches %q: the first may have worked", w.launches)
	}
}

func TestALostCreateThenRefusedIsAskedForAnew(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.srv.LoseAnswers(true)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failure", func() bool { return state(s, "r1") == proto.SandboxFailed })
	w.srv.LoseAnswers(false)
	w.srv.Refuse("spec_not_allowed")
	if err := s.Retry("r1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a refusal", func() bool { return state(s, "r1") == proto.SandboxFailed })
	if machineOf(s, "r1").Lost {
		t.Fatal("still looks for a machine Instabox says it never made")
	}
}

func TestARestartGoesOnWithAStartItCutShort(t *testing.T) {
	w, s, db := setup(t)
	// Never run, so the start only gets as far as being saved.
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	again, err := Open(db, w, w.srv.URL, ".zoes", w.env(w.here))
	if err != nil {
		t.Fatal(err)
	}
	run(t, again)
	eventually(t, "session", func() bool { return state(again, "r1") == proto.SandboxStarted })
}

func TestDeletingASandboxStillBeingMadeLeavesNothingBehind(t *testing.T) {
	w, s, _ := setup(t)
	w.making = make(chan struct{})
	run(t, s)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	<-w.making
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	w.making <- struct{}{}
	eventually(t, "job end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.jobs) == 0 })
	if len(s.List().Sandboxes) != 0 || w.srv.Count() != 0 || len(w.List()) != 0 {
		t.Fatalf("left %+v, %d on Instabox, hosts %+v", s.List(), w.srv.Count(), w.List())
	}
}

func TestAMachineMadeAfterItsSessionClosedIsKeptTrackOfUntilItIsDeleted(t *testing.T) {
	w, s, _ := setup(t)
	w.making, w.stuck = make(chan struct{}), 1
	run(t, s)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	<-w.making
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	w.making <- struct{}{}
	eventually(t, "job end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.jobs) == 0 })
	if w.srv.Count() != 1 || len(s.MachineList().Machines) != 1 || s.Disconnect() == nil {
		t.Fatalf("%d on Instabox, listed %+v", w.srv.Count(), s.MachineList().Machines)
	}
	s.look(context.Background(), time.Now().Add(DeleteAfter+time.Second))
	if w.srv.Count() != 0 || len(s.MachineList().Machines) != 0 {
		t.Fatalf("%d on Instabox, listed %+v", w.srv.Count(), s.MachineList().Machines)
	}
}

func TestACreateWhoseAnswerWasLostNeverMakesOrLeavesASecondMachine(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.srv.LoseAnswers(true)
	for _, id := range []string{"r1", "r2"} {
		if err := s.Start(id, w.spec("claude"), ""); err != nil {
			t.Fatal(err)
		}
		eventually(t, "failure", func() bool { return state(s, id) == proto.SandboxFailed })
	}
	w.srv.LoseAnswers(false)
	w.srv.SetKey("ibk_other")
	if deleteSession(s, "r2") == nil || state(s, "r2") != proto.SandboxFailed {
		t.Fatal("forgot a machine that may be running")
	}
	if err := s.Retry("r1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a refusal", func() bool { return state(s, "r1") == proto.SandboxFailed })
	w.srv.SetKey("ibk_k")
	w.srv.Refuse("rate_limited")
	if deleteSession(s, "r2") == nil || state(s, "r2") != proto.SandboxFailed {
		t.Fatal("forgot a machine when asked too often")
	}
	w.srv.Refuse("")
	if err := deleteSession(s, "r2"); err != nil {
		t.Fatal(err)
	}
	if err := s.Retry("r1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	if w.srv.Count() != 1 {
		t.Fatalf("%d machines on Instabox", w.srv.Count())
	}
}

func TestACreateWhoseAnswerIsLostAfterItsDeleteLeavesNoMachine(t *testing.T) {
	w, s, _ := setup(t)
	w.making = make(chan struct{})
	run(t, s)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	<-w.making
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	w.srv.LoseAnswers(true)
	w.making <- struct{}{}
	<-w.making
	w.making <- struct{}{}
	eventually(t, "job end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.jobs) == 0 })
	if w.srv.Count() != 0 {
		t.Fatalf("%d machines on Instabox", w.srv.Count())
	}
}

func TestAMachineNobodyHeardOfGoesAfterTwelveHours(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.srv.LoseAnswers(true)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failure", func() bool { return state(s, "r1") == proto.SandboxFailed })
	w.srv.LoseAnswers(false)
	s.look(context.Background(), time.Now().Add(DeleteAfter+time.Second))
	if state(s, "r1") != proto.SandboxDeleted || w.srv.Count() != 0 {
		t.Fatalf("sandbox %s, %d on Instabox", state(s, "r1"), w.srv.Count())
	}
}

func TestADeleteUnderWayKeepsItsStartFromGoingOn(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.running, w.removing = make(chan struct{}), make(chan struct{})
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	<-w.running
	done := make(chan error)
	go func() { done <- deleteSession(s, "r1") }()
	<-w.removing
	eventually(t, "job end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.jobs) == 0 })
	select {
	case <-w.running:
		t.Fatal("signed in again while it was being deleted")
	case <-time.After(50 * time.Millisecond):
	}
	w.removing <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(s.List().Sandboxes) != 0 || w.srv.Count() != 0 {
		t.Fatalf("left %+v", s.List())
	}
}

func TestAStartThatFailedPausesThenGoesLikeAnyOther(t *testing.T) {
	for _, link := range []hosts.LinkState{hosts.StateRetrying, hosts.StateFailed} {
		failedStart(t, link)
	}
}

func failedStart(t *testing.T, link hosts.LinkState) {
	w, s, _ := started(t, 0)
	s.change("r1", func(sb *Sandbox) { sb.State, sb.Step = proto.SandboxFailed, proto.SandboxCopying })
	s.changeMachine("m1", func(m *Machine) { m.Ran, m.Used = false, time.Now() })
	w.link(link)
	at := time.Now()
	s.look(context.Background(), at.Add(PauseAfter/2))
	if w.hosts[0].Link.State != link {
		t.Fatal("paused too soon")
	}
	s.look(context.Background(), at.Add(PauseAfter+time.Second))
	if w.hosts[0].Link.State != hosts.StateAsleep || state(s, "r1") != proto.SandboxFailed {
		t.Fatalf("link %s, sandbox %s", w.hosts[0].Link.State, state(s, "r1"))
	}
	s.look(context.Background(), at.Add(DeleteAfter+time.Second))
	if state(s, "r1") != proto.SandboxDeleted || w.srv.Count() != 0 {
		t.Fatalf("sandbox %s, %d on Instabox", state(s, "r1"), w.srv.Count())
	}
}

func TestDisconnectIsRefusedWhileASandboxWouldBeLeftRunning(t *testing.T) {
	_, s, _ := started(t, 0)
	if s.Disconnect() == nil || s.Store.Load().Key == "" {
		t.Fatal("disconnected")
	}
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Disconnect(); err != nil || s.Store.Load().Key != "" {
		t.Fatalf("still connected: %v", err)
	}
}

func TestASizeTheAccountNoLongerHasGivesWayToItsDefaultForNewMachinesToo(t *testing.T) {
	_, s, _ := setup(t)
	if err := s.SetSize(instabox.Size{VCPUs: 64, MemMiB: 131072}); err != nil {
		t.Fatal(err)
	}
	var shown proto.SandboxSize
	for _, z := range s.Account(context.Background(), "").Sizes {
		if z.Chosen {
			shown = z
		}
	}
	if got := s.Store.Load().Size; shown.VCPUs == 0 || got != (instabox.Size{VCPUs: shown.VCPUs, MemMiB: shown.MemMiB}) {
		t.Fatalf("shows %+v, makes %+v", shown, got)
	}
}

func TestAnotherAccountsKeyIsRefusedWhileThereAreSandboxes(t *testing.T) {
	w, s, _ := started(t, 0)
	w.srv.SetKey("ibk_new")
	if err := s.Connect(context.Background(), "ibk_new"); err != nil {
		t.Fatalf("a new key of the same account: %v", err)
	}
	w.srv.SetOrg("org_2")
	w.srv.SetKey("ibk_theirs")
	if s.Connect(context.Background(), "ibk_theirs") == nil || s.Store.Load().Key != "ibk_new" {
		t.Fatal("took a key that can't see the sandbox")
	}
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(context.Background(), "ibk_theirs"); err != nil {
		t.Fatal(err)
	}
}

func TestIdleTimeDecidesWhatBecomesOfASandbox(t *testing.T) {
	for _, c := range []struct {
		state hosts.LinkState
		idle  time.Duration
		kept  bool
		want  act
	}{
		{hosts.StateOnline, PauseAfter - time.Second, false, leave},
		{hosts.StateOnline, PauseAfter, false, settle},
		{hosts.StateOnline, DeleteAfter, true, settle},
		{hosts.StateAsleep, DeleteAfter - time.Second, false, leave},
		{hosts.StateAsleep, DeleteAfter, false, rouse},
		{hosts.StateAsleep, 10 * DeleteAfter, true, leave},
		{hosts.StateWaking, DeleteAfter, false, leave},
	} {
		if got := next(c.state, c.idle, c.kept); got != c.want {
			t.Errorf("%s idle %s kept %v: %d, want %d", c.state, c.idle, c.kept, got, c.want)
		}
	}
}

// started is a sandbox whose session last worked ago before now, with its repo cloned from a remote.
func started(t *testing.T, ago time.Duration) (*world, *Service, string) {
	t.Helper()
	w, s, _ := setup(t)
	remote := w.here + "/remote.git"
	w.git(w.here, "clone", "-q", "--bare", w.project, remote)
	repo := w.there + "/code/app"
	w.git(w.here, "clone", "-q", remote, repo)
	w.repos = []string{repo}
	id, err := w.CreateSandbox(context.Background(), "r1", "x", instabox.Spec{Size: instabox.Size{VCPUs: 4, MemMiB: 8192}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.used, w.idle = time.Now().Add(-ago), ago
	m := &Machine{ID: "m1", Name: "zoes-1", Size: instabox.Size{VCPUs: 4, MemMiB: 8192}, Host: id, Ran: true, Used: w.used, Since: 1}
	sb := &Sandbox{ID: "r1", State: proto.SandboxStarted, Spec: w.spec("claude"), Machine: "m1", Tree: repo, Agent: hosts.Tag(id, "a1")}
	if err := errors.Join(s.saveMachine(m), s.save(sb)); err != nil {
		t.Fatal(err)
	}
	s.machines, s.all = append(s.machines, m), append(s.all, sb)
	return w, s, repo
}

func TestATenMinuteIdleSandboxIsPausedAndRemembersWhatItHolds(t *testing.T) {
	w, s, repo := started(t, PauseAfter+time.Second)
	write(t, repo+"/new.txt", "x", 0o644)
	s.look(context.Background(), time.Now())
	sb := machineOf(s, "r1")
	if w.hosts[0].Link.State != hosts.StateAsleep || sb.Work == nil || *sb.Work != (proto.SandboxWork{Files: 1}) || sb.Kept || sb.Since != 0 {
		t.Fatalf("link %s, sandbox %+v", w.hosts[0].Link.State, sb)
	}
}

func TestASandboxWhoseRepositoriesReadTooSlowlyIsPausedAllTheSame(t *testing.T) {
	w, s, _ := started(t, PauseAfter+time.Minute)
	defer func(d time.Duration) { scanWithin = d }(scanWithin)
	scanWithin, w.slow = 50*time.Millisecond, true
	s.look(context.Background(), time.Now())
	if sb := machineOf(s, "r1"); w.hosts[0].Link.State != hosts.StateAsleep || sb.Since != 0 || sb.Work != nil {
		t.Fatalf("link %s, work %+v", w.hosts[0].Link.State, sb.Work)
	}
}

func TestASandboxUsedWhileThisMachineWasOffIsNotDeleted(t *testing.T) {
	w, s, _ := started(t, DeleteAfter+time.Hour)
	w.idle, w.uptime = 3*time.Hour, 20*time.Hour
	s.look(context.Background(), time.Now())
	sb := machineOf(s, "r1")
	if state(s, "r1") != proto.SandboxStarted || sb.Kept || w.hosts[0].Link.State != hosts.StateAsleep || time.Since(sb.Used) > 4*time.Hour {
		t.Fatalf("link %s, sandbox %+v", w.hosts[0].Link.State, sb)
	}
}

func TestASandboxNobodyCanReachIsPausedInTheEnd(t *testing.T) {
	w, s, _ := started(t, 0)
	w.link(hosts.StateRetrying)
	for range unreachedLooks - 1 {
		s.look(context.Background(), time.Now())
	}
	if w.hosts[0].Link.State != hosts.StateRetrying {
		t.Fatal("paused too soon")
	}
	s.look(context.Background(), time.Now())
	if w.hosts[0].Link.State != hosts.StateAsleep {
		t.Fatal("left running")
	}
}

func TestASandboxAtWorkIsLeftAlone(t *testing.T) {
	w, s, _ := started(t, PauseAfter+time.Second)
	// The sandbox itself says it was used since this machine last heard.
	w.idle = time.Second
	s.look(context.Background(), time.Now())
	if w.hosts[0].Link.State != hosts.StateOnline {
		t.Fatal("paused a sandbox at work")
	}
}

func TestATwelveHourIdleSandboxWithEverythingPushedIsDeletedAndSaysSo(t *testing.T) {
	w, s, _ := started(t, DeleteAfter+time.Second)
	s.look(context.Background(), time.Now())
	if sb, _ := s.Get("r1"); sb.State != proto.SandboxDeleted || len(w.hosts) != 0 || w.srv.Count() != 0 {
		t.Fatalf("sandbox %+v, hosts %+v", sb, w.hosts)
	}
	if err := deleteSession(s, "r1"); err != nil || len(s.List().Sandboxes) != 0 {
		t.Fatalf("forgetting it: %v", err)
	}
}

func TestATwelveHourIdleSandboxWithUnpushedWorkIsKeptPaused(t *testing.T) {
	for name, leave := range map[string]func(*world, string){
		"a commit": func(w *world, repo string) { w.git(repo, "commit", "-q", "--allow-empty", "-m", "two") },
		"a file":   func(w *world, repo string) { write(w.t, repo+"/new.txt", "x", 0o644) },
		"a repository nobody can read": func(w *world, repo string) {
			w.repos = append(w.repos, w.there+"/gone")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, s, repo := started(t, DeleteAfter+time.Second)
			leave(w, repo)
			s.look(context.Background(), time.Now())
			if sb := machineOf(s, "r1"); state(s, "r1") != proto.SandboxStarted || !sb.Kept || w.hosts[0].Link.State != hosts.StateAsleep {
				t.Fatalf("sandbox %+v, hosts %+v", sb, w.hosts)
			}
			s.look(context.Background(), time.Now().Add(DeleteAfter))
			if w.roused != 0 {
				t.Fatal("woke a kept sandbox to look again")
			}
		})
	}
}

func TestAPausedSandboxIsRousedForOneLastLookBeforeItIsDeleted(t *testing.T) {
	w, s, _ := started(t, DeleteAfter+time.Second)
	w.link(hosts.StateAsleep)
	now := time.Now()
	s.look(context.Background(), now)
	if sb, _ := s.Get("r1"); w.roused != 1 || sb.State != proto.SandboxStarted {
		t.Fatalf("roused %d times, sandbox %+v", w.roused, sb)
	}
	w.link(hosts.StateAsleep)
	s.look(context.Background(), now.Add(time.Minute))
	if w.roused != 1 {
		t.Fatal("roused again within the hour")
	}
	w.link(hosts.StateOnline)
	s.look(context.Background(), now.Add(2*time.Minute))
	if state(s, "r1") != proto.SandboxDeleted {
		t.Fatal("still there after the look")
	}
}

func TestADeletedSandboxNamesTheBranchItPushedAndNoOther(t *testing.T) {
	for _, c := range []struct{ asked, on, want string }{
		{"", "renamed", "renamed"},
		{"", "unpushed", ""},
		{"", "", ""},
		{"theirs", "", "theirs"},
	} {
		w, s, repo := started(t, DeleteAfter+time.Second)
		tree := w.there + "/tree"
		w.git(repo, "worktree", "add", "-q", "--detach", tree)
		if c.on != "" {
			w.git(tree, "checkout", "-q", "-b", c.on)
		}
		if c.on == "renamed" {
			w.git(tree, "push", "-q", "origin", c.on)
		}
		sb := s.find("r1")
		sb.Place, sb.Spec.Checkout.New.Branch = tree, c.asked
		s.look(context.Background(), time.Now())
		if got := s.List().Sandboxes[0]; got.State != proto.SandboxDeleted || got.Branch != c.want {
			t.Errorf("asked for %q, on %q: %s, branch %q", c.asked, c.on, got.State, got.Branch)
		}
	}
}

func TestUsingAKeptSandboxEndsItsKeeping(t *testing.T) {
	w, s, _ := started(t, DeleteAfter+time.Second)
	s.changeMachine("m1", func(m *Machine) { m.Kept = true })
	w.used, w.idle = time.Now(), 0
	s.look(context.Background(), time.Now())
	if machineOf(s, "r1").Kept {
		t.Fatal("still kept")
	}
}

func TestASandboxDeletedOnInstaboxSaysSo(t *testing.T) {
	w, s, _ := started(t, time.Minute)
	w.srv.Forget(w.hosts[0].Sandbox.ID)
	w.link(hosts.StateFailed)
	s.look(context.Background(), time.Now())
	if sb, _ := s.Get("r1"); sb.State != proto.SandboxDeleted || sb.Reason == "" {
		t.Fatalf("sandbox %+v", sb)
	}
}

func TestUnpushedWorkCountsEveryWorktreeBranchAndStash(t *testing.T) {
	w, s, repo := started(t, time.Minute)
	count := func() proto.SandboxWork {
		t.Helper()
		work, _, err := s.unpushed(context.Background(), machineOf(s, "r1"))
		if err != nil {
			t.Fatal(err)
		}
		return *work
	}
	if got := count(); got != (proto.SandboxWork{}) {
		t.Fatalf("a fresh clone holds %+v", got)
	}
	tree := w.there + "/trees/with space"
	w.git(repo, "worktree", "add", "-q", "-b", "fix", tree)
	write(t, tree+"/a.txt", "two\n", 0o644)
	w.git(tree, "commit", "-qam", "two")
	write(t, tree+"/b.txt", "b", 0o644)
	write(t, repo+"/a.txt", "stashed\n", 0o644)
	w.git(repo, "stash", "-q")
	w.git(tree, "checkout", "-q", "--detach")
	w.git(tree, "commit", "-q", "--allow-empty", "-m", "three")
	if got := count(); got != (proto.SandboxWork{Files: 1, Commits: 3}) {
		t.Fatalf("got %+v", got)
	}
	w.git(w.there, "clone", "-q", repo, w.there+"/other")
	w.git(w.there+"/other", "commit", "-q", "--allow-empty", "-m", "four")
	if got := count(); got != (proto.SandboxWork{Files: 1, Commits: 4}) {
		t.Fatalf("a clone that isn't a project: %+v", got)
	}
	w.git(w.there+"/other", "push", "-q", "origin", "HEAD:refs/heads/pushed")
	w.git(repo, "branch", "-q", "-D", "pushed")
	w.git(tree, "push", "-q", "origin", "HEAD:refs/heads/fix")
	w.git(repo, "stash", "drop", "-q")
	if got := count(); got != (proto.SandboxWork{Files: 1}) {
		t.Fatalf("after a push: %+v", got)
	}
}

func TestUnpushedWorkCountsACommitOnlyATagHoldsButNotAClonedTags(t *testing.T) {
	w, s, _ := setup(t)
	remote := w.here + "/remote.git"
	w.git(w.here, "clone", "-q", "--bare", w.project, remote)
	w.git(w.project, "remote", "add", "origin", remote)
	theirs := w.here + "/theirs"
	w.git(w.here, "clone", "-q", remote, theirs)
	w.git(theirs, "commit", "-q", "--allow-empty", "-m", "release")
	w.git(theirs, "tag", "v1")
	w.git(theirs, "push", "-q", "origin", "v1")
	run(t, s)
	startAll(t, w, s, "r1")
	sb, _ := s.Get("r1")
	w.git(sb.Tree, "rev-parse", "v1")
	for _, want := range []int{0, 1} {
		work, _, err := s.unpushed(context.Background(), machineOf(s, "r1"))
		if err != nil || *work != (proto.SandboxWork{Commits: want}) {
			t.Fatalf("work %+v, %v, want %d commits", work, err, want)
		}
		side := w.there + "/side"
		w.git(sb.Tree, "worktree", "add", "-q", "--detach", side)
		w.git(side, "commit", "-q", "--allow-empty", "-m", "mine")
		w.git(side, "tag", "-f", "mine")
		w.git(sb.Tree, "worktree", "remove", side)
	}
}

func TestUnpushedWorkCountsNewFilesInARepositoryThatHidesThem(t *testing.T) {
	w, s, repo := started(t, time.Minute)
	w.git(repo, "config", "status.showUntrackedFiles", "no")
	write(t, repo+"/new.txt", "x", 0o644)
	sb := s.find("r1")
	sb.Place = repo
	work, each, err := s.unpushed(context.Background(), machineOf(s, "r1"))
	if want := (proto.SandboxWork{Files: 1}); err != nil || *work != want || *each["r1"] != want {
		t.Fatalf("work %+v, its own %+v, %v", work, each["r1"], err)
	}
}

func TestUnpushedWorkIsUnknownWhenAFolderCantBeRead(t *testing.T) {
	w, s, repo := started(t, time.Minute)
	shut := w.there + "/shut"
	w.git(w.there, "clone", "-q", repo, shut+"/repo")
	w.git(shut+"/repo", "commit", "-q", "--allow-empty", "-m", "two")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shut, 0o755) })
	if work, _, err := s.unpushed(context.Background(), machineOf(s, "r1")); err == nil {
		t.Fatalf("counted %+v", work)
	}
}

func TestCommitsCopiedFromAProjectWithNoRemoteAreNotUnpushed(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	if err := s.Start("r1", w.spec("claude"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	sb, _ := s.Get("r1")
	w.repos = []string{sb.Tree}
	for _, want := range []int{0, 1} {
		work, _, err := s.unpushed(context.Background(), machineOf(s, "r1"))
		if err != nil || *work != (proto.SandboxWork{Commits: want}) {
			t.Fatalf("work %+v, %v, want %d commits", work, err, want)
		}
		w.git(sb.Tree, "commit", "-q", "--allow-empty", "-m", "two")
	}
}

func TestUnpushedWorkCountsBareRepositoriesAndSubmodules(t *testing.T) {
	w, s, repo := started(t, time.Minute)
	count := func() proto.SandboxWork {
		t.Helper()
		work, _, err := s.unpushed(context.Background(), machineOf(s, "r1"))
		if err != nil {
			t.Fatal(err)
		}
		return *work
	}
	w.git(repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", w.here+"/remote.git", "lib")
	w.git(repo, "commit", "-qm", "lib")
	w.git(repo, "push", "-q", "origin", "HEAD")
	if got := count(); got != (proto.SandboxWork{}) {
		t.Fatalf("a pushed submodule: %+v", got)
	}
	w.git(repo+"/lib", "commit", "-q", "--allow-empty", "-m", "two")
	w.git(repo, "commit", "-qam", "bump")
	w.git(repo, "push", "-q", "origin", "HEAD")
	if got := count(); got != (proto.SandboxWork{Commits: 1}) {
		t.Fatalf("a submodule's own commit: %+v", got)
	}
	w.git(repo+"/lib", "push", "-q", "origin", "HEAD:refs/heads/lib")
	bare := w.there + "/bare.git"
	w.git(w.there, "clone", "-q", "--bare", w.here+"/remote.git", bare)
	w.git(bare, "remote", "rm", "origin")
	w.git(bare, "worktree", "add", "-q", "-b", "side", w.there+"/side")
	write(t, w.there+"/side/new.txt", "x", 0o644)
	if got := count(); got.Files != 1 || got.Commits == 0 {
		t.Fatalf("a bare repository with a worktree: %+v", got)
	}
}
