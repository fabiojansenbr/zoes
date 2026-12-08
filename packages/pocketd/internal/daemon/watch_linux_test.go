package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pocketd/internal/proc"
	"pocketd/internal/terminal"
)

func TestWatchFollowsAForegroundJobWhoseArgvIsBlankByItsName(t *testing.T) {
	defer func(e time.Duration) { WatchEvery = e }(WatchEvery)
	WatchEvery = 10 * time.Millisecond
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d := newDaemon(t)
	term := shell(t, d)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Watch(ctx)
	term.Write([]byte("'" + exe + "' blank\r"))
	// The kernel's name, as for a command line it can't show: the job never fills its own in.
	name := filepath.Base(exe)
	name = name[:min(len(name), 15)]
	eventually(t, "the job by its name", func() bool { return term.Info().Foreground == name })
	term.Write([]byte{0x03})
	eventually(t, "back at the prompt", func() bool { return term.Info().Foreground == "" })
}

// launchedVia runs a fake claude in a terminal through script, a shell script given the claude as $0.
func launchedVia(t *testing.T, d *Daemon, script string) *terminal.Terminal {
	t.Helper()
	term, err := d.Terminals.Spawn(terminal.Spec{Cmd: "/bin/sh", Args: []string{"-c", script, fakeAgent(t, "claude")}, Env: []string{"PATH=/bin:/usr/bin"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Close)
	return term
}

// leftToInit waits until the claude in term's group has a parent outside term's tree, init or a subreaper, after the
// one that started it exited.
func leftToInit(t *testing.T, term *terminal.Terminal) {
	t.Helper()
	eventually(t, "the claude left to init", func() bool {
		all, _ := proc.Members(term.Pid())
		for _, pid := range all {
			if p, err := proc.Read(pid); err == nil && Provider(p.Argv) == "claude" {
				up, _ := proc.Parent(pid)
				upper, _ := proc.Parent(up)
				return up != term.Pid() && upper != term.Pid()
			}
		}
		return false
	})
}

func TestAnAgentItsLauncherLeftToInitBeforeAnyPollIsFound(t *testing.T) {
	// The inner shell starts the claude and exits: the claude stays in the terminal's group, outside its tree.
	d := newDaemon(t)
	term := launchedVia(t, d, `sh -c '"$0" &' "$0"; sleep 30; true`)
	leftToInit(t, term)
	d.poll()
	if d.presentIn(term.Info().ID) == nil {
		t.Fatal("the claude left to init wasn't found")
	}
}

func TestAnAgentStaysListedWhenItsLauncherExitsLeavingItToInit(t *testing.T) {
	d := newDaemon(t)
	term := launchedVia(t, d, `sh -c '"$0" & sleep 1' "$0"; sleep 30; true`)
	pr := waitPresent(t, d, term)
	leftToInit(t, term)
	for range 4 {
		d.poll()
		if d.presentIn(term.Info().ID) != pr {
			t.Fatal("the claude left to init was ended")
		}
	}
}

func TestAHookFromAClaudeBesideAProcessMidExecFindsIt(t *testing.T) {
	// A hook can beat the poller to a new claude. Beside it four loops run /bin/true over and over, so a look often
	// finds one of them mid-exec; the hook's look waits that out rather than miss the claude.
	d := newDaemon(t)
	for range 20 {
		term := launchedVia(t, d, `for i in 1 2 3 4; do (while :; do /bin/true; done) & done; sleep 0.2; "$0" & wait`)
		d.poll() // the terminal has been looked at before its claude starts, as it has once it runs a while
		var claude int
		eventually(t, "the claude", func() bool {
			all, _ := proc.Members(term.Pid())
			for _, pid := range all {
				if p, err := proc.Read(pid); err == nil && Provider(p.Argv) == "claude" {
					claude = pid
					return true
				}
			}
			return false
		})
		if d.presentAt(term.Info().ID, claude) == nil {
			t.Fatal("the hook's claude wasn't found")
		}
		term.Close()
	}
}
