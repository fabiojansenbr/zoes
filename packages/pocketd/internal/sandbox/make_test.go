//go:build unix

package sandbox

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	"pocketd/internal/proto"
)

var (
	l4      = instabox.Spec{Kind: instabox.Kind{GPU: "l4", Count: 2}}
	rtx4090 = instabox.Spec{Kind: instabox.Kind{GPU: "rtx4090", Count: 1}}
	mac     = instabox.Spec{Kind: instabox.Kind{OS: instabox.MacOS}, Size: instabox.Size{VCPUs: 12, MemMiB: 24576}}
	plain   = instabox.Spec{Size: instabox.Size{VCPUs: 4, MemMiB: 8192}}
)

func made(t *testing.T, s *Service, spec instabox.Spec) string {
	t.Helper()
	m, err := s.Make(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

func (s *Service) shown(id string) proto.SandboxMachine {
	all := s.MachineList().Machines
	if i := slices.IndexFunc(all, func(m proto.SandboxMachine) bool { return m.ID == id }); i >= 0 {
		return all[i]
	}
	return proto.SandboxMachine{}
}

func TestAMachineMadeByHandHasItsKindsSeatsAndPriceAndIsThereWithoutASession(t *testing.T) {
	_, s, db := setup(t)
	id := made(t, s, l4)
	got := s.shown(id)
	got.ID, got.HostID, got.Hourly, got.Work = "", "", float64(int(got.Hourly*1000+0.5))/1000, nil
	want := proto.SandboxMachine{Name: "zoes-1", GPU: "l4", GPUs: 2, VCPUs: 22, MemMiB: 73728, Hourly: 1.53, Seats: 8, Stays: true}
	if got != want {
		t.Fatalf("machine = %+v", got)
	}
	again, err := Open(db, s.Machines, s.API, ".zoes", s.Env)
	if err != nil {
		t.Fatal(err)
	}
	run(t, again)
	if again.shown(id).Seats != 8 {
		t.Fatal("a restart forgot it")
	}
}

func TestAutomaticNeverPicksAGPUMachineAMacOrWindows(t *testing.T) {
	w, s, _ := setup(t)
	made(t, s, l4)
	made(t, s, mac)
	made(t, s, instabox.Spec{Kind: instabox.Kind{OS: instabox.Windows}, Size: instabox.Size{VCPUs: 4, MemMiB: 8192}})
	if next := s.MachineList().Next; next != (proto.SandboxNext{Action: proto.SandboxMake, Name: "zoes-4"}) {
		t.Fatalf("next = %+v", next)
	}
	run(t, s)
	startAll(t, w, s, "r1")
	if m := machineOf(s, "r1"); m.Name != "zoes-4" || m.Kind != (instabox.Kind{}) || m.Asked {
		t.Fatalf("it went to %+v", m)
	}
}

func TestASessionGoesToTheMachineItNamesOrNowhere(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	id := made(t, s, l4)
	if err := s.Start("r1", w.named("r1"), id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the session", func() bool { return state(s, "r1") == proto.SandboxStarted })
	if machineOf(s, "r1").ID != id {
		t.Fatalf("it went to %+v", machineOf(s, "r1"))
	}
	if err := s.Start("r2", w.named("r2"), "zoes-9"); !errors.Is(err, errMachineGone) {
		t.Fatalf("one that isn't there: %v", err)
	}
	w.mu.Lock()
	w.working[machineOf(s, "r1").Host] = 8
	w.mu.Unlock()
	if err := s.Start("r3", w.named("r3"), id); !errors.Is(err, errMachineFull) || w.srv.Count() != 1 {
		t.Fatalf("a full one: %v, %d machines", err, w.srv.Count())
	}
}

func TestAMachineMadeByHandOutlivesItsLastSessionAndIsDeletedByHand(t *testing.T) {
	w, s, _ := setup(t)
	run(t, s)
	id := made(t, s, plain)
	startAll(t, w, s, "r1")
	if machineOf(s, "r1").ID != id {
		t.Fatal("automatic passed over a plain one with room")
	}
	if err := s.DeleteMachine(id); !errors.Is(err, errHasSessions) {
		t.Fatalf("with a session on it: %v", err)
	}
	if err := s.Delete(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	if s.shown(id).Name == "" || w.srv.Count() != 1 {
		t.Fatal("it went with its last session")
	}
	if err := s.DeleteMachine(id); err != nil || w.srv.Count() != 0 || len(s.MachineList().Machines) != 0 {
		t.Fatalf("deleted by hand: %v, %d left", err, w.srv.Count())
	}
}

func TestAMachineNobodyHasFreeIsRefusedAndLeavesNothingUnlessItWaits(t *testing.T) {
	w, s, _ := setup(t)
	w.srv.Busy(true)
	if _, err := s.Make(context.Background(), l4); !instabox.NoCapacity(err) || len(s.MachineList().Machines) != 0 {
		t.Fatalf("err = %v, machines %+v", err, s.MachineList().Machines)
	}
	wait := l4
	wait.Wait = true
	made(t, s, wait)
	if w.srv.Count() != 1 {
		t.Fatal("nothing waits in line")
	}
}

func TestAFreeAccountMakesOneMachineByHand(t *testing.T) {
	w, s, _ := setup(t)
	w.srv.Tier = "free"
	s.free = true
	if _, err := s.Make(context.Background(), l4); err == nil || len(s.MachineList().Machines) != 0 {
		t.Fatalf("a GPU: %v", err)
	}
	made(t, s, plain)
	if _, err := s.Make(context.Background(), plain); !errors.Is(err, errOneMachine) {
		t.Fatalf("a second: %v", err)
	}
}

func TestAMachineWhoseAnswerWasLostIsFoundAgainAndNeverMadeTwice(t *testing.T) {
	w, s, _ := setup(t)
	w.srv.LoseAnswers(true)
	id := made(t, s, l4)
	if m := s.shown(id); !m.Starting || m.HostID != "" {
		t.Fatalf("machine = %+v", m)
	}
	w.srv.LoseAnswers(false)
	s.look(context.Background(), time.Now())
	if s.shown(id).HostID == "" || w.srv.Count() != 1 {
		t.Fatalf("machine = %+v, %d made", s.shown(id), w.srv.Count())
	}
}

// idleOn makes the started machine of the kind of spec, first up that long ago.
func idleOn(t *testing.T, idle, up time.Duration, spec instabox.Spec) (*world, *Service, string) {
	t.Helper()
	w, s, repo := started(t, idle)
	s.machines[0].Kind, s.machines[0].Asked, s.machines[0].Up = spec.Kind, true, time.Now().Add(-up)
	return w, s, repo
}

func TestAGPUMachineIsPausedOnlyOnceItsGPURests(t *testing.T) {
	w, s, _ := idleOn(t, PauseAfter+time.Second, time.Hour, l4)
	smi := w.there + "/bin/nvidia-smi"
	write(t, smi, "#!/bin/sh\necho 0\necho 87\n", 0o755)
	s.look(context.Background(), time.Now())
	if w.hosts[0].Link.State != hosts.StateOnline || time.Since(machineOf(s, "r1").Used) > time.Minute {
		t.Fatalf("paused under its training: %+v", machineOf(s, "r1"))
	}
	write(t, smi, "#!/bin/sh\necho 0\necho 0\n", 0o755)
	s.look(context.Background(), time.Now().Add(PauseAfter))
	if w.hosts[0].Link.State != hosts.StateAsleep || !slices.Equal(w.stopped, []bool{false}) {
		t.Fatalf("link %s, stops %v", w.hosts[0].Link.State, w.stopped)
	}
}

func TestAGPUMachineInstaboxCantPauseIsStopped(t *testing.T) {
	w, s, _ := idleOn(t, PauseAfter+time.Second, time.Hour, rtx4090)
	s.look(context.Background(), time.Now())
	if w.hosts[0].Link.State != hosts.StateAsleep || !slices.Equal(w.stopped, []bool{true}) {
		t.Fatalf("link %s, stops %v", w.hosts[0].Link.State, w.stopped)
	}
}

func TestAMacRunsForWhatIsPaidThenGoesOnceIdleButKeepsUnpushedWork(t *testing.T) {
	for name, c := range map[string]struct {
		idle, up time.Duration
		dirty    bool
		count    int
		kept     bool
	}{
		"idle for minutes":   {PauseAfter + time.Second, 30 * time.Hour, false, 1, false},
		"idle but paid for":  {DeleteAfter + time.Second, 23 * time.Hour, false, 1, false},
		"idle, no more paid": {DeleteAfter + time.Second, 25 * time.Hour, false, 0, false},
		"with unpushed work": {DeleteAfter + time.Second, 25 * time.Hour, true, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			w, s, repo := idleOn(t, c.idle, c.up, mac)
			if c.dirty {
				write(t, repo+"/new.txt", "x", 0o644)
			}
			s.look(context.Background(), time.Now())
			if w.srv.Count() != c.count || len(w.stopped) != 0 || machineOf(s, "r1").Kept != c.kept {
				t.Fatalf("%d machines, stops %v, kept %v", w.srv.Count(), w.stopped, machineOf(s, "r1").Kept)
			}
		})
	}
}

func TestAMachineInLineIsNotIdleAndSaysWhyItWent(t *testing.T) {
	wait := l4
	wait.Wait = true
	w, s, _ := setup(t)
	w.srv.Busy(true)
	id := made(t, s, wait)
	w.mu.Lock()
	w.hosts[0].Link = hosts.Link{State: hosts.StateWaking, Queue: 2}
	w.mu.Unlock()
	s.machines[0].Used = time.Now().Add(-2 * DeleteAfter)
	s.look(context.Background(), time.Now())
	if m := s.shown(id); m.Queue != 2 || !m.Starting || len(w.stopped) != 0 {
		t.Fatalf("machine = %+v", m)
	}
	sb := &Sandbox{ID: "r1", State: proto.SandboxFailed, Spec: w.spec("claude"), Machine: s.machines[0].ID, Chosen: true}
	s.all = append(s.all, sb)
	w.srv.Forget(w.hosts[0].Sandbox.ID)
	w.linkOf(w.hosts[0].ID, hosts.StateFailed)
	w.mu.Lock()
	w.hosts[0].Link.Queue = 0
	w.mu.Unlock()
	s.look(context.Background(), time.Now())
	if got, _ := s.Get("r1"); got.State != proto.SandboxDeleted || got.Reason != "Nothing came free in time, so its wait in line ended" {
		t.Fatalf("session = %+v", got)
	}
}

func TestANameThatComesBackIsNotTheMachineThatWasPicked(t *testing.T) {
	w, s, _ := setup(t)
	gone := made(t, s, plain)
	if err := s.DeleteMachine(gone); err != nil {
		t.Fatal(err)
	}
	if again := made(t, s, plain); s.shown(again).Name != "zoes-1" {
		t.Fatalf("machine = %+v", s.shown(again))
	}
	if err := s.Start("r1", w.named("r1"), gone); !errors.Is(err, errMachineGone) {
		t.Fatalf("a session for the old one: %v", err)
	}
	if err := s.DeleteMachine(gone); !errors.Is(err, errMachineGone) || w.srv.Count() != 1 {
		t.Fatalf("a delete of the old one: %v, %d left", err, w.srv.Count())
	}
}

func TestLeavingTheLineKeepsAMachineThatRanAndDropsOneNeverMade(t *testing.T) {
	w, s, _ := setup(t)
	id := made(t, s, l4)
	if err := s.LeaveLine(context.Background(), id); err != nil || s.shown(id).ID == "" || w.srv.Count() != 1 {
		t.Fatalf("one that ran: %v, %+v", err, s.shown(id))
	}
	w.fresh = true
	s.all = append(s.all, &Sandbox{ID: "r1", State: proto.SandboxFailed, Machine: id})
	if err := s.LeaveLine(context.Background(), id); !errors.Is(err, errHasSessions) || w.left != 1 {
		t.Fatalf("with a session: %v, left %d times", err, w.left)
	}
	s.all = nil
	if err := s.LeaveLine(context.Background(), id); err != nil || s.shown(id).ID != "" {
		t.Fatalf("one never made: %v, %+v", err, s.shown(id))
	}
}

func TestAStartInLineOutwaitsTheTimeAMachineHasToComeUp(t *testing.T) {
	defer func(d time.Duration) { upWithin = d }(upWithin)
	upWithin = 30 * time.Millisecond
	w, s, _ := setup(t)
	made(t, s, l4)
	host := w.hosts[0].ID
	w.mu.Lock()
	w.hosts[0].Link = hosts.Link{State: hosts.StateWaking, Queue: 2}
	w.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- s.online(context.Background(), host, false, nil) }()
	select {
	case err := <-done:
		t.Fatalf("it gave up in line: %v", err)
	case <-time.After(5 * upWithin):
	}
	w.mu.Lock()
	w.hosts[0].Link.Queue = 0
	w.mu.Unlock()
	if err := <-done; err == nil {
		t.Fatal("out of line, it waited for ever")
	}
}

func TestAMacWhoseWorkCouldNotBeReadIsLookedAtAgainAnHourLater(t *testing.T) {
	w, s, _ := idleOn(t, DeleteAfter+time.Second, 25*time.Hour, mac)
	repos := w.repos
	w.repos = []string{w.there + "/nowhere"}
	now := time.Now()
	s.look(context.Background(), now)
	if m := machineOf(s, "r1"); !m.Kept || m.Work != nil || w.srv.Count() != 1 {
		t.Fatalf("machine = %+v", m)
	}
	w.repos = repos
	s.look(context.Background(), now.Add(time.Minute))
	if w.srv.Count() != 1 {
		t.Fatal("looked at again within the hour")
	}
	s.look(context.Background(), now.Add(rouseWithin))
	if w.srv.Count() != 0 {
		t.Fatalf("still billed: %+v", machineOf(s, "r1"))
	}
}

func TestAMacThatNeverConnectsGoesOnceItsPaidHoursAreOver(t *testing.T) {
	w, s, _ := setup(t)
	made(t, s, mac)
	w.link(hosts.StateRetrying)
	now := time.Now()
	s.look(context.Background(), now.Add(macPaidFor-time.Minute))
	if w.srv.Count() != 1 {
		t.Fatal("deleted while it is paid for")
	}
	s.look(context.Background(), now.Add(macPaidFor+time.Minute))
	if w.srv.Count() != 0 {
		t.Fatal("still billed")
	}
}

func TestAMachineInLineForALastLookIsAsIdleAsItWas(t *testing.T) {
	w, s, _ := idleOn(t, DeleteAfter+time.Second, 30*time.Hour, rtx4090)
	w.link(hosts.StateAsleep)
	now := time.Now()
	s.look(context.Background(), now)
	if w.roused != 1 {
		t.Fatal("not woken for a look")
	}
	w.mu.Lock()
	w.hosts[0].Link = hosts.Link{State: hosts.StateWaking, Queue: 3}
	w.mu.Unlock()
	s.look(context.Background(), now.Add(5*time.Minute))
	w.mu.Lock()
	w.hosts[0].Link = hosts.Link{State: hosts.StateOnline}
	w.mu.Unlock()
	s.look(context.Background(), now.Add(6*time.Minute))
	if w.srv.Count() != 0 {
		t.Fatalf("its 12 hours began again: %+v", machineOf(s, "r1"))
	}
}

// noSession is idleOn without the session: what is on the machine came another way, as from an agent sent there.
func noSession(t *testing.T, idle time.Duration, spec instabox.Spec) (*world, *Service, string) {
	t.Helper()
	w, s, repo := idleOn(t, idle, 25*time.Hour, spec)
	s.machines[0].Ran, s.all = false, nil
	return w, s, repo
}

func TestAMachineMadeByHandIsLookedAtLikeAnyOtherWithNoSessionOnIt(t *testing.T) {
	w, s, _ := noSession(t, PauseAfter+time.Second, l4)
	write(t, w.there+"/bin/nvidia-smi", "#!/bin/sh\necho 87\n", 0o755)
	s.look(context.Background(), time.Now())
	if len(w.stopped) != 0 {
		t.Fatal("paused under its training")
	}
	w, s, repo := noSession(t, DeleteAfter+time.Second, mac)
	write(t, repo+"/new.txt", "x", 0o644)
	s.look(context.Background(), time.Now())
	m := s.MachineList().Machines
	if w.srv.Count() != 1 || !m[0].Kept || m[0].Work == nil || *m[0].Work != (proto.SandboxWork{Files: 1}) {
		t.Fatalf("%d machines, %+v", w.srv.Count(), m)
	}
}

func TestAMachineSaysWhatDeletingItLosesOnceLookedAt(t *testing.T) {
	_, s, repo := noSession(t, 0, plain)
	id := s.machines[0].ID
	write(t, repo+"/new.txt", "x", 0o644)
	if w := s.shown(id).Work; w != nil {
		t.Fatalf("before a look: %+v", w)
	}
	if err := s.CheckMachine(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if w := s.shown(id).Work; w == nil || *w != (proto.SandboxWork{Files: 1}) {
		t.Fatalf("work = %+v", w)
	}
	if w := s.shown(made(t, s, l4)).Work; w == nil || *w != (proto.SandboxWork{}) {
		t.Fatalf("one nobody has been on: %+v", w)
	}
}
