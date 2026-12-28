// Package sandbox runs sessions on cloud machines it makes: it finds each a machine with room, pauses a machine when
// idle, and deletes it once it is done with.
package sandbox

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/hub"
	"pocketd/internal/instabox"
	"pocketd/internal/move"
	"pocketd/internal/proto"
	"pocketd/internal/sysstat"
)

// Machines is what the service does with hosts; "" is this one.
type Machines interface {
	CreateSandbox(ctx context.Context, key, name string, spec instabox.Spec, failed func(error)) (string, error)
	List() []hosts.Entry
	Changed() <-chan struct{}
	LastUsed(id string) time.Time
	Rouse(id string) error
	// Sleep pauses it, or with stop shuts it down.
	Sleep(ctx context.Context, id string, stop bool) error
	// LeaveLine gives up its place in line, and says whether that was to be made, so it is gone.
	LeaveLine(ctx context.Context, id string) (fresh bool, err error)
	Remove(id string, uninstall bool) error
	Run(ctx context.Context, id, command string, stdin []byte) error
	Host(ctx context.Context, id string) (*move.Host, error)
	Projects(ctx context.Context, id string) ([]string, error)
	Open(ctx context.Context, id, key string, spec proto.LaunchSpec) (string, error)
	// Close ends a session, and Folder is where it works.
	Close(ctx context.Context, agent string) error
	Folder(ctx context.Context, agent string) (string, error)
	Agents(ctx context.Context, id string) ([]proto.AgentSummary, error)
	DeleteWorktree(ctx context.Context, id, path string, sessions []string, d hosts.Deletion) error
	// Sent is each agent at work there that this pocketd launched, and "" for one still starting.
	Sent(id string) ([]string, error)
	// Working is how many agents were working or waiting on the user when the host last said, and when that was.
	Working(id string) (int, time.Time)
	Stats(ctx context.Context, id string) (sysstat.Stats, error)
}

// Sandbox is one session on a machine, from the request that started it until it is closed.
type Sandbox struct {
	ID    string
	State string
	// Step is where a start is, and where a failed one goes on from.
	Step         string
	Reason, Code string
	// Attempt keeps a retry of a launch that failed from getting the old answer again.
	Attempt int
	// Unheard is a failed launch whose answer never came, so it may have made its session.
	Unheard bool
	Spec    proto.LaunchSpec
	Machine string
	// Chosen is one the user picked the machine of.
	Chosen bool
	// Tree is the project's folder on the machine, and Place the session's own worktree.
	Tree, Place string
	// Pushed is the branch its worktree was last seen on, "" when no remote has it.
	Pushed string
	Agent  string
	Opened time.Time
	// Work is what its worktree holds that isn't on a remote, as Machine.Work is.
	Work *proto.SandboxWork
}

type Service struct {
	Store    *Store
	Machines Machines
	// Dir is where the pocketd home is on a sandbox, under its user's.
	Dir string
	// API is Instabox's address, and GitHub its API's.
	API, GitHub string
	// Env is the user's login environment, for the sign-ins.
	Env func() []string

	db   *sql.DB
	feed *hub.Hub
	mu   sync.Mutex
	ctx  context.Context
	// all and machines are in the order started.
	all      []*Sandbox
	machines []*Machine
	// free is an account with room for one machine, as Instabox last said.
	free bool
	// told is the machine list last published.
	told string
	// jobs is each start under way, and closing each session being closed.
	jobs    map[string]context.CancelFunc
	closing map[string]bool
	// going is each machine being deleted, which takes no session.
	going map[string]bool
	turns map[string]chan struct{}
	// tight is each machine short of memory or disk, sent the sign-ins each has, sending those being sent some, roused
	// when each was last woken for a look, or a Mac looked at, and unreached how many looks in a row couldn't reach it.
	tight     map[string]bool
	sent      map[string]string
	sending   map[string]bool
	roused    map[string]time.Time
	unreached map[string]int
	signin    *signin
}

func Open(db *sql.DB, machines Machines, api, dir string, env func() []string) (*Service, error) {
	s := &Service{Store: NewStore(db), Machines: machines, API: api, GitHub: GitHubAPI, Dir: dir, Env: env, db: db, feed: hub.New(), jobs: map[string]context.CancelFunc{}, closing: map[string]bool{},
		going: map[string]bool{}, turns: map[string]chan struct{}{}, tight: map[string]bool{}, sent: map[string]string{}, sending: map[string]bool{}, roused: map[string]time.Time{}, unreached: map[string]int{}}
	var err error
	if s.machines, err = load[Machine](db, "sandbox_machines"); err != nil {
		return nil, err
	}
	s.all, err = load[Sandbox](db, "sandboxes")
	return s, err
}

func load[T any](db *sql.DB, table string) ([]*T, error) {
	rows, err := db.Query(`SELECT saved FROM ` + table + ` ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*T
	for rows.Next() {
		var raw []byte
		v := new(T)
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Run goes on with the starts a restart cut short, then looks after the machines until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	for _, m := range slices.Clone(s.machines) {
		s.tidy(m.ID)
	}
	for _, sb := range s.all {
		if sb.State == proto.SandboxStarting {
			s.goOn(sb.ID)
		}
	}
	s.mu.Unlock()
	go s.follow(ctx)
	go s.Account(ctx, "")
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.look(ctx, time.Now())
		}
	}
}

// follow sends the sign-ins to each machine as it connects, and tells of what changes there.
func (s *Service) follow(ctx context.Context) {
	for {
		changed := s.Machines.Changed()
		s.mu.Lock()
		s.tellMachines()
		s.mu.Unlock()
		s.sendAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

func (s *Service) Subscribe() (<-chan []byte, func()) { return s.feed.Subscribe() }

func (s *Service) Publish(msg any) { s.feed.Publish(msg) }

func (s *Service) List() proto.SandboxList {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked()
}

func (s *Service) listLocked() proto.SandboxList {
	out := make([]proto.Sandbox, len(s.all))
	for i, sb := range s.all {
		out[i] = s.wire(sb)
	}
	return proto.NewSandboxList(out)
}

// wire is sb as clients see it; s.mu is held.
func (s *Service) wire(sb *Sandbox) proto.Sandbox {
	out := proto.Sandbox{RequestID: sb.ID, State: sb.State, Step: sb.Step, Reason: sb.Reason, Code: sb.Code, AgentID: sb.Agent, Project: sb.Spec.Project, Folder: sb.Tree, Worktree: sb.Place, Provider: sb.Spec.Provider,
		Prompt: sb.Spec.Prompt, Work: sb.Work}
	if n := sb.Spec.Checkout.New; n != nil {
		out.Branch = cmp.Or(n.Branch, n.Name)
		if sb.State == proto.SandboxDeleted {
			// The name was a placeholder, or its branch went with the machine.
			out.Branch = cmp.Or(sb.Pushed, n.Branch)
		}
	}
	m := s.machine(sb.Machine)
	if m == nil {
		return out
	}
	out.HostID, out.Machine, out.VCPUs, out.MemMiB, out.Hourly, out.Since = m.Host, m.Name, m.Size.VCPUs, m.Size.MemMiB, m.hourly(), m.Since
	on := s.on(m.ID)
	if len(on) == 1 && !m.Asked {
		// Closing it deletes the machine, with whatever else is there.
		out.Work = m.Work
	}
	holds := func(sb *Sandbox) bool { return sb.Work != nil && *sb.Work != proto.SandboxWork{} }
	out.Kept = m.Kept && (holds(sb) || !slices.ContainsFunc(on, holds))
	return out
}

func (s *Service) find(id string) *Sandbox {
	if i := slices.IndexFunc(s.all, func(sb *Sandbox) bool { return sb.ID == id }); i >= 0 {
		return s.all[i]
	}
	return nil
}

func (s *Service) Get(id string) (Sandbox, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sb := s.find(id); sb != nil {
		return *sb, true
	}
	return Sandbox{}, false
}

// ErrUnknown is a sandbox that isn't there, or no longer.
var ErrUnknown = errors.New("That sandbox is gone")

var errInUse = errors.New("An agent sent from another chat is still working on its machine, which goes with this session. Stop it or let it finish first.")

// change saves what f does to the sandbox and tells everyone.
func (s *Service) change(id string, f func(*Sandbox)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sb := s.find(id)
	if sb == nil {
		return ErrUnknown
	}
	next := *sb
	f(&next)
	if err := s.save(&next); err != nil {
		return err
	}
	*sb = next
	s.feed.Publish(proto.NewSandboxUpdate("", s.wire(sb)))
	s.tellMachines()
	return nil
}

func (s *Service) save(sb *Sandbox) error {
	raw, err := json.Marshal(sb)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO sandboxes (id, saved) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET saved = excluded.saved`, sb.ID, string(raw))
	return err
}

// forget drops the session; s.mu is held.
func (s *Service) forget(id string) error {
	sb := s.find(id)
	if sb == nil {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM sandboxes WHERE id = ?`, id); err != nil {
		return err
	}
	s.all = slices.DeleteFunc(s.all, func(sb *Sandbox) bool { return sb.ID == id })
	s.tidy(sb.Machine)
	s.feed.Publish(s.listLocked())
	s.tellMachines()
	return nil
}

// Start runs spec, whose project is a folder here, as a session on the machine whose id is on, or for "" on a plain one
// with room, making one when none has. The same id again is the same start.
func (s *Service) Start(id string, spec proto.LaunchSpec, on string) error {
	a := s.Store.Load()
	switch {
	case a.Key == "":
		return hosts.ErrNoSandboxAccount
	case spec.Provider == "claude" && a.Claude == "":
		return errors.New("Sign in to Claude Code in Settings › Sandboxes first")
	case spec.Checkout.New == nil:
		return errors.New("A sandbox starts on a new worktree")
	}
	// An account names a login on this machine.
	spec.Account = ""
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.find(id) != nil {
		return nil
	}
	seat := func() (*Machine, error) { return s.seat(a.Size) }
	if on != "" {
		seat = func() (*Machine, error) { return s.seatOn(on) }
	}
	m, err := seat()
	if err != nil {
		return err
	}
	sb := &Sandbox{ID: id, State: proto.SandboxStarting, Step: proto.SandboxCreating, Spec: spec, Machine: m.ID, Chosen: on != ""}
	if err := s.save(sb); err != nil {
		s.tidy(m.ID)
		return err
	}
	s.all = append(s.all, sb)
	s.feed.Publish(proto.NewSandboxUpdate("", s.wire(sb)))
	s.tellMachines()
	s.goOn(id)
	return nil
}

// Retry goes on with a failed start from the step that failed, on another machine when its own was never made.
func (s *Service) Retry(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sb := s.find(id)
	if sb == nil {
		return ErrUnknown
	}
	if sb.State != proto.SandboxFailed {
		return errors.New("This sandbox hasn't failed")
	}
	if s.closing[id] || s.going[sb.Machine] {
		return ErrUnknown
	}
	next, old := *sb, sb.Machine
	next.State, next.Reason, next.Code = proto.SandboxStarting, "", ""
	if m := s.machine(old); m == nil || m.Host == "" && !m.Lost && !m.Asked {
		if sb.Chosen {
			return errMachineGone
		}
		m, err := s.seat(s.Store.Load().Size)
		if err != nil {
			return err
		}
		next.Machine = m.ID
	}
	if err := s.save(&next); err != nil {
		return err
	}
	*sb = next
	if old != sb.Machine {
		s.tidy(old)
	}
	s.feed.Publish(proto.NewSandboxUpdate("", s.wire(sb)))
	s.tellMachines()
	s.goOn(id)
	return nil
}

// Delete closes the session: its worktree goes, or the whole machine when no other session is on it. One whose machine
// is already deleted is forgotten.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sb := s.find(id)
	if sb == nil || s.closing[id] {
		return ErrUnknown
	}
	if s.going[sb.Machine] {
		return errors.New("Its machine is being deleted")
	}
	s.closing[id] = true
	defer func() {
		delete(s.closing, id)
		// One that couldn't be closed goes on with its start.
		if sb := s.find(id); sb != nil && sb.State == proto.SandboxStarting {
			s.goOn(id)
		}
	}()
	if stop := s.jobs[id]; stop != nil {
		stop()
	}
	if s.machine(sb.Machine) == nil {
		return s.forget(id)
	}
	if own := s.on(sb.Machine); !s.machine(sb.Machine).Asked && !slices.ContainsFunc(own, func(sb *Sandbox) bool { return !s.closing[sb.ID] }) {
		if err := s.inUse(s.machine(sb.Machine), own); err != nil {
			return err
		}
		s.going[sb.Machine] = true
		on := sb.Machine
		return s.end(on, func() error { return s.forgetAll(on) })
	}
	gone := *sb
	s.mu.Unlock()
	err := s.leave(ctx, gone)
	s.mu.Lock()
	// Another's close may have taken the whole machine meanwhile.
	if err != nil && s.find(id) != nil {
		return err
	}
	return s.forget(id)
}

// inUse is errInUse while an agent sent from another chat, none of own, works on the machine; s.mu is held.
func (s *Service) inUse(m *Machine, own []*Sandbox) error {
	// A broken one never says its agents are done, and a paused one runs none.
	e, ok := s.entry(m.Host)
	if !ok || e.Link.State == hosts.StateFailed || e.Link.State == hosts.StateAsleep {
		return nil
	}
	sent, err := s.Machines.Sent(e.ID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(sent, func(agent string) bool {
		return agent == "" || !slices.ContainsFunc(own, func(sb *Sandbox) bool { return sb.Agent == agent })
	}) {
		return errInUse
	}
	return nil
}

// goOn runs the start's job unless it runs already; s.mu is held.
func (s *Service) goOn(id string) {
	if s.ctx == nil || s.jobs[id] != nil || s.closing[id] {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.jobs[id] = cancel
	go func() {
		s.start(ctx, id)
		cancel()
		s.mu.Lock()
		delete(s.jobs, id)
		// A retry that came while this one was ending waits for it.
		if sb := s.find(id); sb != nil && sb.State == proto.SandboxStarting && s.ctx.Err() == nil {
			s.goOn(id)
		}
		s.mu.Unlock()
	}()
}

func (s *Service) entry(host string) (hosts.Entry, bool) {
	all := s.Machines.List()
	if i := slices.IndexFunc(all, func(e hosts.Entry) bool { return e.ID == host }); i >= 0 {
		return all[i], true
	}
	return hosts.Entry{}, false
}

func newID() string { return strings.ToLower(rand.Text()) }

func logged(what string, err error) {
	if err != nil {
		log.Printf("sandbox: %s: %v", what, err)
	}
}
