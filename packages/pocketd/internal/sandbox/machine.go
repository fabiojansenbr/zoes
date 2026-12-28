package sandbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	"pocketd/internal/proto"
)

// Machine is an Instabox machine, which sessions share while it has room. It is saved before Instabox is asked for it.
type Machine struct {
	// ID is what Instabox is asked for it with, so asking again gives the same machine.
	ID   string
	Name string
	Size instabox.Size
	Kind instabox.Kind
	// Rate is dollars an hour, 0 for a plain machine, whose Size says.
	Rate float64
	// Asked is one the user made by hand, which outlives its sessions.
	Asked bool
	// Wait is one that may wait in line to be made.
	Wait bool
	// Up is when it was first seen running.
	Up   time.Time
	Host string
	// Lost is a create whose answer never came, or said nothing: the machine may be running.
	Lost bool
	// Ran is one a session was launched on, so it may hold work.
	Ran bool
	// Since is when its current run began, 0 while it is paused or nobody has asked.
	Since int64
	Used  time.Time
	// Work is everything on it that isn't on a remote, as last looked at; nil when nobody has looked since it last ran.
	Work *proto.SandboxWork
	// Kept is one idle long enough to delete, but for its Work.
	Kept bool
}

func (m *Machine) spec() instabox.Spec {
	return instabox.Spec{Size: m.Size, Kind: m.Kind, Wait: m.Wait}
}

func (m *Machine) hourly() float64 { return cmp.Or(m.Rate, m.Size.Hourly()) }

func (m *Machine) seats() int { return seatsOf(m.Kind, m.Size) }

func seatsOf(k instabox.Kind, z instabox.Size) int {
	if k.GPU != "" {
		return seatsPerGPU * k.Count
	}
	return seatsPerVCPU * z.VCPUs
}

const (
	seatsPerVCPU = 2
	// seatsPerGPU is fewer than its vCPUs would give, as agents on one GPU share its memory.
	seatsPerGPU = 4
	// fullMemory is the share of memory in use, and minDisk the bytes free, past which a machine takes no session.
	fullMemory = 0.8
	minDisk    = 3 << 30
	// openedWithin is how long a new session takes to show among its machine's agents.
	openedWithin = time.Minute
)

// ErrFull is a free account whose one machine has no room.
var ErrFull = errors.New("Your machine is full, and a Free Instabox account has one. Wait for an agent to finish, or upgrade at instabox.sh.")

type stand struct {
	id, name     string
	state        hosts.LinkState
	taken, seats int
	// plain is one Zoes may pick itself.
	plain bool
	// tight is one short of memory or disk.
	tight bool
	used  time.Time
}

func (s stand) room() bool {
	return s.taken < s.seats && !s.tight && s.state != hosts.StateFailed
}

// pick is where the next session goes when the user names no machine: the least busy plain one that is up or on its way,
// else the paused one used last, else a new one, or nowhere when the account has its only machine.
func pick(all []stand, free bool) (proto.SandboxAction, stand) {
	var up, paused *stand
	for i := range all {
		m := &all[i]
		switch {
		case !m.plain, !m.room():
		case m.state == hosts.StateAsleep:
			if paused == nil || m.used.After(paused.used) {
				paused = m
			}
		case up == nil || m.taken*up.seats < up.taken*m.seats:
			up = m
		}
	}
	switch {
	case up != nil:
		return proto.SandboxJoin, *up
	case paused != nil:
		return proto.SandboxWake, *paused
	case free && len(all) > 0:
		return proto.SandboxFull, all[0]
	}
	return proto.SandboxMake, stand{}
}

// stands is every machine that is there or being made; s.mu is held.
func (s *Service) stands() []stand {
	links := map[string]hosts.LinkState{}
	for _, e := range s.Machines.List() {
		links[e.ID] = e.Link.State
	}
	var out []stand
	for _, m := range s.machines {
		if s.going[m.ID] || !s.exists(m) {
			continue
		}
		at := stand{id: m.ID, name: m.Name, state: hosts.StateWaking, seats: m.seats(), plain: m.Kind == instabox.Kind{}, tight: s.tight[m.ID], used: m.Used}
		var heard time.Time
		if m.Host != "" {
			if state, ok := links[m.Host]; ok {
				at.state = state
			} else {
				at.state = hosts.StateFailed
			}
			at.taken, heard = s.Machines.Working(m.Host)
		} else if m.Lost && !m.Asked {
			at.state = hosts.StateFailed
		}
		for _, sb := range s.on(m.ID) {
			if sb.State == proto.SandboxStarting || sb.State == proto.SandboxStarted && sb.Opened.After(heard) && time.Since(sb.Opened) < openedWithin {
				at.taken++
			}
		}
		out = append(out, at)
	}
	return out
}

// exists is whether m is or may be on Instabox, or is being made; s.mu is held.
func (s *Service) exists(m *Machine) bool {
	return m.Host != "" || m.Lost || m.Asked || slices.ContainsFunc(s.on(m.ID), func(sb *Sandbox) bool { return sb.State == proto.SandboxStarting })
}

// seat is the machine for one more session, saved when it is a new one; s.mu is held.
func (s *Service) seat(size instabox.Size) (*Machine, error) {
	action, at := pick(s.stands(), s.free)
	switch action {
	case proto.SandboxFull:
		return nil, ErrFull
	case proto.SandboxMake:
		return s.add(Machine{Size: size})
	}
	return s.machine(at.id), nil
}

// add names and saves a new machine; s.mu is held.
func (s *Service) add(m Machine) (*Machine, error) {
	m.ID, m.Name, m.Used = newID(), s.freeName(), time.Now()
	if err := s.saveMachine(&m); err != nil {
		return nil, err
	}
	s.machines = append(s.machines, &m)
	return &m, nil
}

// freeName is the first zoes-N neither a machine nor a host has; s.mu is held.
func (s *Service) freeName() string {
	var taken []string
	for _, m := range s.machines {
		if s.exists(m) {
			taken = append(taken, m.Name)
		}
	}
	for _, e := range s.Machines.List() {
		taken = append(taken, e.Name)
	}
	for n := 1; ; n++ {
		if name := fmt.Sprintf("zoes-%d", n); !slices.Contains(taken, name) {
			return name
		}
	}
}

// machine is nil for one that is gone; s.mu is held.
func (s *Service) machine(id string) *Machine {
	if i := slices.IndexFunc(s.machines, func(m *Machine) bool { return m.ID == id }); i >= 0 {
		return s.machines[i]
	}
	return nil
}

// on is called with s.mu held.
func (s *Service) on(id string) []*Sandbox {
	var out []*Sandbox
	for _, sb := range s.all {
		if sb.Machine == id {
			out = append(out, sb)
		}
	}
	return out
}

func (s *Service) getMachine(id string) (Machine, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.machine(id); m != nil {
		return *m, true
	}
	return Machine{}, false
}

// changeMachine saves what f does to the machine and tells everyone.
func (s *Service) changeMachine(id string, f func(*Machine)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.machine(id)
	if m == nil {
		return ErrUnknown
	}
	next := *m
	f(&next)
	if err := s.saveMachine(&next); err != nil {
		return err
	}
	*m = next
	for _, sb := range s.on(id) {
		s.feed.Publish(proto.NewSandboxUpdate("", s.wire(sb)))
	}
	s.tellMachines()
	return nil
}

func (s *Service) saveMachine(m *Machine) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO sandbox_machines (id, saved) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET saved = excluded.saved`, m.ID, string(raw))
	return err
}

// tidy forgets the machine once no session is on it and Instabox has none; s.mu is held.
func (s *Service) tidy(id string) {
	m := s.machine(id)
	if m == nil || len(s.on(id)) > 0 || m.Host != "" || m.Lost || m.Asked {
		return
	}
	_, err := s.db.Exec(`DELETE FROM sandbox_machines WHERE id = ?`, id)
	logged("forget the machine", err)
	s.drop(id)
}

// drop is called with s.mu held.
func (s *Service) drop(id string) {
	s.machines = slices.DeleteFunc(s.machines, func(m *Machine) bool { return m.ID == id })
	delete(s.tight, id)
	delete(s.sent, id)
	delete(s.unreached, id)
	delete(s.roused, id)
}

// remove deletes the machine, asking Instabox for it first when nobody knows whether there is one.
func (s *Service) remove(m Machine) error {
	if m.Host == "" && m.Lost {
		host, err := s.Machines.CreateSandbox(context.Background(), m.ID, m.Name, m.spec(), func(error) {})
		if instabox.NoneMade(err) {
			return nil
		} else if err != nil {
			return err
		}
		m.Host = host
	}
	if m.Host == "" {
		return nil
	}
	if err := s.Machines.Remove(m.Host, false); err != nil && !errors.Is(err, hosts.ErrUnknown) {
		return err
	}
	return nil
}

// abandon removes a machine made after its sessions were closed. One that can't be is on record again, since a look
// deletes only what is.
func (s *Service) abandon(m Machine) {
	err := s.remove(m)
	if err == nil {
		return
	}
	logged("remove", err)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine(m.ID) != nil {
		return
	}
	logged("keep the machine", s.saveMachine(&m))
	s.machines = append(s.machines, &m)
	s.tellMachines()
}

// end deletes a machine already marked going, then has settle save what becomes of its sessions; s.mu is held but for
// the calls to Instabox.
func (s *Service) end(id string, settle func() error) error {
	defer func() { delete(s.going, id); s.tellMachines() }()
	for m := s.machine(id); m != nil; {
		gone := *m
		s.mu.Unlock()
		err := s.remove(gone)
		s.mu.Lock()
		if err != nil {
			return err
		}
		// Its create may have given a machine meanwhile.
		if m = s.machine(id); m == nil || m.Host == gone.Host && m.Lost == gone.Lost {
			break
		}
	}
	if err := settle(); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM sandbox_machines WHERE id = ?`, id)
	s.drop(id)
	return err
}

// hold waits for the turn at key; the func it returns gives the turn back.
func (s *Service) hold(ctx context.Context, key string) (func(), error) {
	s.mu.Lock()
	turn := s.turns[key]
	if turn == nil {
		turn = make(chan struct{}, 1)
		s.turns[key] = turn
	}
	s.mu.Unlock()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// MachineList is every machine, and what the next session would do.
func (s *Service) MachineList() proto.SandboxMachines {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.machineList()
}

func (s *Service) machineList() proto.SandboxMachines {
	all := s.stands()
	out := make([]proto.SandboxMachine, len(all))
	for i, at := range all {
		m := s.machine(at.id)
		e, _ := s.entry(m.Host)
		work := m.Work
		if m.Up.IsZero() && !m.Ran {
			work = &proto.SandboxWork{}
		}
		out[i] = proto.SandboxMachine{ID: m.ID, HostID: m.Host, Name: m.Name, OS: m.Kind.OS, GPU: m.Kind.GPU, GPUs: m.Kind.Count, VCPUs: m.Size.VCPUs, MemMiB: m.Size.MemMiB, Hourly: m.hourly(),
			Seats: at.seats, Working: min(at.taken, at.seats), Paused: at.state == hosts.StateAsleep, Starting: at.state == hosts.StateWaking, Failed: at.state == hosts.StateFailed, Queue: e.Link.Queue, Stays: m.Asked, Work: work, Kept: m.Kept}
	}
	action, at := pick(all, s.free)
	next, name := proto.SandboxNext{Action: action, Name: at.name}, s.freeName()
	if action == proto.SandboxMake {
		next.Name = name
	}
	return proto.NewSandboxMachines(out, next, name)
}

// tellMachines publishes the list when it isn't the one last told; s.mu is held.
func (s *Service) tellMachines() {
	list := s.machineList()
	raw, err := json.Marshal(list)
	if err == nil && string(raw) != s.told {
		s.told = string(raw)
		s.feed.Publish(list)
	}
}
