package sandbox

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	"pocketd/internal/move"
	"pocketd/internal/ops"
	"pocketd/internal/proto"
)

// stepWithin bounds a step whose connection keeps dropping.
const stepWithin = 30 * time.Minute

// upWithin bounds a new sandbox's start and its install.
var upWithin = 15 * time.Minute

// signInError is an agent that isn't signed in on the sandbox, which the user does with host.agent_login.
type signInError struct{ provider string }

func (e signInError) Error() string { return "Sign in to " + e.provider + " on this sandbox" }

// start takes the session from the step it is at to running, saving each step so a restart goes on from it.
func (s *Service) start(ctx context.Context, id string) {
	began := time.Now()
	for {
		sb, ok := s.Get(id)
		if !ok || sb.State != proto.SandboxStarting {
			return
		}
		m, ok := s.getMachine(sb.Machine)
		err := error(ErrUnknown)
		if ok {
			// The idle rule pauses it while a failed start waits for its retry, and Instabox does once this computer sleeps.
			if e, _ := s.entry(m.Host); e.Link.State == hosts.StateAsleep {
				logged("rouse", s.Machines.Rouse(m.Host))
			}
			err = s.step(ctx, sb, m)
		}
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			began = time.Now()
			continue
		}
		if hosts.Disconnected(err) && time.Since(began) < stepWithin {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		code := ""
		if _, ok := errors.AsType[signInError](err); ok {
			code = proto.CodeAgentLogin
		}
		logged("start", s.change(id, func(sb *Sandbox) {
			sb.State, sb.Reason, sb.Code = proto.SandboxFailed, err.Error(), code
			if sb.Step == proto.SandboxLaunching {
				sb.Unheard = hosts.Disconnected(err)
				if !sb.Unheard {
					sb.Attempt++
				}
			}
		}))
		logged("start", s.used(m.ID))
		return
	}
}

// used notes that the machine was just in use.
func (s *Service) used(id string) error {
	return s.changeMachine(id, func(m *Machine) { m.Used, m.Kept = time.Now(), false })
}

// step does the session's current step, whatever of it was done before, and saves the next.
func (s *Service) step(ctx context.Context, sb Sandbox, m Machine) error {
	switch sb.Step {
	case proto.SandboxCreating:
		if err := s.create(ctx, m.ID); err != nil {
			return err
		}
		return s.change(sb.ID, func(sb *Sandbox) { sb.Step = proto.SandboxSigningIn })
	case proto.SandboxSigningIn:
		if err := s.send(ctx, m); err != nil {
			return err
		}
		return s.change(sb.ID, func(sb *Sandbox) { sb.Step = proto.SandboxCopying })
	case proto.SandboxCopying:
		tree, err := s.copyProject(ctx, sb, m)
		if err != nil {
			return err
		}
		return s.change(sb.ID, func(sb *Sandbox) { sb.Step, sb.Tree = proto.SandboxLaunching, tree })
	}
	return s.launch(ctx, sb, m)
}

// create brings the machine up, making it when it isn't there yet. Sessions that share it take turns.
func (s *Service) create(ctx context.Context, id string) error {
	release, err := s.hold(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	m, ok := s.getMachine(id)
	if !ok {
		return ErrUnknown
	}
	if m.Host != "" {
		return s.up(ctx, m.Host)
	}
	host, failed, err := s.order(ctx, m)
	if err != nil {
		return err
	}
	return s.online(ctx, host, false, failed)
}

// order asks Instabox for the machine, whose turn is held, and gives its host before it runs; failed says why its
// install didn't work.
func (s *Service) order(ctx context.Context, m Machine) (host string, _ <-chan error, err error) {
	id, failed := m.ID, make(chan error, 1)
	host, err = s.Machines.CreateSandbox(ctx, m.ID, m.Name, m.spec(), func(err error) {
		select {
		case failed <- err:
		default:
		}
	})
	if err != nil {
		if instabox.NoneMade(err) {
			logged("create", s.changeMachine(id, func(m *Machine) { m.Lost = false }))
		} else if !instabox.Refused(err) && !errors.Is(err, hosts.ErrNoSandboxAccount) {
			m.Lost = true
			if s.changeMachine(id, func(m *Machine) { m.Lost = true }) == ErrUnknown {
				s.abandon(m)
			}
		}
		return "", nil, err
	}
	if err := s.changeMachine(id, func(m *Machine) { m.Host, m.Lost = host, false }); err != nil {
		m.Host, m.Lost = host, false
		s.abandon(m)
		return "", nil, err
	}
	return host, failed, nil
}

// errBroken is a machine that answers but can't be connected to, which trying again won't mend.
var errBroken = errors.New("Couldn't connect to the sandbox")

// networkFailures are those this computer being offline gives too.
var networkFailures = []hosts.Failure{hosts.FailNoSuchHost, hosts.FailRefused, hosts.FailTimedOut, hosts.FailDropped, hosts.FailThrottled}

// up wakes the host if it is paused, and waits for its link.
func (s *Service) up(ctx context.Context, host string) error {
	if e, _ := s.entry(host); e.Link.State == hosts.StateOnline {
		return nil
	}
	if err := s.Machines.Rouse(host); err != nil {
		return err
	}
	return s.online(ctx, host, true, nil)
}

// online waits for the host's link, or for failed to say why it won't come. stale is a link that may still show a
// failure from before it was asked to try again.
func (s *Service) online(ctx context.Context, host string, stale bool, failed <-chan error) error {
	deadline := time.After(upWithin)
	for ; ; stale = false {
		changed := s.Machines.Changed()
		e, ok := s.entry(host)
		switch {
		case !ok:
			return ErrUnknown
		case e.Link.State == hosts.StateOnline:
			return nil
		case e.Link.State == hosts.StateFailed && !stale:
			if slices.Contains(networkFailures, e.Link.Failure) {
				return errors.New("Couldn't reach the sandbox")
			}
			return errBroken
		case e.Link.Queue > 0:
			deadline = time.After(upWithin)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failed:
			return err
		case <-deadline:
			// Nothing is said of one in line while its place stays the same.
			if e, _ := s.entry(host); e.Link.Queue == 0 {
				return errors.New("The sandbox didn't start in time")
			}
			deadline = time.After(upWithin)
		case <-changed:
		}
	}
}

func (s *Service) copyProject(ctx context.Context, sb Sandbox, m Machine) (string, error) {
	here, err := s.Machines.Host(ctx, "")
	if err != nil {
		return "", err
	}
	there, err := s.Machines.Host(ctx, m.Host)
	if err != nil {
		return "", err
	}
	// Codex rotates its login, which logs every other copy of it out.
	if sb.Spec.Provider == "codex" && !move.SignedIn(there, "codex", true) {
		return "", signInError{"Codex"}
	}
	release, err := s.hold(ctx, m.ID+" code")
	if err != nil {
		return "", err
	}
	defer release()
	n := sb.Spec.Checkout.New
	return move.Seed(here, sb.Spec.Project, there, strings.TrimPrefix(n.Base, "origin/"), n.Branch, sb.ID)
}

func (s *Service) launch(ctx context.Context, sb Sandbox, m Machine) error {
	if !m.Ran {
		if err := s.changeMachine(m.ID, func(m *Machine) { m.Ran = true }); err != nil {
			return err
		}
	}
	agent, err := s.open(ctx, sb, m)
	if err != nil {
		return err
	}
	if err := s.change(sb.ID, func(sb *Sandbox) {
		sb.State, sb.Step, sb.Agent, sb.Opened = proto.SandboxStarted, "", agent, time.Now()
	}); err != nil {
		return err
	}
	s.place(ctx, sb.ID, agent)
	return s.used(m.ID)
}

func (s *Service) open(ctx context.Context, sb Sandbox, m Machine) (string, error) {
	spec := sb.Spec
	spec.Project = sb.Tree
	before, _ := s.trees(ctx, m.Host, sb.Tree)
	agent, err := s.Machines.Open(ctx, m.Host, fmt.Sprintf("%s-%d", sb.ID, sb.Attempt), spec)
	if err != nil && before != nil && !hosts.Disconnected(err) {
		logged("clean up", s.undo(ctx, sb, m, before))
	}
	return agent, err
}

// undo deletes the worktree a launch made before it failed, told from other sessions' by before and its name.
func (s *Service) undo(ctx context.Context, sb Sandbox, m Machine, before map[string]string) error {
	after, err := s.trees(ctx, m.Host, sb.Tree)
	if err != nil {
		return err
	}
	n := sb.Spec.Checkout.New
	for path, branch := range after {
		name := filepath.Base(path)
		ours := name == n.Name || n.AutoName && strings.HasPrefix(name, n.Name+"-")
		if n.Branch != "" {
			ours = branch == n.Branch
		}
		if _, was := before[path]; was || !ours {
			continue
		}
		sb.Place = path
		if shared, err := s.shared(ctx, sb, m.Host); err != nil || shared {
			return err
		}
		return s.deleteTree(ctx, m.Host, path, n.Branch == "" && n.PR == "")
	}
	return nil
}

// trees is the branch of each worktree of the repository at path on the host, by its folder.
func (s *Service) trees(ctx context.Context, host, path string) (map[string]string, error) {
	h, err := s.Machines.Host(ctx, host)
	if err != nil {
		return nil, err
	}
	r, err := h.Call(ops.Msg{Op: "exec", Cwd: path, Argv: []string{"git", "worktree", "list", "--porcelain"}, TimeoutMs: 60000})
	if err != nil {
		return nil, err
	}
	trees, at := map[string]string{}, ""
	for line := range strings.Lines(string(r.Stdout)) {
		kind, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch kind {
		case "worktree":
			at = rest
			trees[at] = ""
		case "branch":
			trees[at] = strings.TrimPrefix(rest, "refs/heads/")
		}
	}
	return trees, nil
}

func (s *Service) deleteTree(ctx context.Context, host, path string, branch bool) error {
	d := hosts.Deletion{DeleteBranch: branch, Force: true, Teardown: true, TeardownSecs: teardownSecs}
	err := s.Machines.DeleteWorktree(ctx, host, path, nil, d)
	if err != nil && ctx.Err() == nil {
		logged("teardown", err)
		d.Teardown = false
		err = s.Machines.DeleteWorktree(ctx, host, path, nil, d)
	}
	return err
}

// teardownSecs bounds a project's teardown script.
const teardownSecs = 120

// leave ends the session and takes its worktree and branch off a machine others are still on.
func (s *Service) leave(ctx context.Context, sb Sandbox) error {
	launching := sb.Step == proto.SandboxLaunching && (sb.State == proto.SandboxStarting || sb.Unheard)
	m, ok := s.getMachine(sb.Machine)
	if !ok || m.Host == "" || sb.Agent == "" && !launching {
		return nil
	}
	if err := s.up(ctx, m.Host); errors.Is(err, errBroken) {
		// Nothing there can be reached, and the machine can only go once every session on it is closed.
		return nil
	} else if err != nil {
		return err
	}
	if launching {
		// The launch may have worked unheard; asked for again, it says which session it made.
		agent, err := s.open(ctx, sb, m)
		if hosts.Disconnected(err) {
			return err
		} else if err != nil {
			return nil
		}
		sb.Agent = agent
	}
	sb.Place = s.place(ctx, sb.ID, sb.Agent)
	if err := s.Machines.Close(ctx, sb.Agent); err != nil {
		return err
	}
	if sb.Place == "" {
		return nil
	}
	if shared, err := s.shared(ctx, sb, m.Host); err != nil || shared {
		return err
	}
	if err := s.deleteTree(ctx, m.Host, sb.Place, true); err != nil {
		return err
	}
	return s.changeMachine(m.ID, func(m *Machine) { m.Work = nil })
}

// place is the worktree the session began in, saved the first time the machine says: its agent may go elsewhere later.
func (s *Service) place(ctx context.Context, id, agent string) string {
	sb, ok := s.Get(id)
	if ok && sb.Place != "" {
		return sb.Place
	}
	at, err := s.Machines.Folder(ctx, agent)
	if err != nil {
		return ""
	}
	if ok {
		logged("folder", s.change(id, func(sb *Sandbox) { sb.Place = at }))
	}
	return at
}

// shared is whether another agent works in sb's worktree, or a session still starting may be about to.
func (s *Service) shared(ctx context.Context, sb Sandbox, host string) (bool, error) {
	s.mu.Lock()
	joined := slices.ContainsFunc(s.on(sb.Machine), func(o *Sandbox) bool {
		n := o.Spec.Checkout.New
		opens := o.State == proto.SandboxStarting && o.Place == "" && o.Spec.Project == sb.Spec.Project && (n.Branch != "" || n.PR != "")
		return o.ID != sb.ID && (o.Place == sb.Place || opens)
	})
	s.mu.Unlock()
	if joined {
		return true, nil
	}
	agents, err := s.Machines.Agents(ctx, host)
	return slices.ContainsFunc(agents, func(a proto.AgentSummary) bool {
		return hosts.Tag(host, a.ID) != sb.Agent && a.Status != "closed" && (a.Cwd == sb.Place || strings.HasPrefix(a.Cwd, sb.Place+"/"))
	}), err
}

// Check looks at what the session's machine holds that is nowhere else. One that is paused keeps what the look before
// the pause found; one that can't be reached may have changed since, so nobody knows.
func (s *Service) Check(ctx context.Context, id string) (proto.Sandbox, error) {
	sb, ok := s.Get(id)
	if !ok {
		return proto.Sandbox{}, ErrUnknown
	}
	m, _ := s.getMachine(sb.Machine)
	if err := s.check(ctx, m); err != nil {
		return proto.Sandbox{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sb := s.find(id); sb != nil {
		return s.wire(sb), nil
	}
	return proto.Sandbox{}, ErrUnknown
}

// CheckMachine is Check for a whole machine; the machine list says what it found.
func (s *Service) CheckMachine(ctx context.Context, id string) error {
	m, ok := s.getMachine(id)
	if !ok {
		return errMachineGone
	}
	if e, _ := s.entry(m.Host); e.Link.State == hosts.StateOnline {
		if err := s.changeMachine(id, func(m *Machine) { m.Work = nil }); err != nil {
			return err
		}
	}
	return s.check(ctx, m)
}

func (s *Service) check(ctx context.Context, m Machine) error {
	e, linked := s.entry(m.Host)
	if !linked || e.Link.State == hosts.StateAsleep {
		return nil
	}
	var total *proto.SandboxWork
	var each map[string]*proto.SandboxWork
	if e.Link.State == hosts.StateOnline {
		var err error
		if total, each, err = s.unpushed(ctx, m); err != nil {
			total, each = nil, nil
		}
	}
	return s.saw(m.ID, each, func(m *Machine) { m.Work = total })
}

// saw saves what each session's worktree was last seen to hold, by the session's id, and what f does to the machine.
func (s *Service) saw(id string, each map[string]*proto.SandboxWork, f func(*Machine)) error {
	s.mu.Lock()
	for _, sb := range s.on(id) {
		if next := *sb; next.Work != each[sb.ID] {
			next.Work = each[sb.ID]
			if err := s.save(&next); err != nil {
				s.mu.Unlock()
				return err
			}
			*sb = next
		}
	}
	s.mu.Unlock()
	return s.changeMachine(id, f)
}
