package idlestop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// clock is a time the test moves; each tick of the watchdog reads it.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func run(t *testing.T, busy *atomic.Bool, stop func(context.Context) error) (*Watchdog, *clock, <-chan struct{}) {
	t.Helper()
	c := &clock{now: time.Unix(1000, 0)}
	w := &Watchdog{Busy: busy.Load, Idle: 3 * time.Minute, Every: time.Millisecond, Stop: stop, Now: c.Now}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	time.Sleep(5 * time.Millisecond)
	return w, c, done
}

func settle() { time.Sleep(20 * time.Millisecond) }

func TestAMachineStopsOnlyAfterItsIdleSpellAndNeverWhileBusy(t *testing.T) {
	var busy atomic.Bool
	var stops atomic.Int32
	busy.Store(true)
	_, c, done := run(t, &busy, func(context.Context) error { stops.Add(1); return nil })
	c.add(time.Hour)
	settle()
	if stops.Load() != 0 {
		t.Fatal("stopped while an agent worked")
	}
	busy.Store(false)
	settle()
	c.add(2 * time.Minute)
	settle()
	if stops.Load() != 0 {
		t.Fatal("stopped before three idle minutes")
	}
	c.add(time.Minute)
	settle()
	if stops.Load() != 1 {
		t.Fatalf("stopped %d times", stops.Load())
	}
	select {
	case <-done:
		t.Fatal("stopped watching once it stopped the machine")
	default:
	}
}

func TestAResumedMachineGetsAFreshIdleSpell(t *testing.T) {
	var busy atomic.Bool
	var stops atomic.Int32
	_, c, _ := run(t, &busy, func(context.Context) error { stops.Add(1); return nil })
	c.add(3 * time.Minute)
	settle()
	c.add(10 * time.Hour)
	settle()
	if n := stops.Load(); n != 1 {
		t.Fatalf("stopped %d times on resuming", n)
	}
	c.add(2 * time.Minute)
	settle()
	if n := stops.Load(); n != 1 {
		t.Fatalf("stopped %d times two minutes after resuming", n)
	}
	c.add(time.Minute)
	settle()
	if n := stops.Load(); n != 2 {
		t.Fatalf("stopped %d times after a full idle spell", n)
	}
}

func TestTypingPutsTheStopOff(t *testing.T) {
	var busy atomic.Bool
	var stops atomic.Int32
	w, c, _ := run(t, &busy, func(context.Context) error { stops.Add(1); return nil })
	c.add(2 * time.Minute)
	w.Used()
	c.add(2 * time.Minute)
	settle()
	if stops.Load() != 0 {
		t.Fatal("stopped two minutes after someone typed")
	}
}

func TestAFailedStopWaitsAnotherIdleSpell(t *testing.T) {
	var busy atomic.Bool
	var stops atomic.Int32
	_, c, _ := run(t, &busy, func(context.Context) error { stops.Add(1); return errors.New("boat: 503") })
	c.add(3 * time.Minute)
	settle()
	c.add(time.Minute)
	settle()
	if n := stops.Load(); n != 1 {
		t.Fatalf("tried %d times within the next idle spell", n)
	}
	c.add(2 * time.Minute)
	settle()
	if n := stops.Load(); n != 2 {
		t.Fatalf("tried %d times after it", n)
	}
}

func TestLoadNeedsASandboxAndMinutes(t *testing.T) {
	home := t.TempDir()
	if _, ok := Load(home); ok {
		t.Fatal("no boat.json is a Boat machine")
	}
	for raw, want := range map[string]bool{`{"sandbox":"bx_1","idleMinutes":3}`: true, `{"sandbox":"","idleMinutes":3}`: false, `{"sandbox":"bx_1"}`: false, `nope`: false} {
		os.WriteFile(filepath.Join(home, "boat.json"), []byte(raw), 0o600)
		if c, ok := Load(home); ok != want || ok && (c.Sandbox != "bx_1" || c.IdleMinutes != 3) {
			t.Errorf("%s → %+v %v", raw, c, ok)
		}
	}
}
