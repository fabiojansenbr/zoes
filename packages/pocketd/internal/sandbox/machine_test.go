//go:build unix

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/proto"
	"pocketd/internal/sysstat"
)

func TestTheNextSessionGoesToTheLeastBusyMachineWithRoom(t *testing.T) {
	up := func(name string, taken, seats int) stand {
		return stand{id: name, name: name, plain: true, state: hosts.StateOnline, taken: taken, seats: seats}
	}
	asleep := func(name string, ago time.Duration) stand {
		return stand{id: name, name: name, plain: true, state: hosts.StateAsleep, seats: 8, used: time.Now().Add(-ago)}
	}
	with := func(s stand, f func(*stand)) stand { f(&s); return s }
	for name, c := range map[string]struct {
		all    []stand
		free   bool
		action proto.SandboxAction
		name   string
	}{
		"none yet":                 {nil, false, proto.SandboxMake, ""},
		"none yet, free":           {nil, true, proto.SandboxMake, ""},
		"by share of seats":        {[]stand{up("a", 2, 4), up("b", 3, 16)}, false, proto.SandboxJoin, "b"},
		"the first of two alike":   {[]stand{up("a", 1, 8), up("b", 1, 8)}, false, proto.SandboxJoin, "a"},
		"the last seat":            {[]stand{up("a", 7, 8)}, true, proto.SandboxJoin, "a"},
		"all seats taken":          {[]stand{up("a", 8, 8)}, false, proto.SandboxMake, ""},
		"all seats taken, free":    {[]stand{up("a", 8, 8)}, true, proto.SandboxFull, "a"},
		"short of memory":          {[]stand{with(up("a", 0, 8), func(s *stand) { s.tight = true })}, false, proto.SandboxMake, ""},
		"out of reach":             {[]stand{with(up("a", 0, 8), func(s *stand) { s.state = hosts.StateFailed })}, false, proto.SandboxMake, ""},
		"up before paused":         {[]stand{asleep("a", 0), up("b", 7, 8)}, false, proto.SandboxJoin, "b"},
		"a GPU or a Mac beside it": {[]stand{with(up("a", 0, 8), func(s *stand) { s.plain = false })}, false, proto.SandboxMake, ""},
		"the paused one used last": {[]stand{asleep("a", time.Hour), asleep("b", time.Minute)}, false, proto.SandboxWake, "b"},
	} {
		if action, at := pick(c.all, c.free); action != c.action || at.name != c.name {
			t.Errorf("%s: %s %q, want %s %q", name, action, at.name, c.action, c.name)
		}
	}
}

func TestAMachineIsTightPastItsMemoryOrDisk(t *testing.T) {
	stats := func(used, cache, disk uint64) sysstat.Stats {
		return sysstat.Stats{Mem: sysstat.Mem{Total: 100, Parts: []sysstat.Part{{Bytes: used}, {Bytes: cache, Cache: true}}},
			Disk: sysstat.Disk{Volumes: []sysstat.Volume{{Mount: "/", Used: disk, Total: 10 << 30}}}}
	}
	for _, c := range []struct {
		used, cache, disk uint64
		want              bool
	}{{80, 19, 7 << 30, false}, {81, 0, 0, true}, {0, 0, 7<<30 + 1, true}} {
		if got := tight(stats(c.used, c.cache, c.disk)); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// named is a spec whose worktree is called name.
func (w *world) named(name string) proto.LaunchSpec {
	spec := w.spec("claude")
	spec.Checkout.New = &proto.NewWorktree{Name: name, Base: "main"}
	return spec
}

func startAll(t *testing.T, w *world, s *Service, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := s.Start(id, w.named(id), ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		eventually(t, "session "+id, func() bool {
			if sb, _ := s.Get(id); sb.State == proto.SandboxFailed {
				t.Fatalf("%s failed: %s", id, sb.Reason)
			}
			return state(s, id) == proto.SandboxStarted
		})
	}
}

func TestSessionsStartedTogetherShareTheMachineStillBeingMade(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2", "r3")
	if w.srv.Count() != 1 || machineOf(s, "r1").ID != machineOf(s, "r3").ID || w.hosts[0].Name != "zoes-1" {
		t.Fatalf("%d machines made, hosts %+v", w.srv.Count(), w.List())
	}
	list := s.MachineList()
	if len(list.Machines) != 1 || list.Machines[0].Working != 3 || list.Machines[0].Seats != 8 || list.Next != (proto.SandboxNext{Action: proto.SandboxJoin, Name: "zoes-1"}) {
		t.Fatalf("machines = %+v", list)
	}
}

func TestAFullMachineMakesTheNextSessionASecondOneUnlessTheAccountIsFree(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	w.mu.Lock()
	w.working["h1"] = 8
	w.mu.Unlock()
	s.mu.Lock()
	s.free = true
	s.mu.Unlock()
	if err := s.Start("r2", w.named("r2"), ""); !errors.Is(err, ErrFull) || s.MachineList().Next.Action != proto.SandboxFull {
		t.Fatalf("a free account's second: %v", err)
	}
	s.mu.Lock()
	s.free = false
	s.mu.Unlock()
	startAll(t, w, s, "r2")
	if w.srv.Count() != 2 || machineOf(s, "r2").Name != "zoes-2" {
		t.Fatalf("%d machines, r2 on %+v", w.srv.Count(), machineOf(s, "r2"))
	}
}

func TestASessionWakesThePausedMachineItJoins(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	w.link(hosts.StateAsleep)
	if next := s.MachineList().Next; next != (proto.SandboxNext{Action: proto.SandboxWake, Name: "zoes-1"}) {
		t.Fatalf("next = %+v", next)
	}
	startAll(t, w, s, "r2")
	if w.srv.Count() != 1 || w.roused != 1 {
		t.Fatalf("%d machines, roused %d times", w.srv.Count(), w.roused)
	}
}

func TestClosingASessionTakesOnlyItsWorktreeUntilTheLast(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	first, _ := s.Get("r1")
	second, _ := s.Get("r2")
	write(t, second.Place+"/new.txt", "x", 0o644)
	w.teardowns = 1
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first.Place); !os.IsNotExist(err) || len(w.closed) != 1 || w.closed[0] != first.Agent {
		t.Fatalf("%s is left, closed %q", first.Place, w.closed)
	}
	if b, _ := os.ReadFile(second.Place + "/new.txt"); string(b) != "x" || w.srv.Count() != 1 || state(s, "r2") != proto.SandboxStarted {
		t.Fatal("the other session lost its machine or its work")
	}
	if err := deleteSession(s, "r2"); err != nil {
		t.Fatal(err)
	}
	if w.srv.Count() != 0 || len(w.List()) != 0 || len(s.MachineList().Machines) != 0 {
		t.Fatalf("left %+v", w.List())
	}
}

func TestClosingASessionOnAPausedMachineWakesItFirst(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	place := machinePlace(s, "r1")
	w.link(hosts.StateAsleep)
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(place); !os.IsNotExist(err) || w.roused != 1 {
		t.Fatalf("roused %d times, %s: %v", w.roused, place, err)
	}
}

func machinePlace(s *Service, id string) string { sb, _ := s.Get(id); return sb.Place }

func TestAWorktreeTwoSessionsWorkInStaysWhileOneDoes(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	place := machinePlace(s, "r2")
	if err := s.change("r1", func(sb *Sandbox) { sb.Place = place }); err != nil {
		t.Fatal(err)
	}
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(place); err != nil {
		t.Fatal(err)
	}
}

func TestClosingASessionDeletesItsWorktreeWhereverItsAgentWent(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2", "r3")
	for id, to := range map[string]string{"r1": machinePlace(s, "r1") + "/packages", "r2": w.there + "/code/app"} {
		sb, _ := s.Get(id)
		w.mu.Lock()
		w.agents[sb.Agent] = to
		w.mu.Unlock()
		if err := deleteSession(s, id); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(sb.Place); !os.IsNotExist(err) {
			t.Fatalf("%s is left: %v", sb.Place, err)
		}
	}
}

func TestALaunchThatFailedHalfwayLeavesNoWorktreeAndTakesNoOtherOne(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	tree := w.there + "/trees/"
	fail := func(id string, spec proto.LaunchSpec) {
		t.Helper()
		if err := s.Start(id, spec, ""); err != nil {
			t.Fatal(err)
		}
		eventually(t, "failure", func() bool { return state(s, id) == proto.SandboxFailed })
	}
	w.mu.Lock()
	w.halfway = 1
	w.mu.Unlock()
	fail("r2", w.named("r2"))
	if _, err := os.Stat(tree + "r2"); !os.IsNotExist(err) {
		t.Fatalf("its worktree is left: %v", err)
	}
	if err := s.Retry("r2"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "retry", func() bool { return state(s, "r2") == proto.SandboxStarted })
	sb, _ := s.Get("r1")
	w.git(sb.Tree, "worktree", "add", "-q", "-b", "mine", tree+"mine")
	w.mu.Lock()
	w.refusals = 1
	w.mu.Unlock()
	fail("r3", w.named("mine"))
	if _, err := os.Stat(tree + "mine"); err != nil {
		t.Fatalf("a worktree of that name from before went: %v", err)
	}
}

func TestSessionsOnAMachineThatIsBrokenCloseAndTakeItWithThem(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	w.link(hosts.StateFailed)
	w.broken = hosts.FailTimedOut
	if err := deleteSession(s, "r1"); err == nil || state(s, "r1") != proto.SandboxStarted {
		t.Fatalf("closed while this computer may be offline: %v", err)
	}
	w.broken = hosts.FailOther
	for _, id := range []string{"r1", "r2"} {
		if err := deleteSession(s, id); err != nil {
			t.Fatal(err)
		}
	}
	if w.srv.Count() != 0 || len(s.MachineList().Machines) != 0 {
		t.Fatalf("left %+v", w.List())
	}
}

func TestClosingALaunchWhoseAnswerNeverCameEndsTheSessionItMade(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	sb, _ := s.Get("r1")
	if err := s.change("r1", func(sb *Sandbox) {
		sb.State, sb.Step, sb.Agent, sb.Place, sb.Unheard = proto.SandboxFailed, proto.SandboxLaunching, "", "", true
	}); err != nil {
		t.Fatal(err)
	}
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sb.Place); !os.IsNotExist(err) || len(w.closed) != 1 || w.closed[0] != sb.Agent {
		t.Fatalf("closed %q, %s: %v", w.closed, sb.Place, err)
	}
}

func TestACheckOfAMachineOutOfReachKnowsNothing(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	for _, c := range []struct {
		link  hosts.LinkState
		knows bool
	}{{hosts.StateOnline, true}, {hosts.StateAsleep, true}, {hosts.StateRetrying, false}, {hosts.StateFailed, false}} {
		w.link(c.link)
		got, err := s.Check(t.Context(), "r1")
		if err != nil || (got.Work != nil) != c.knows {
			t.Fatalf("%s: %+v, %v", c.link, got.Work, err)
		}
	}
}

func TestAWorktreeAnAgentOpenedByHandWorksInStays(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	place := machinePlace(s, "r1")
	w.mu.Lock()
	w.agents[hosts.Tag("h1", "byhand")] = place + "/src"
	w.mu.Unlock()
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(place); err != nil {
		t.Fatal(err)
	}
}

func TestAWorktreeStaysForASessionStillStartingOnItsBranch(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	place := machinePlace(s, "r1")
	s.mu.Lock()
	next := *s.find("r2")
	next.State, next.Step, next.Agent, next.Place = proto.SandboxStarting, proto.SandboxLaunching, "", ""
	next.Spec.Checkout.New = &proto.NewWorktree{Branch: "r1"}
	*s.find("r2") = next
	s.closing["r2"] = true // keeps its start from going on
	s.mu.Unlock()
	first, _ := s.Get("r1")
	if err := s.leave(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(place); err != nil {
		t.Fatal(err)
	}
}

func TestClosingEverySessionAtOnceLeavesNoMachine(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2", "r3")
	done := make(chan error)
	for _, id := range []string{"r1", "r2", "r3"} {
		go func() { done <- deleteSession(s, id) }()
	}
	for range 3 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if w.srv.Count() != 0 || len(s.List().Sandboxes) != 0 || len(s.MachineList().Machines) != 0 {
		t.Fatalf("left %+v on %+v", s.List(), s.MachineList())
	}
}

func TestDeletingTheSessionThatMadeAMachineLeavesItToTheOtherWaitingForIt(t *testing.T) {
	w, s, _ := setup(t)
	w.making = make(chan struct{})
	run(t, s)
	for _, id := range []string{"r1", "r2"} {
		if err := s.Start(id, w.named(id), ""); err != nil {
			t.Fatal(err)
		}
	}
	<-w.making
	if at := s.MachineList().Machines; len(at) != 1 || at[0].Working != 2 {
		t.Fatalf("two starting sessions hold %+v", at)
	}
	if err := deleteSession(s, "r1"); err != nil {
		t.Fatal(err)
	}
	go func() {
		for range w.making {
			w.making <- struct{}{}
		}
	}()
	w.making <- struct{}{}
	eventually(t, "the other session", func() bool { return state(s, "r2") == proto.SandboxStarted })
	if w.srv.Count() != 1 {
		t.Fatalf("%d machines", w.srv.Count())
	}
}

func TestEachSessionIsToldWhatItAloneHolds(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	write(t, machinePlace(s, "r2")+"/new.txt", "x", 0o644)
	w.git(machinePlace(s, "r2"), "commit", "-q", "--allow-empty", "-m", "two")
	for id, want := range map[string]proto.SandboxWork{"r1": {}, "r2": {Files: 1, Commits: 1}} {
		if sb, err := s.Check(context.Background(), id); err != nil || sb.Work == nil || *sb.Work != want {
			t.Fatalf("%s holds %+v, %v", id, sb.Work, err)
		}
	}
	if err := deleteSession(s, "r2"); err != nil {
		t.Fatal(err)
	}
	w.git(w.there, "init", "-q", "-b", "main", w.there+"/side")
	w.git(w.there+"/side", "commit", "-q", "--allow-empty", "-m", "mine")
	if sb, err := s.Check(context.Background(), "r1"); err != nil || *sb.Work != (proto.SandboxWork{Commits: 1}) {
		t.Fatalf("the last session is told %+v of the machine, %v", sb.Work, err)
	}
}

func TestATwelveHourIdleMachineIsKeptForTheSessionWithWorkAndSaysSoThere(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1", "r2")
	write(t, machinePlace(s, "r2")+"/new.txt", "x", 0o644)
	w.idle, w.uptime = DeleteAfter+time.Minute, 2*DeleteAfter
	s.look(context.Background(), time.Now().Add(DeleteAfter+time.Minute))
	kept := map[string]bool{}
	for _, sb := range s.List().Sandboxes {
		kept[sb.RequestID] = sb.Kept
	}
	if w.srv.Count() != 1 || kept["r1"] || !kept["r2"] || w.List()[0].Link.State != hosts.StateAsleep {
		t.Fatalf("kept %v, hosts %+v", kept, w.List())
	}
}

func TestASessionThatFailedToStartDoesNotPauseOrDeleteTheOthersMachine(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	w.mu.Lock()
	w.refusals = 1
	w.mu.Unlock()
	if err := s.Start("r2", w.named("r2"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failure", func() bool { return state(s, "r2") == proto.SandboxFailed })
	for _, after := range []time.Duration{PauseAfter, DeleteAfter} {
		w.mu.Lock()
		w.used = time.Now().Add(after)
		w.mu.Unlock()
		s.look(context.Background(), time.Now().Add(after+time.Second))
	}
	if w.List()[0].Link.State != hosts.StateOnline || state(s, "r1") != proto.SandboxStarted {
		t.Fatalf("hosts %+v", w.List())
	}
}

func TestSignInsReachEveryConnectedMachineAndLeaveWithTheirSignOut(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	read := func(path string) string { b, _ := os.ReadFile(w.there + "/" + path); return string(b) }
	if err := s.setSignIn("github_token = ?", "github_pat_two"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new token", func() bool { return strings.Contains(read(".config/gh/hosts.yml"), "github_pat_two") })
	eventually(t, "the end of the send", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.sending) == 0 })
	os.Remove(w.there + "/.git-credentials")
	w.link(hosts.StateRetrying)
	eventually(t, "the drop", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.sent) == 0 })
	w.link(hosts.StateOnline)
	eventually(t, "the token again", func() bool { return strings.Contains(read(".git-credentials"), "github_pat_two") })
	for _, provider := range []string{"claude", "github"} {
		if err := s.SignOut(provider); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the sign-out", func() bool {
		return read(".zoes/claude.token")+read(".config/gh/hosts.yml")+read(".git-credentials") == ""
	})
}

func TestSendingTheSignInsLeavesAMachinesOwnGitHubLoginAloneWhenThereIsNone(t *testing.T) {
	w, s, _ := setup(t)
	s.Store.set("github_token = ''")
	run(t, s)
	write(t, w.there+"/.config/gh/hosts.yml", "mine", 0o600)
	startAll(t, w, s, "r1")
	if b, _ := os.ReadFile(w.there + "/.config/gh/hosts.yml"); string(b) != "mine" {
		t.Fatalf("hosts.yml = %q", b)
	}
}

func TestReadingLoadAndSendingSignInsKeepNoMachineAwake(t *testing.T) {
	w, s, _ := started(t, PauseAfter+time.Second)
	run(t, s)
	eventually(t, "the sign-ins", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.sent["m1"] != "" })
	s.weighAll(context.Background())
	s.look(context.Background(), time.Now())
	if w.List()[0].Link.State != hosts.StateAsleep {
		t.Fatal("still running")
	}
}

func TestAStartThatCannotMakeAMachineTriesAnotherOnRetry(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	w.srv.Refuse("no_capacity")
	if err := s.Start("r1", w.named("r1"), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failure", func() bool { return state(s, "r1") == proto.SandboxFailed })
	if n := len(s.MachineList().Machines); n != 0 {
		t.Fatalf("%d machines nobody made", n)
	}
	w.srv.Refuse("")
	startAll(t, w, s, "r2")
	if err := s.Retry("r1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	if w.srv.Count() != 1 || machineOf(s, "r1").Name != "zoes-1" {
		t.Fatalf("%d machines, r1 on %+v", w.srv.Count(), machineOf(s, "r1"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.machines) != 1 {
		t.Fatalf("%d machine records: %s", len(s.machines), fmt.Sprint(s.machines))
	}
}

func TestTheLastSessionStaysOpenWhileAnAgentSentFromElsewhereWorksThere(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	startAll(t, w, s, "r1")
	sb, _ := s.Get("r1")
	refused := func(when string) {
		t.Helper()
		if err := deleteSession(s, "r1"); !errors.Is(err, errInUse) || w.srv.Count() != 1 || len(w.closed) != 0 || state(s, "r1") != proto.SandboxStarted {
			t.Fatalf("%s: %v, %d machines, closed %q", when, err, w.srv.Count(), w.closed)
		}
	}
	w.sent = []string{sb.Agent, "h1/sent"}
	refused("working")
	w.link(hosts.StateRetrying)
	refused("out of reach")
	w.link(hosts.StateOnline)
	w.sent = []string{""}
	refused("starting")
	if err := s.change("r1", func(sb *Sandbox) { sb.Agent = "" }); err != nil {
		t.Fatal(err)
	}
	refused("starting beside a session whose agent is unheard of")
	if err := s.change("r1", func(own *Sandbox) { own.Agent = sb.Agent }); err != nil {
		t.Fatal(err)
	}
	w.sent = []string{sb.Agent}
	if err := deleteSession(s, "r1"); err != nil || w.srv.Count() != 0 {
		t.Fatalf("%v, %d machines", err, w.srv.Count())
	}
}

func TestABrokenOrPausedMachineGoesWithItsLastSessionWhateverWasSentThere(t *testing.T) {
	for _, state := range []hosts.LinkState{hosts.StateFailed, hosts.StateAsleep} {
		w, s, _ := setup(t)
		run(t, s)
		startAll(t, w, s, "r1")
		w.sent = []string{"h1/sent"}
		w.link(state)
		if err := deleteSession(s, "r1"); err != nil || w.srv.Count() != 0 {
			t.Fatalf("%s: %v, %d machines", state, err, w.srv.Count())
		}
	}
}
