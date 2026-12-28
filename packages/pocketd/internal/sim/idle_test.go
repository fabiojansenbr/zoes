package sim

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
)

// rack is the emulators Zoes started, and those of them it has turned off since.
type rack struct {
	mu  sync.Mutex
	on  []emulator
	off []string
	// ending runs as one is turned off.
	ending func()
}

func (r *rack) started() ([]emulator, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.on), nil
}

func (r *rack) end(pid int) {
	if r.ending != nil {
		r.ending()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on = slices.DeleteFunc(r.on, func(e emulator) bool {
		if e.pid == pid {
			r.off = append(r.off, e.avd)
		}
		return e.pid == pid
	})
}

// resting is a machine with an emulator Zoes started, whose idle ones are turned off. set changes it before that starts.
func resting(t *testing.T, set ...func(*Service, *rack, *atomic.Bool)) (*Service, *rack, *atomic.Bool) {
	t.Helper()
	p := &phones{pressed: make(chan string, 8), list: []device.Info{{ID: "emulator-5554", Name: "Pixel 9", Platform: device.Android, Kind: device.Emulator, Booted: true}}}
	s, r := serve(t.TempDir(), hub.New(p)), &rack{on: []emulator{{1, "Pixel_9"}}}
	s.settle = 0
	s.started, s.end = r.started, r.end
	var busy atomic.Bool
	for _, f := range set {
		f(s, r, &busy)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { s.TurnOffIdle(ctx, busy.Load); close(done) }()
	t.Cleanup(func() { cancel(); <-done; s.Close() })
	return s, r, &busy
}

// after lets d go by, and checks which emulators are off then.
func (r *rack) after(t *testing.T, d time.Duration, off ...string) {
	t.Helper()
	time.Sleep(d)
	synctest.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.off, off) {
		t.Fatalf("%v are off, want %v", r.off, off)
	}
}

const onEmulator = `{"device":"emulator-5554","button":"home"}`

func TestAnEmulatorTurnsOffOnceUnused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, r, _ := resting(t)
		r.after(t, offAfter-time.Minute)
		r.after(t, 2*time.Minute, "Pixel_9")
		r.after(t, 5*offAfter, "Pixel_9")
	})
}

func TestAnEmulatorStaysOnForAWhileAfterAnAgentUsedIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, r, _ := resting(t)
		r.after(t, offAfter-time.Minute)
		ok(t, ask(s, "a", "device_press", onEmulator))
		r.after(t, offAfter-time.Minute)
		r.after(t, 2*time.Minute, "Pixel_9")
	})
}

func TestAnEmulatorStaysOnWhileAnAgentWorks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, r, busy := resting(t)
		busy.Store(true)
		r.after(t, 3*offAfter)
		busy.Store(false)
		r.after(t, offAfter-2*time.Minute)
		r.after(t, 3*time.Minute, "Pixel_9")
	})
}

func TestAnEmulatorTheUserTookStaysOnUntilTheyGiveItBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, r, _ := resting(t)
		ok(t, ask(s, "a", "device_press", onEmulator))
		userDoes(t, s, "emulator-5554", "use", `{"taken":true}`)
		r.after(t, 3*offAfter)
		userDoes(t, s, "emulator-5554", "use", `{"taken":false}`)
		r.after(t, offAfter+2*time.Minute, "Pixel_9")
	})
}

func TestAnEmulatorStaysOnWhileAPageShowsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, r, _ := resting(t)
		leave := make(chan struct{})
		page := s.viewed(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-leave }))
		go page.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/devices/avd:Pixel_9/stream", nil))
		r.after(t, 3*offAfter)
		close(leave)
		r.after(t, offAfter-2*time.Minute)
		r.after(t, 3*time.Minute, "Pixel_9")
	})
}

func TestShortUseBetweenLooksKeepsAnEmulatorOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, r, _ := resting(t)
		time.Sleep(30 * time.Second)
		for range 12 {
			r.after(t, 10*time.Minute)
			s.Used()
		}
		r.after(t, offAfter-2*time.Minute)
		r.after(t, 3*time.Minute, "Pixel_9")
	})
}

func TestWorkThatStartsWhileOneTurnsOffKeepsTheNextOn(t *testing.T) {
	for name, starts := range map[string]func(*Service, *atomic.Bool){
		"a turn":                 func(_ *Service, busy *atomic.Bool) { busy.Store(true) },
		"one that ended already": func(s *Service, _ *atomic.Bool) { s.Used() },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, r, _ := resting(t, func(s *Service, r *rack, busy *atomic.Bool) {
					r.on = append(r.on, emulator{2, "Pad"})
					r.ending = func() { starts(s, busy) }
				})
				r.after(t, offAfter+2*time.Minute, "Pixel_9")
			})
		})
	}
}

func TestAnEmulatorThatStaysOnIsToldAgainOnlyAfterAnotherIdleSpell(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var told atomic.Int32
		_, r, _ := resting(t, func(s *Service, _ *rack, _ *atomic.Bool) { s.end = func(int) { told.Add(1) } })
		for spell := range int32(3) {
			if r.after(t, offAfter+2*time.Minute); told.Load() != spell+1 {
				t.Fatalf("told %d times after %d spells", told.Load(), spell+1)
			}
		}
	})
}

// child runs a process of this one's that reads as Pixel_9's emulator, which has a child of its own that reads as Theirs'.
func child(t *testing.T) *exec.Cmd {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no process table here")
	}
	// Both end with the pipe, and this one takes a moment to on SIGTERM, as an emulator that saves its state does.
	cmd := exec.Command("/bin/sh", "-c", `trap "sleep .5; exit" TERM; exec 3<&0; /bin/sh -c 'echo up; read x; :' sh -avd Theirs <&3 & echo up; wait; :`, "sh", "-avd", "Pixel_9")
	in, err := cmd.StdinPipe()
	ok(t, err)
	out, err := cmd.StdoutPipe()
	ok(t, err)
	ok(t, cmd.Start())
	// macOS's sh runs another in its place, and has no command line to read for that moment.
	_, err = io.ReadFull(out, make([]byte, len("up\nup\n")))
	ok(t, err)
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	t.Cleanup(func() { in.Close(); <-ended })
	return cmd
}

func TestOnlyPocketdsOwnChildrenAreItsEmulators(t *testing.T) {
	cmd := child(t)
	mine, err := startedHere()
	ok(t, err)
	theirs, err := emulatorsOf(cmd.Process.Pid)
	ok(t, err)
	if !slices.Equal(mine, []emulator{{cmd.Process.Pid, "Pixel_9"}}) || len(theirs) != 1 || theirs[0].avd != "Theirs" {
		t.Fatalf("mine %v, theirs %v", mine, theirs)
	}
}

func TestTurningAnEmulatorOffWaitsForItsProcessToEnd(t *testing.T) {
	s, _ := desk(t)
	child(t)
	s.used.Store(new(time.Now().Add(-offAfter)))
	ok(t, s.turnOff(t.Context(), func() bool { return false }))
	if left, err := startedHere(); err != nil || len(left) != 0 {
		t.Fatalf("%v are still on, %v", left, err)
	}
}
