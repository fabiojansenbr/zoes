package hosts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pocketd/internal/instabox"
)

var (
	ErrNoSandboxAccount = errors.New("Connect Instabox in Settings › Sandboxes first")
	ErrNotSandbox       = errors.New("That host isn't a sandbox")
)

const (
	// wakeWithin bounds a sandbox's start, which takes seconds to a minute.
	wakeWithin = 5 * time.Minute
	// asleepCheck is how often an asleep host looks again, in case its sandbox was started some other way.
	asleepCheck = time.Minute
	// installWithin bounds a new sandbox's wait for ssh before its install.
	installWithin = 10 * time.Minute
	// queuePolls is how many polls apart the looks at a sandbox in line are, which may be there for days.
	queuePolls = 5
)

func (m *Manager) instabox() *instabox.Client {
	if m.Instabox == nil {
		return nil
	}
	return m.Instabox()
}

// CreateSandbox starts a sandbox and adds it as a host called name, then installs pocketd there once ssh reaches it;
// failed hears an install that didn't work. The same key gives the same host again, so a start cut short can go on.
func (m *Manager) CreateSandbox(ctx context.Context, key, name string, spec instabox.Spec, failed func(error)) (string, error) {
	c := m.instabox()
	if c == nil {
		return "", ErrNoSandboxAccount
	}
	// Instabox may make the sandbox after the request gave up; it then runs untracked, so the create isn't cut short.
	made, err := c.Create(context.WithoutCancel(ctx), key, slug(name)+"-"+slug(key[max(0, len(key)-6):]), spec)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	if i := slices.IndexFunc(m.hosts, func(h Host) bool { return h.Sandbox.ID == made }); i >= 0 {
		defer m.mu.Unlock()
		return m.hosts[i].ID, nil
	}
	// The sandbox id stands in for its address until its first connect asks Instabox for one.
	h := New(Target{Kind: KindAddress, Addr: made, Port: 22, User: "user"}, m.taken())
	h.Name, h.Sandbox = cmp.Or(name, made), Sandbox{ProviderInstabox, made}
	list := append(slices.Clone(m.hosts), h)
	if err := Save(m.db, m.hosts, list); err != nil {
		m.mu.Unlock()
		c.Delete(context.Background(), made)
		return "", err
	}
	m.hosts = list
	m.links[h.ID] = Link{State: StateWaking}
	m.awake[h.ID], m.creating[h.ID], m.used[h.ID] = true, true, time.Now()
	m.supervise(h.ID)
	m.notify()
	m.mu.Unlock()
	go m.installWhenReachable(h.ID, failed)
	return h.ID, nil
}

// installWhenReachable waits for ssh to reach the new sandbox and find no pocketd, then installs it.
func (m *Manager) installWhenReachable(id string, failed func(error)) {
	defer func() {
		m.mu.Lock()
		delete(m.creating, id)
		m.mu.Unlock()
	}()
	deadline := time.After(installWithin)
	for {
		changed := m.Changed()
		m.mu.Lock()
		h, ok := m.hostLocked(id)
		link, dist := m.links[id], m.dist
		m.mu.Unlock()
		switch {
		case !ok || link.State == StateOnline:
			return
		case link.Failure == FailNotRunning:
			on := func(p Progress) {
				if p.Kind == ProgressError {
					failed(errors.New(p.Text))
				}
			}
			if err := m.Install(id, false, dist, on); err != nil {
				failed(errors.New(message(err, h.Name)))
			}
			return
		case link.Queue > 0:
			deadline = time.After(installWithin)
		}
		select {
		case <-changed:
		case <-deadline:
			failed(errors.New("The sandbox didn't start in time"))
			return
		}
	}
}

// UseDist says where a dev build's pocketd archives are, for the installs on sandboxes pocketd starts itself.
func (m *Manager) UseDist(dir string) {
	if dir == "" {
		return
	}
	m.mu.Lock()
	m.dist = dir
	m.mu.Unlock()
}

// reinstall puts pocketd back on a sandbox found without it, unless its create or another install will.
func (m *Manager) reinstall(id string) {
	m.mu.Lock()
	skip, dist := m.creating[id] || m.installs[id], m.dist
	m.mu.Unlock()
	if !skip {
		m.Install(id, false, dist, func(Progress) {})
	}
}

// Run runs a shell command on the host with stdin, which may hold a secret: a failure names neither.
func (m *Manager) Run(ctx context.Context, id, command string, stdin []byte) error {
	h, ok := m.host(id)
	if !ok {
		return ErrUnknown
	}
	_, _, code, err := m.run(ctx, h, "sh -c "+shellQuote(command), stdin)
	if err == nil && code != 0 {
		err = fmt.Errorf("Couldn't set up %s (exit %d)", h.Name, code)
	}
	return err
}

// Wake starts the host's sandbox if it is paused and connects to it, which counts as using it.
func (m *Manager) Wake(id string) error {
	err := m.Rouse(id)
	if err == nil {
		m.mu.Lock()
		m.used[id] = time.Now()
		m.mu.Unlock()
	}
	return err
}

// Rouse is Wake for a look at the sandbox, which leaves it as idle as it was.
func (m *Manager) Rouse(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.hostLocked(id)
	switch {
	case !ok:
		return ErrUnknown
	case h.Sandbox == (Sandbox{}):
		return ErrNotSandbox
	}
	m.awake[id] = true
	if s := m.sups[id]; s != nil {
		s.retry()
	}
	return nil
}

// heardIdle takes what the host's pocketd says of how long nothing has run or been typed there.
func (m *Manager) heardIdle(id string, idle time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Round(0) drops the monotonic reading, which stands still while this machine sleeps.
	if at := time.Now().Round(0).Add(-idle); at.After(m.used[id]) {
		m.used[id] = at
	}
}

type heardWorking struct {
	n  int
	at time.Time
}

func (m *Manager) heardAgents(id string, working int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.working[id] = heardWorking{working, time.Now()}
}

// Working is how many agents were working or waiting on the user when the host last said, and when that was.
func (m *Manager) Working(id string) (int, time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.working[id]
	return h.n, h.at
}

// LastUsed is when the host was last worked in or asked awake, as far as this pocketd has heard since it started.
func (m *Manager) LastUsed(id string) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used[id]
}

// woken wakes the host and waits, wakeWithin at most, for its link; nil when it doesn't come up or can't.
func (m *Manager) woken(ctx context.Context, id string) *remote {
	if m.instabox() == nil {
		return nil
	}
	asked := false
	ctx, cancel := context.WithTimeout(ctx, wakeWithin)
	defer cancel()
	for {
		m.mu.Lock()
		r := m.remotes[id]
		_, ok := m.hostLocked(id)
		asleep := m.links[id].State == StateAsleep
		m.mu.Unlock()
		if r != nil || !ok {
			return r
		}
		if asleep && !asked {
			if asked = true; m.Wake(id) != nil {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Sleep pauses the host's sandbox now, or with stop shuts it down; it stays asleep until Wake.
func (m *Manager) Sleep(ctx context.Context, id string, stop bool) error {
	h, ok := m.host(id)
	switch {
	case !ok:
		return ErrUnknown
	case h.Sandbox == (Sandbox{}):
		return ErrNotSandbox
	}
	c := m.instabox()
	if c == nil {
		return ErrNoSandboxAccount
	}
	m.mu.Lock()
	delete(m.awake, id)
	m.mu.Unlock()
	halt := c.Pause
	if stop {
		halt = c.Stop
	}
	if err := halt(ctx, h.Sandbox.ID); err != nil {
		return err
	}
	return m.Retry(id)
}

// ErrNotInLine is a sandbox that no longer waits for its GPU or Mac.
var ErrNotInLine = errors.New("It isn't in line any more. It may be starting now.")

// LeaveLine gives up the sandbox's place in line. One that ran before stays asleep; fresh is one that never did, which
// Instabox deletes.
func (m *Manager) LeaveLine(ctx context.Context, id string) (fresh bool, err error) {
	h, ok := m.host(id)
	if !ok {
		return false, ErrUnknown
	}
	c := m.instabox()
	if c == nil {
		return false, ErrNoSandboxAccount
	}
	sb, err := c.Get(ctx, h.Sandbox.ID)
	switch {
	case err != nil:
		return false, err
	case sb.State() != instabox.Queued:
		return false, ErrNotInLine
	}
	// Else its next connect would put it back in line.
	m.mu.Lock()
	delete(m.awake, id)
	m.mu.Unlock()
	if err := c.LeaveLine(ctx, sb); err != nil {
		if instabox.Conflict(err) {
			return false, ErrNotInLine
		}
		return false, err
	}
	return sb.Queue.Kind == "create", m.Retry(id)
}

// deleteSandbox removes the host's sandbox for good; a host that isn't one has none.
func (m *Manager) deleteSandbox(ctx context.Context, h Host) error {
	if h.Sandbox == (Sandbox{}) {
		return nil
	}
	c := m.instabox()
	if c == nil {
		return ErrNoSandboxAccount
	}
	return c.Delete(ctx, h.Sandbox.ID)
}

// sandboxAwake is h at its sandbox's address once the sandbox runs, resuming it if Wake asked. A paused sandbox nobody
// asked to wake ends the connect as asleep, before any ssh: Instabox wakes one it paused itself for a connection.
func (s *supervisor) sandboxAwake(ctx context.Context, h Host) (Host, end, Failure) {
	m := s.m
	c := m.instabox()
	if c == nil {
		return h, endFailed, FailOther
	}
	deadline := time.Now().Add(wakeWithin)
	resumed := false
	for {
		sb, err := c.Get(ctx, h.Sandbox.ID)
		if ctx.Err() != nil {
			return h, endStop, ""
		}
		if instabox.Unauthorized(err) || instabox.NotFound(err) {
			return h, endFailed, FailOther
		}
		if err != nil {
			return h, endFailed, FailTimedOut
		}
		shown, wait := Link{State: StateWaking}, m.sandboxPoll
		switch sb.State() {
		case instabox.Queued:
			shown.Queue, wait = max(sb.Queue.Position, 1), queuePolls*m.sandboxPoll
			deadline = time.Now().Add(wakeWithin)
		case instabox.Failed, instabox.Gone:
			return h, endFailed, FailOther
		case instabox.Paused:
			m.mu.Lock()
			wanted := m.awake[s.id]
			m.mu.Unlock()
			if !wanted {
				return h, endAsleep, ""
			}
			if !resumed {
				err := c.Resume(ctx, h.Sandbox.ID, sb.Spec.GPUs > 0 && sb.Raw == "stopped")
				resumed = err == nil
				// A sandbox still pausing refuses too; the next look tries it again.
				if instabox.Refused(err) && !instabox.NotReady(err) {
					log.Printf("hosts: resume %s: %v", s.id, err)
					return h, endFailed, FailOther
				}
			}
		case instabox.Running:
			reached, err := m.authorize(ctx, c, h)
			if err == nil {
				m.mu.Lock()
				delete(m.awake, s.id)
				m.mu.Unlock()
				return reached, endReached, ""
			}
			switch {
			case instabox.Passing(err):
				return h, endFailed, FailTimedOut
			case !instabox.NotReady(err):
				return h, endFailed, FailOther
			}
		}
		m.report(s, shown)
		if time.Now().After(deadline) {
			return h, endFailed, FailTimedOut
		}
		if e, _ := next(ctx, s.events, 0, wait); e.kind == evStop {
			return h, endStop, ""
		}
	}
}

// authorize has Instabox sign the host's key, trusts the authority it names for the gateway's own key, and points the
// host at the gateway.
func (m *Manager) authorize(ctx context.Context, c *instabox.Client, h Host) (Host, error) {
	key, err := m.sandboxKey(ctx, h.ID)
	if err != nil {
		return h, err
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		return h, err
	}
	a, err := c.Connect(ctx, h.Sandbox.ID, public)
	if err != nil {
		return h, err
	}
	if strings.ContainsAny(a.Trust.CA+a.Host, "\r\n") {
		return h, errors.New("instabox: bad host key authority")
	}
	target := Target{Kind: KindAddress, Addr: a.Host, Port: a.Port, User: a.User}
	if err := Valid(target); err != nil {
		return h, err
	}
	known := fmt.Sprintf("@cert-authority [%s]:%d %s\n", a.Host, a.Port, a.Trust.CA)
	if a.Port == 22 {
		known = fmt.Sprintf("@cert-authority %s %s\n", a.Host, a.Trust.CA)
	}
	if err := os.WriteFile(m.paths.KnownHosts(h.ID), []byte(known), 0o600); err != nil {
		return h, err
	}
	if err := os.WriteFile(m.paths.Certificate(h.ID), []byte(strings.TrimSpace(a.Certificate)+"\n"), 0o600); err != nil {
		return h, err
	}
	return m.setSandboxTarget(h.ID, target)
}

// renewed is h with a certificate a new ssh can use: a link outlives the one it was made with. When Instabox gives
// none, ssh says what is wrong.
func (m *Manager) renewed(ctx context.Context, h Host) Host {
	at, err := os.Stat(m.paths.Certificate(h.ID))
	c := m.instabox()
	if err != nil || c == nil || time.Since(at.ModTime()) < instabox.CertificateFor-time.Hour {
		return h
	}
	fresh, err := m.authorize(ctx, c, h)
	if err != nil {
		log.Printf("hosts: renew %s's certificate: %v", h.ID, err)
		return h
	}
	return fresh
}

// sandboxKey is the key a sandbox signs in with, made the first time.
func (m *Manager) sandboxKey(ctx context.Context, id string) (string, error) {
	key := m.paths.Key(id)
	if _, err := os.Stat(key); err == nil {
		return key, nil
	}
	os.MkdirAll(filepath.Dir(key), 0o700)
	if !m.keygen(ctx, key) {
		return "", errors.New("hosts: couldn't make a key")
	}
	return key, nil
}

// setSandboxTarget saves where a sandbox is now, without the reconnect Edit makes: its supervisor asked.
func (m *Manager) setSandboxTarget(id string, t Target) (Host, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.index(id)
	if i < 0 {
		return Host{}, ErrUnknown
	}
	if m.hosts[i].Target == t {
		return m.hosts[i], nil
	}
	list := slices.Clone(m.hosts)
	list[i].Target = t
	if err := Save(m.db, m.hosts, list); err != nil {
		return Host{}, err
	}
	m.hosts = list
	m.notify()
	return list[i], nil
}
