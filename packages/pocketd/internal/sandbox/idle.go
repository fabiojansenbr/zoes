package sandbox

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	"pocketd/internal/move"
	"pocketd/internal/ops"
	"pocketd/internal/proto"
	"pocketd/internal/sysstat"
)

const (
	// PauseAfter is how long a machine may sit idle before it is paused, and DeleteAfter before it is deleted.
	PauseAfter  = 10 * time.Minute
	DeleteAfter = 12 * time.Hour

	// macPaidFor is how long a Mac is billed for however soon it goes.
	macPaidFor = 24 * time.Hour

	lookEvery = 30 * time.Second
	// rouseWithin is how long a paused machine roused for a last look gets before another try.
	rouseWithin = time.Hour
	lookWithin  = 2 * time.Minute
	// unreachedLooks is how many looks in a row may find a machine unreachable before it is paused.
	unreachedLooks = 60
)

// scanWithin bounds reading a machine's repositories, and leaves the look time to pause it when they take longer.
var scanWithin = time.Minute

type act int

const (
	leave act = iota
	// settle looks at what the machine holds, then pauses it, or deletes it when it has been idle long enough and
	// nothing would be lost.
	settle
	// rouse wakes a paused machine so settle can look at it: what was seen before the pause may be out of date.
	rouse
)

// next is what to do with a machine that has been idle for that long; kept is one settle has already spared.
func next(state hosts.LinkState, idle time.Duration, kept bool) act {
	switch {
	case state == hosts.StateOnline && idle >= PauseAfter:
		return settle
	case state == hosts.StateAsleep && idle >= DeleteAfter && !kept:
		return rouse
	}
	return leave
}

// look goes over every machine once, but those a session is starting on.
func (s *Service) look(ctx context.Context, now time.Time) {
	// Drops the monotonic reading, which stands still while this machine sleeps.
	now = now.Round(0)
	s.mu.Lock()
	var quiet []Machine
	for _, m := range s.machines {
		if !s.busy(m.ID) {
			quiet = append(quiet, *m)
		}
	}
	s.mu.Unlock()
	for _, m := range quiet {
		ctx, cancel := context.WithTimeout(ctx, lookWithin)
		logged("look", s.lookAt(ctx, m, now))
		cancel()
	}
	s.weighAll(ctx)
	s.sendAll(ctx)
}

// busy is whether a session is starting on the machine, or it is being deleted; s.mu is held.
func (s *Service) busy(id string) bool {
	return s.going[id] || slices.ContainsFunc(s.on(id), func(sb *Sandbox) bool { return sb.State == proto.SandboxStarting })
}

func (s *Service) weighAll(ctx context.Context) {
	s.mu.Lock()
	all := make([]Machine, len(s.machines))
	for i, m := range s.machines {
		all[i] = *m
	}
	s.mu.Unlock()
	for _, m := range all {
		if e, _ := s.entry(m.Host); e.Link.State != hosts.StateOnline {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, lookWithin)
		st, err := s.Machines.Stats(ctx, m.Host)
		cancel()
		logged("load", err)
		s.mu.Lock()
		if s.machine(m.ID) != nil {
			s.tight[m.ID] = err == nil && tight(st)
			s.tellMachines()
		}
		s.mu.Unlock()
	}
}

func tight(st sysstat.Stats) bool {
	var used uint64
	for _, p := range st.Mem.Parts {
		if !p.Cache {
			used += p.Bytes
		}
	}
	if float64(used) > fullMemory*float64(st.Mem.Total) {
		return true
	}
	return slices.ContainsFunc(st.Disk.Volumes, func(v sysstat.Volume) bool { return v.Mount == "/" && v.Used+minDisk > v.Total })
}

func (s *Service) lookAt(ctx context.Context, m Machine, now time.Time) error {
	if m.Host == "" {
		if m.Asked {
			return s.orderAgain(ctx, m)
		}
		if m.Lost && now.Sub(m.Used) >= DeleteAfter {
			return s.deleted(m.ID, "")
		}
		return nil
	}
	e, ok := s.entry(m.Host)
	if !ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.busy(m.ID) {
			return nil
		}
		s.going[m.ID] = true
		return s.end(m.ID, func() error { return s.forgetAll(m.ID) })
	}
	if used := s.Machines.LastUsed(m.Host); used.After(m.Used) {
		// Saved by the minute: one at work is used at every look.
		if used.Sub(m.Used) >= time.Minute || m.Kept {
			if err := s.changeMachine(m.ID, func(m *Machine) { m.Used, m.Kept = used, false }); err != nil {
				return err
			}
		}
		m.Used, m.Kept = used, false
	}
	if e.Link.State == hosts.StateFailed {
		if gone, err := s.missing(ctx, m, e); gone || err != nil {
			return err
		}
	}
	switch {
	case e.Link.Queue > 0:
		s.mu.Lock()
		ours := s.roused[m.ID].After(m.Used)
		s.mu.Unlock()
		// One in line for a last look is as idle as it was. Any other is wanted.
		if ours || now.Sub(m.Used) < time.Minute {
			return nil
		}
		return s.used(m.ID)
	case e.Link.State == hosts.StateOnline && m.Up.IsZero():
		if err := s.changeMachine(m.ID, func(m *Machine) { m.Up = now }); err != nil {
			return err
		}
		m.Up = now
	}
	idle := now.Sub(m.Used)
	if m.Kind.OS == instabox.MacOS && !s.macDue(m, e.Link.State, now) {
		return nil
	}
	if !m.Ran && (!m.Asked || m.Up.IsZero()) {
		// Nobody has worked on it, so there is nothing to lose.
		switch {
		case idle >= DeleteAfter:
			return s.deleted(m.ID, "")
		case idle >= PauseAfter && e.Link.State != hosts.StateAsleep:
			return s.sleep(ctx, m)
		}
		return nil
	}
	switch e.Link.State {
	case hosts.StateOnline, hosts.StateAsleep, hosts.StateWaking:
		s.mu.Lock()
		delete(s.unreached, m.ID)
		s.mu.Unlock()
	default:
		s.mu.Lock()
		s.unreached[m.ID]++
		again := s.unreached[m.ID] < unreachedLooks
		if !again {
			delete(s.unreached, m.ID)
		}
		s.mu.Unlock()
		if again {
			return nil
		}
		// Trying to reach it keeps Instabox from pausing it, so it would run for ever.
		return s.pause(ctx, m, nil, nil, idle >= DeleteAfter)
	}
	switch next(e.Link.State, idle, m.Kept) {
	case settle:
		return s.settle(ctx, m, now)
	case rouse:
		s.mu.Lock()
		again := now.Sub(s.roused[m.ID]) >= rouseWithin
		if again {
			s.roused[m.ID] = now
		}
		s.mu.Unlock()
		if again {
			return s.Machines.Rouse(m.Host)
		}
	case leave:
		switch {
		case e.Link.State == hosts.StateOnline && m.Since == 0:
			return s.running(ctx, m, e)
		case e.Link.State == hosts.StateAsleep && m.Since != 0:
			// Instabox paused it, and nobody looked at what it held.
			return s.saw(m.ID, nil, func(m *Machine) { m.Since, m.Work = 0, nil })
		}
	}
	return nil
}

// macDue is whether a Mac, which can't be paused, has been idle for long enough and is past the hours it is paid for. One
// kept for its work waits to be used, and one whose work couldn't be read is looked at again every hour.
func (s *Service) macDue(m Machine, state hosts.LinkState, now time.Time) bool {
	paidFrom := m.Up
	if paidFrom.IsZero() {
		// It never connected, and was last wanted when it was made or left the line.
		paidFrom = m.Used
	}
	if m.Kept && m.Work != nil || now.Sub(m.Used) < DeleteAfter || now.Sub(paidFrom) < macPaidFor {
		return false
	}
	if state != hosts.StateOnline {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.roused[m.ID]) < rouseWithin {
		return false
	}
	s.roused[m.ID] = now
	return true
}

// running notes when the machine's current run began, and that what was seen before it no longer holds.
func (s *Service) running(ctx context.Context, m Machine, e hosts.Entry) error {
	c := s.Store.Client(s.API)
	if c == nil {
		return hosts.ErrNoSandboxAccount
	}
	at, err := c.Get(ctx, e.Sandbox.ID)
	if err != nil {
		return err
	}
	since := at.Started
	if since.IsZero() {
		since = time.Now()
	}
	return s.saw(m.ID, nil, func(m *Machine) { m.Since, m.Work, m.Size = since.UnixMilli(), nil, at.Spec.Size })
}

// missing settles a machine that was deleted on Instabox's side, and says whether it was.
func (s *Service) missing(ctx context.Context, m Machine, e hosts.Entry) (bool, error) {
	c := s.Store.Client(s.API)
	if c == nil {
		return false, nil
	}
	at, err := c.Get(ctx, e.Sandbox.ID)
	if !instabox.NotFound(err) && (err != nil || at.State() != instabox.Gone) {
		return false, nil
	}
	if m.Wait && m.Up.IsZero() {
		return true, s.deleted(m.ID, "Nothing came free in time, so its wait in line ended")
	}
	return true, s.deleted(m.ID, "It was deleted on Instabox")
}

func (s *Service) settle(ctx context.Context, m Machine, now time.Time) error {
	work, each, err := s.unpushed(ctx, m)
	if err != nil {
		logged("unpushed work", err)
		work, each = nil, nil
	}
	// Asked last, and of the machine: what is known here is out of date once this one has slept.
	idle, used, err := s.idle(ctx, m.Host)
	if err != nil {
		return err
	}
	if used {
		if at := now.Add(-idle); at.After(m.Used) {
			m.Used = at
		}
	}
	if idle < PauseAfter || s.Machines.LastUsed(m.Host).After(m.Used) {
		return nil
	}
	if m.Kind.GPU != "" && s.gpuBusy(ctx, m.Host) {
		return s.used(m.ID)
	}
	old := now.Sub(m.Used) >= DeleteAfter
	if old && work != nil && *work == (proto.SandboxWork{}) {
		return s.deleted(m.ID, "")
	}
	return s.pause(ctx, m, work, each, old)
}

func (s *Service) pause(ctx context.Context, seen Machine, work *proto.SandboxWork, each map[string]*proto.SandboxWork, kept bool) error {
	since := seen.Since
	if seen.Kind.OS != instabox.MacOS {
		if err := s.sleep(ctx, seen); err != nil {
			return err
		}
		since = 0
	}
	return s.saw(seen.ID, each, func(m *Machine) { m.Since, m.Work, m.Kept, m.Used = since, work, kept, seen.Used })
}

// sleep pauses the machine, unless a session has come to it since it was looked at.
func (s *Service) sleep(ctx context.Context, m Machine) error {
	s.mu.Lock()
	busy := s.busy(m.ID)
	s.mu.Unlock()
	if busy {
		return errBusy
	}
	return s.Machines.Sleep(ctx, m.Host, !m.Kind.Pauses())
}

// gpuScript prints how busy each GPU is, in percent, a few times over: one in use rests between batches.
const gpuScript = `for i in 1 2 3 4 5; do nvidia-smi --query-gpu=utilization.gpu --format=csv,noheader,nounits || exit 1; sleep 1; done`

func (s *Service) gpuBusy(ctx context.Context, host string) bool {
	h, err := s.Machines.Host(ctx, host)
	if err == nil {
		var r ops.Msg
		if r, err = h.Call(ops.Msg{Op: "exec", Cwd: h.Home, Argv: []string{"sh", "-c", gpuScript}, TimeoutMs: 30000}); err == nil {
			return slices.ContainsFunc(strings.Fields(string(r.Stdout)), func(v string) bool { n, _ := strconv.Atoi(v); return n > 0 })
		}
	}
	logged("GPU use", err)
	return false
}

var errBusy = errors.New("a session is starting on the machine")

// idle is how long nothing has run or been typed on the host, and whether anything has since its pocketd started.
func (s *Service) idle(ctx context.Context, host string) (idle time.Duration, used bool, err error) {
	h, err := s.Machines.Host(ctx, host)
	if err != nil {
		return 0, false, err
	}
	r, err := h.Call(ops.Msg{Op: "status"})
	if err == nil && r.Status == nil {
		err = errors.New("no status")
	}
	if err != nil {
		return 0, false, err
	}
	return time.Duration(r.Status.IdleSecs) * time.Second, r.Status.IdleSecs < r.Status.Uptime, nil
}

// deleted removes the machine and keeps its sessions' records, so the user hears of it.
func (s *Service) deleted(id, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy(id) {
		return errBusy
	}
	s.going[id] = true
	return s.end(id, func() error {
		for _, sb := range s.on(id) {
			next := *sb
			next.State, next.Reason, next.Machine, next.Work = proto.SandboxDeleted, reason, "", nil
			if err := s.save(&next); err != nil {
				return err
			}
			*sb = next
			s.feed.Publish(proto.NewSandboxUpdate("", s.wire(sb)))
		}
		return nil
	})
}

// forgetAll is called with s.mu held.
func (s *Service) forgetAll(id string) error {
	for _, sb := range s.on(id) {
		if err := s.forget(sb.ID); err != nil {
			return err
		}
	}
	return nil
}

// unpushedScript prints, for the repositories holding the folders in its arguments and every other one in the home that
// is its first, how many files are uncommitted in its worktrees and how many commits and stashes neither a remote nor
// the machine they were copied from has. The folders before a "--" are the sessions' own worktrees, each also printed
// by its place in the list, with what it holds and its branch when the remote has that. It fails if any of it can't be read. Hidden folders are left out: tools
// keep clones of their own there.
const unpushedScript = `set -e
home=$1; shift
n=0
while [ "$1" != -- ]; do
  if [ -d "$1" ]; then
    changed=$(git -C "$1" status --porcelain -unormal)
    printf 'at %s %s %s\n' "$n" "$(printf %s "$changed" | grep -c '' || true)" "$(git -C "$1" rev-list --count HEAD --not --remotes --glob=` + move.CopiedRefs + `)"
    branch=$(git -C "$1" branch --show-current)
    if ! git -C "$1" show-ref -q --verify "refs/remotes/origin/$branch"; then branch=; fi
    printf 'branch %s %s\n' "$n" "$branch"
  fi
  n=$((n+1)); shift
done
shift
count() {
  local trees heads changed t
  trees=$(git -C "$1" worktree list --porcelain)
  heads=$(printf '%s\n' "$trees" | sed -n 's/^HEAD //p' | grep -v '^0*$' || true)
  printf '%s\n' "$trees" | sed -n 's/^worktree //p' | while IFS= read -r t; do
    [ -d "$t" ] && [ "$(git -C "$t" rev-parse --is-inside-work-tree)" = true ] || continue
    changed=$(git -C "$t" status --porcelain -unormal)
    [ -z "$changed" ] || printf 'files %s\n' "$(printf '%s\n' "$changed" | wc -l)"
    git -C "$t" submodule --quiet foreach 'pwd' | while IFS= read -r t; do count "$t"; done
  done
  printf 'commits %s\n' "$(git -C "$1" rev-list --count --branches --tags $heads --not --remotes --glob=` + move.CopiedRefs + ` --glob=` + move.ClonedTags + `)"
  if git -C "$1" show-ref -q --verify refs/stash; then printf 'commits %s\n' "$(git -C "$1" rev-list --walk-reflogs --count refs/stash)"; fi
}
{
  for p in "$@"; do (cd "$p" && cd "$(git rev-parse --git-common-dir)" && pwd -P); done
  find "$(cd "$home" && pwd -P)" -mindepth 1 -name '*.git' -type d -exec test -f '{}/HEAD' ';' -prune -print -o -name '.*' -prune -o -name node_modules -prune
} | sort -u | while IFS= read -r p; do count "$p"; done
echo done`

// unpushed is the work on the machine that is only there, and each session's own by its id.
func (s *Service) unpushed(ctx context.Context, m Machine) (*proto.SandboxWork, map[string]*proto.SandboxWork, error) {
	ctx, cancel := context.WithTimeout(ctx, scanWithin)
	defer cancel()
	projects, err := s.Machines.Projects(ctx, m.Host)
	if err != nil {
		return nil, nil, err
	}
	h, err := s.Machines.Host(ctx, m.Host)
	if err != nil {
		return nil, nil, err
	}
	argv := []string{"bash", "-o", "pipefail", "-c", unpushedScript, "unpushed", h.Home}
	var on []Sandbox
	s.mu.Lock()
	for _, sb := range s.on(m.ID) {
		on = append(on, *sb)
	}
	s.mu.Unlock()
	var ids []string
	for _, sb := range on {
		if at := s.place(ctx, sb.ID, sb.Agent); at != "" {
			ids, argv = append(ids, sb.ID), append(argv, at)
		}
	}
	r, err := h.Call(ops.Msg{Op: "exec", Cwd: h.Home, Argv: append(append(argv, "--"), projects...), TimeoutMs: int(scanWithin.Milliseconds())})
	if err != nil {
		return nil, nil, err
	}
	var counts []string
	for line := range strings.Lines(string(r.Stdout)) {
		rest, ok := strings.CutPrefix(line, "branch ")
		if !ok {
			counts = append(counts, line)
			continue
		}
		at, branch, _ := strings.Cut(strings.TrimSpace(rest), " ")
		n, err := strconv.Atoi(at)
		if err != nil || n >= len(ids) {
			return nil, nil, errUnreadable
		}
		if sb, ok := s.Get(ids[n]); ok && sb.Pushed != branch {
			logged("branch", s.change(sb.ID, func(sb *Sandbox) { sb.Pushed = branch }))
		}
	}
	return countWork(strings.Join(counts, ""), ids)
}

var errUnreadable = errors.New("Couldn't read the sandbox's repositories")

func countWork(out string, ids []string) (*proto.SandboxWork, map[string]*proto.SandboxWork, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[len(lines)-1] != "done" {
		return nil, nil, errUnreadable
	}
	var total proto.SandboxWork
	each := map[string]*proto.SandboxWork{}
	for _, line := range lines[:len(lines)-1] {
		kind, rest, _ := strings.Cut(line, " ")
		var n []int
		for _, f := range strings.Fields(rest) {
			v, err := strconv.Atoi(f)
			if err != nil {
				return nil, nil, err
			}
			n = append(n, v)
		}
		switch {
		case kind == "at" && len(n) == 3 && n[0] < len(ids):
			each[ids[n[0]]] = &proto.SandboxWork{Files: n[1], Commits: n[2]}
		case kind == "files" && len(n) == 1:
			total.Files += n[0]
		case kind == "commits" && len(n) == 1:
			total.Commits += n[0]
		default:
			return nil, nil, errUnreadable
		}
	}
	return &total, each, nil
}
