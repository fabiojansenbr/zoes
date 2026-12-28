package sandbox

import (
	"context"
	"errors"
	"slices"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
)

var (
	errMachineGone = errors.New("That machine is gone. Pick another.")
	errMachineFull = errors.New("That machine has no room. Wait for an agent to finish, or pick another.")
	errHasSessions = errors.New("Close its sessions first")
	errOneMachine  = errors.New("A Free Instabox account has one machine. Delete it first, or upgrade at instabox.sh.")
)

// Make makes a machine the user asked for by hand and gives it once Instabox has it, before it runs.
func (s *Service) Make(ctx context.Context, spec instabox.Spec) (Machine, error) {
	c := s.Store.Client(s.API)
	if c == nil {
		return Machine{}, hosts.ErrNoSandboxAccount
	}
	m := Machine{Size: spec.Size, Kind: spec.Kind, Wait: spec.Wait, Asked: true}
	if spec.Kind != (instabox.Kind{}) {
		offers, err := c.Offers(ctx)
		if err != nil {
			return Machine{}, err
		}
		i := slices.IndexFunc(offers, func(o instabox.Offer) bool {
			if o.GPU != "" {
				return o.GPU == spec.GPU && slices.Contains(o.Counts, spec.Count)
			}
			return o.Kind == spec.Kind && o.Size == spec.Size
		})
		if i < 0 {
			return Machine{}, errors.New("Instabox doesn't offer that machine any more. Pick another.")
		}
		n := max(spec.Count, 1)
		m.Size, m.Rate = instabox.Size{VCPUs: offers[i].VCPUs * n, MemMiB: offers[i].MemMiB * n}, offers[i].Hourly*float64(n)
	}
	s.mu.Lock()
	if s.free && s.anyLeft() {
		s.mu.Unlock()
		return Machine{}, errOneMachine
	}
	// Until Instabox answers, it may have made one.
	m.Lost = true
	made, err := s.add(m)
	if err != nil {
		s.mu.Unlock()
		return Machine{}, err
	}
	m = *made
	s.mu.Unlock()
	release, err := s.hold(ctx, m.ID)
	if err != nil {
		return Machine{}, err
	}
	defer release()
	_, _, err = s.order(ctx, m)
	if instabox.NoneMade(err) || instabox.Refused(err) || errors.Is(err, hosts.ErrNoSandboxAccount) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if m := s.machine(m.ID); m != nil {
			m.Asked, m.Lost = false, false
			s.tidy(m.ID)
			s.tellMachines()
		}
		return Machine{}, err
	}
	// Whether an answer that was lost made one is asked again at each look.
	logged("make", err)
	return m, nil
}

// orderAgain asks for a machine made by hand whose answer never came. One Instabox turned down is gone.
func (s *Service) orderAgain(ctx context.Context, m Machine) error {
	release, err := s.hold(ctx, m.ID)
	if err != nil {
		return err
	}
	defer release()
	if at, ok := s.getMachine(m.ID); !ok || at.Host != "" {
		return nil
	}
	if _, _, err = s.order(ctx, m); instabox.NoneMade(err) {
		return s.deleted(m.ID, err.Error())
	}
	return err
}

// LeaveLine gives up a machine's wait for a GPU or a Mac: one that ran before goes back to sleep with its files, and one
// that never did is gone.
func (s *Service) LeaveLine(ctx context.Context, id string) error {
	s.mu.Lock()
	m := s.there(id)
	if m == nil {
		s.mu.Unlock()
		return errMachineGone
	}
	host, held := m.Host, s.busy(id) || m.Up.IsZero() && len(s.on(id)) > 0
	s.mu.Unlock()
	if held {
		return errHasSessions
	}
	fresh, err := s.Machines.LeaveLine(ctx, host)
	if err != nil || !fresh {
		return err
	}
	return s.DeleteMachine(id)
}

// DeleteMachine deletes a machine no session is on.
func (s *Service) DeleteMachine(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.there(id)
	switch {
	case m == nil:
		return errMachineGone
	case len(s.on(m.ID)) > 0:
		return errHasSessions
	}
	if err := s.inUse(m, nil); err != nil {
		return err
	}
	s.going[m.ID] = true
	s.tellMachines()
	return s.end(m.ID, func() error { return nil })
}

// there is the machine, nil when it is gone or going; s.mu is held.
func (s *Service) there(id string) *Machine {
	if m := s.machine(id); m != nil && s.exists(m) && !s.going[id] {
		return m
	}
	return nil
}

// seatOn is the machine for one more session; s.mu is held.
func (s *Service) seatOn(id string) (*Machine, error) {
	m := s.there(id)
	if m == nil {
		return nil, errMachineGone
	}
	all := s.stands()
	at := all[slices.IndexFunc(all, func(at stand) bool { return at.id == m.ID })]
	switch {
	case at.state == hosts.StateFailed:
		return nil, errors.New("Zoes can't reach that machine. Pick another.")
	case !at.room():
		return nil, errMachineFull
	}
	return m, nil
}
