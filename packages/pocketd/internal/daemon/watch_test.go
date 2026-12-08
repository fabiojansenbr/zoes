//go:build unix

package daemon

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"pocketd/internal/holder"
	"pocketd/internal/proc"
	"pocketd/internal/terminal"
)

func shell(t *testing.T, d *Daemon) *terminal.Terminal {
	t.Helper()
	term, err := d.Terminals.Spawn(terminal.Spec{Cmd: "sh", Env: []string{"PATH=/bin:/usr/bin", "PS1=ready$ "}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Close)
	eventually(t, "prompt", func() bool { return strings.Contains(term.Screen(), "ready$") })
	return term
}

func TestForegroundAtThePromptIsEmptyButListsTheShell(t *testing.T) {
	term := shell(t, newDaemon(t))
	text, procs, _ := foreground(term)
	if text != "" || !slices.ContainsFunc(procs, func(p proc.Proc) bool { return p.Pid == term.Pid() }) {
		t.Fatalf("foreground = %q, %+v", text, procs)
	}
}

func TestWatchFollowsTheForegroundJob(t *testing.T) {
	defer func(e time.Duration) { WatchEvery = e }(WatchEvery)
	WatchEvery = 10 * time.Millisecond
	d := newDaemon(t)
	term := shell(t, d)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Watch(ctx)
	term.Write([]byte("sleep 30\r"))
	eventually(t, "sleep in the foreground", func() bool { return term.Info().Foreground == "sleep 30" })
	term.Write([]byte{0x03})
	eventually(t, "back at the prompt", func() bool { return term.Info().Foreground == "" })
	term.Write([]byte("sleep 0.1 | sleep 30\r"))
	eventually(t, "the pipeline's last member", func() bool { return term.Info().Foreground == "sleep 30" })
	term.Write([]byte{0x03})
	eventually(t, "back at the prompt", func() bool { return term.Info().Foreground == "" })
}

func TestAGroupWaitsForAProcessMidExecOnlyUntilArgvWait(t *testing.T) {
	var w argvWaits
	at := time.Now()
	mid := []proc.Proc{{Pid: 1, Argv: []string{"sh"}}, {Pid: 2, Argv: []string{"claude"}, Partial: true}}
	if !w.wait("t", mid, at) || !w.wait("t", mid, at.Add(ArgvWait-time.Millisecond)) {
		t.Fatal("a group mid-exec wasn't left for a later look")
	}
	if w.wait("t", mid, at.Add(ArgvWait)) {
		t.Fatal("a process that never showed its argv held its terminal past ArgvWait")
	}
	if w.wait("u", mid, at.Add(ArgvWait)) != true {
		t.Fatal("another terminal's wait counted for this one")
	}
	// Pid 2 gone, pid 3 mid-exec: its own wait starts.
	next := []proc.Proc{{Pid: 1, Argv: []string{"sh"}}, {Pid: 3, Argv: []string{"codex"}, Partial: true}}
	if !w.wait("t", next, at.Add(2*ArgvWait)) {
		t.Fatal("a new process mid-exec wasn't waited for")
	}
	// The one mid-exec may be the agent, as one that precedes another read in full.
	agent := []proc.Proc{{Pid: 4, Argv: []string{"python3"}, Partial: true}, {Pid: 5, Argv: []string{"claude", "--model", "haiku"}}}
	if !w.wait("t", agent, at.Add(3*ArgvWait)) {
		t.Fatal("a process mid-exec beside an agent read in full wasn't waited for")
	}
	if w.wait("t", next[:1], at.Add(3*ArgvWait)) || len(w["t"]) != 0 {
		t.Fatalf("a group with none mid-exec waited or was remembered: %v", w)
	}
	w.keep(func(id string) bool { return id != "u" })
	if len(w) != 0 {
		t.Fatalf("a closed terminal's wait was kept: %v", w)
	}
}

// held runs d's Terminals under holders, as pocketd does on a Mac.
func held(t *testing.T, d *Daemon) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "held")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		holder.EndAll(dir, 0)
		os.RemoveAll(dir)
	})
	d.Terminals.Holder = &holder.Starter{Exe: exe, Dir: dir}
}

func TestAHolderTooBusyToAnswerLeavesItsAgentListed(t *testing.T) {
	d := newDaemon(t)
	held(t, d)
	term, pr := claudeIn(t, d)
	out, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pr.pid)).Output()
	if err != nil {
		t.Fatal(err)
	}
	holderPid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	syscall.Kill(holderPid, syscall.SIGSTOP)
	defer syscall.Kill(holderPid, syscall.SIGCONT)

	d.poll()

	if d.presentIn(term.Info().ID) != pr {
		t.Fatal("a foreground the holder didn't answer for ended the agent")
	}
	if _, err := d.Agents.Get(pr.a.ID()); err != nil {
		t.Fatal(err)
	}
}
