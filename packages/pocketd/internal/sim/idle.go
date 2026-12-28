package sim

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"pocketd/internal/proc"
)

const (
	// offAfter is how long nobody uses a device and no agent works before the emulators Zoes started are turned off.
	// They run without a window, so nothing else shows that one still holds gigabytes of memory.
	offAfter = 30 * time.Minute
	// offWait bounds turning one off: it saves its state first, and kills itself when that takes 20 seconds.
	offWait = time.Minute
)

// emulator is one that pocketd started.
type emulator struct {
	pid int
	avd string
}

// Used puts turning off idle emulators off. It is for use the page and tools don't see, as someone typing in a
// terminal; it takes no lock, so any callback may call it.
func (s *Service) Used() { s.used.Store(new(time.Now())) }

// TurnOffIdle turns off the emulators this pocketd started once they have gone unused for offAfter, until ctx ends.
// busy is whether something here may be using one without its page or tools, as an agent that runs adb does.
func (s *Service) TurnOffIdle(ctx context.Context, busy func() bool) {
	s.Used()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !s.unused(busy) {
			continue
		}
		if err := s.turnOff(ctx, busy); err != nil {
			log.Printf("sim: %v", err)
		}
		// One that didn't turn off is tried again after another idle spell, not every tick.
		s.Used()
	}
}

// unused is whether nothing has used a device for offAfter. Something using one now starts that time over.
func (s *Service) unused(busy func() bool) bool {
	if s.inUse() || busy() {
		s.Used()
		return false
	}
	return time.Since(*s.used.Load()) >= offAfter
}

// inUse is whether a device is open on a page, is the user's until they give it back, or has something done to it.
func (s *Service) inUse() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers > 0 {
		return true
	}
	for _, h := range s.holds {
		if h.taken || len(h.acts) > 0 {
			return true
		}
	}
	return false
}

// viewed counts the requests for a device that h answers, which a stream stays for as long as it is watched.
func (s *Service) viewed(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/devices/") {
			s.view(1)
			defer s.view(-1)
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Service) view(n int) {
	s.Used()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.viewers += n
}

// turnOff ends the emulators' own processes rather than ask adb to: adb knows them by a name another may share, and
// doesn't reach one that refuses this machine's key. They save their state on SIGTERM as they do when adb asks.
func (s *Service) turnOff(ctx context.Context, busy func() bool) error {
	ours, err := s.started()
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range ours {
		// Turning off the one before took a while.
		if !s.unused(busy) {
			break
		}
		s.end(e.pid)
		if err := s.gone(ctx, e); err != nil {
			errs = append(errs, err)
			continue
		}
		log.Printf("sim: turned off %s, unused for %s", e.avd, offAfter)
	}
	return errors.Join(errs...)
}

// gone waits for e to be off.
func (s *Service) gone(ctx context.Context, e emulator) error {
	ctx, cancel := context.WithTimeout(ctx, offWait)
	defer cancel()
	for {
		ours, err := s.started()
		if err != nil || !slices.Contains(ours, e) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s is still on after being told to turn off", e.avd)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// startedHere is the emulators that are pocketd's own children. One the user or an agent started has another parent,
// and an upgrade, which keeps pocketd's pid, keeps its children.
func startedHere() ([]emulator, error) { return emulatorsOf(os.Getpid()) }

func emulatorsOf(parent int) ([]emulator, error) {
	all, err := proc.Table()
	if err != nil {
		return nil, err
	}
	var out []emulator
	for _, e := range all {
		if e.Ppid != parent {
			continue
		}
		p, err := proc.Read(e.Pid)
		if err != nil {
			continue
		}
		if i := slices.Index(p.Argv, "-avd"); i >= 0 && i+1 < len(p.Argv) {
			out = append(out, emulator{e.Pid, p.Argv[i+1]})
		}
	}
	return out, nil
}
