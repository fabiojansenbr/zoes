package hosts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketd/internal/boat"
	"pocketd/internal/idlestop"
)

var (
	ErrNoBoat  = errors.New("Sign in with Boat first")
	ErrNotBoat = errors.New("That host isn't a Boat machine")
)

const (
	// wakeWithin bounds a sandbox's start: Boat says about a minute.
	wakeWithin = 5 * time.Minute
	// asleepCheck is how often an asleep host looks again, in case its sandbox was started some other way.
	asleepCheck = time.Minute
	// installWithin bounds a new machine's wait for ssh before its install.
	installWithin = 10 * time.Minute
	// IdleMinutes is how long a Boat machine's pocketd waits with nothing running before it stops the machine.
	IdleMinutes = 3
)

func (m *Manager) boatClient() *boat.Client {
	if m.Boat == nil {
		return nil
	}
	return m.Boat()
}

// CreateBoat starts a Boat sandbox named name and adds it as a host, then installs pocketd there once ssh reaches it;
// progress gives the install's progress callback for the new host's id.
func (m *Manager) CreateBoat(ctx context.Context, name, size string, progress func(id string) func(Progress)) (Entry, error) {
	c := m.boatClient()
	if c == nil {
		return Entry{}, ErrNoBoat
	}
	// Boat may make the sandbox after the request gave up; it then runs untracked, so the create isn't cut short.
	sb, err := c.Create(context.WithoutCancel(ctx), name, size)
	if err != nil {
		return Entry{}, err
	}
	m.mu.Lock()
	// The sandbox id stands in for its address until its first connect asks Boat for one.
	h := New(Target{Kind: KindAddress, Addr: sb.ID, Port: 22, User: "user"}, m.taken())
	h.Name, h.Boat = cmp.Or(name, sb.ID), sb.ID
	list := append(slices.Clone(m.hosts), h)
	if err := Save(m.db, m.hosts, list); err != nil {
		m.mu.Unlock()
		c.Delete(context.Background(), sb.ID)
		return Entry{}, err
	}
	m.hosts = list
	m.links[h.ID] = Link{State: StateWaking}
	m.awake[h.ID] = true
	m.creating[h.ID] = true
	m.notify()
	m.mu.Unlock()
	m.boatKey(ctx, h.ID)
	m.mu.Lock()
	m.supervise(h.ID)
	e := m.entry(h)
	m.mu.Unlock()
	go m.installWhenReachable(h.ID, progress(h.ID))
	return e, nil
}

// installWhenReachable waits for ssh to reach the new machine and find no pocketd, then leaves boat.json there and
// installs pocketd.
func (m *Manager) installWhenReachable(id string, on func(Progress)) {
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
		link := m.links[id]
		m.mu.Unlock()
		switch {
		case !ok || link.State == StateOnline:
			return
		case link.Failure == FailNotRunning:
			m.mu.Lock()
			dist := m.dist
			m.mu.Unlock()
			if err := m.Install(id, false, dist, on); err != nil {
				on(Progress{Kind: ProgressError, Text: message(err, h.Name)})
			}
			return
		}
		select {
		case <-changed:
		case <-deadline:
			on(Progress{Kind: ProgressError, Text: h.Name + " didn't start in time. Try again from its menu."})
			return
		}
	}
}

// UseDist says where a dev build's pocketd archives are, for the installs on Boat machines pocketd starts itself.
func (m *Manager) UseDist(dir string) {
	if dir == "" {
		return
	}
	m.mu.Lock()
	m.dist = dir
	m.mu.Unlock()
}

// reinstallBoat puts pocketd back on a Boat machine found without it, unless its create or another install will.
func (m *Manager) reinstallBoat(id string) {
	m.mu.Lock()
	skip, dist := m.creating[id] || m.installs[id], m.dist
	m.mu.Unlock()
	if !skip {
		m.Install(id, false, dist, func(Progress) {})
	}
}

// writeBoatJSON leaves the idle config on a Boat machine, without which its pocketd never stops it.
func (m *Manager) writeBoatJSON(ctx context.Context, h Host) error {
	cfg, _ := json.Marshal(idlestop.Config{Sandbox: h.Boat, IdleMinutes: IdleMinutes})
	dir := `"$HOME"/` + m.paths.RemoteDir
	_, _, code, err := m.run(ctx, h, "mkdir -p "+dir+" && cat > "+dir+"/boat.json", cfg)
	if err == nil && code != 0 {
		err = fmt.Errorf("Couldn't write boat.json (exit %d)", code)
	}
	return err
}

// Wake starts the host's sandbox if it is stopped and connects to it.
func (m *Manager) Wake(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.hostLocked(id)
	switch {
	case !ok:
		return ErrUnknown
	case h.Boat == "":
		return ErrNotBoat
	}
	m.awake[id] = true
	if s := m.sups[id]; s != nil {
		s.retry()
	}
	return nil
}

// woken wakes the host and waits, wakeWithin at most, for its link; nil when it doesn't come up or can't.
func (m *Manager) woken(ctx context.Context, id string) *remote {
	m.mu.Lock()
	asleep := m.links[id].State == StateAsleep
	m.mu.Unlock()
	if m.boatClient() == nil || asleep && m.Wake(id) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, wakeWithin)
	defer cancel()
	for {
		m.mu.Lock()
		r := m.remotes[id]
		_, ok := m.hostLocked(id)
		m.mu.Unlock()
		if r != nil || !ok {
			return r
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Sleep stops the host's sandbox now; it stays asleep until Wake.
func (m *Manager) Sleep(ctx context.Context, id string) error {
	h, ok := m.host(id)
	switch {
	case !ok:
		return ErrUnknown
	case h.Boat == "":
		return ErrNotBoat
	}
	c := m.boatClient()
	if c == nil {
		return ErrNoBoat
	}
	m.mu.Lock()
	delete(m.awake, id)
	m.mu.Unlock()
	if err := c.Stop(ctx, h.Boat); err != nil {
		return err
	}
	return m.Retry(id)
}

// deleteSandbox removes a Boat host's sandbox for good; a host that isn't one has none.
func (m *Manager) deleteSandbox(ctx context.Context, h Host) error {
	if h.Boat == "" {
		return nil
	}
	c := m.boatClient()
	if c == nil {
		return ErrNoBoat
	}
	return c.Delete(ctx, h.Boat)
}

// boatAwake is h at its sandbox's address once the sandbox runs, resuming it if Wake asked. A stopped sandbox nobody
// asked to wake ends the connect as asleep.
func (s *supervisor) boatAwake(ctx context.Context, h Host) (Host, end, Failure) {
	m := s.m
	c := m.boatClient()
	if c == nil {
		return h, endFailed, FailOther
	}
	deadline := time.Now().Add(wakeWithin)
	resumed := false
	for {
		sb, err := c.Get(ctx, h.Boat)
		if ctx.Err() != nil {
			return h, endStop, ""
		}
		if err != nil {
			return h, endFailed, FailOther
		}
		switch sb.State() {
		case boat.Failed:
			return h, endFailed, FailOther
		case boat.Stopped:
			m.mu.Lock()
			wanted := m.awake[s.id]
			m.mu.Unlock()
			if !wanted {
				return h, endAsleep, ""
			}
			// A sandbox still archiving refuses a resume; the next look tries again.
			if !resumed && c.Resume(ctx, h.Boat) == nil {
				resumed = true
			}
		case boat.Running:
			reached, err := s.authorize(ctx, c, h)
			if err == nil {
				m.mu.Lock()
				delete(m.awake, s.id)
				m.mu.Unlock()
				return reached, endReached, ""
			}
			if !boat.NotReady(err) {
				return h, endFailed, FailOther
			}
		}
		m.report(s, Link{State: StateWaking})
		if time.Now().After(deadline) {
			return h, endFailed, FailTimedOut
		}
		if e, _ := next(ctx, s.events, 0, m.boatPoll); e.kind == evStop {
			return h, endStop, ""
		}
	}
}

// authorize gives the host's key to the sandbox, pins the host key Boat reports, and points the host at the sandbox's
// address: all three change each time it wakes.
func (s *supervisor) authorize(ctx context.Context, c *boat.Client, h Host) (Host, error) {
	m := s.m
	key, err := m.boatKey(ctx, h.ID)
	if err != nil {
		return h, err
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		return h, err
	}
	a, err := c.Authorize(ctx, h.Boat, public)
	if err != nil {
		return h, err
	}
	addr, port, err := a.Address()
	if err != nil {
		return h, err
	}
	if a.HostKey == "" || strings.ContainsAny(a.HostKey, "\r\n") {
		return h, errors.New("boat: bad host key")
	}
	known := addr
	if port != 22 {
		known = "[" + addr + "]:" + strconv.Itoa(port)
	}
	if err := os.WriteFile(m.paths.KnownHosts(h.ID), []byte(known+" "+a.HostKey+"\n"), 0o600); err != nil {
		return h, err
	}
	return m.setBoatTarget(h.ID, Target{Kind: KindAddress, Addr: addr, Port: port, User: a.User})
}

// boatKey is the key a Boat host signs in with, made the first time.
func (m *Manager) boatKey(ctx context.Context, id string) (string, error) {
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

// setBoatTarget saves where a Boat host's sandbox is now, without the reconnect Edit makes: its supervisor asked.
func (m *Manager) setBoatTarget(id string, t Target) (Host, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.index(id)
	if i < 0 {
		return Host{}, ErrUnknown
	}
	if err := Valid(t); err != nil {
		return Host{}, err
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
