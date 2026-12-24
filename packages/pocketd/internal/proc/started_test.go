//go:build unix

package proc

import (
	"os/exec"
	"testing"
	"time"
)

// A process's start time is read the same every time and sits at its real start, so it can tell a reused pid apart.
func TestAProcessStartTimeIsStableAndNamesThatProcess(t *testing.T) {
	before := time.Now().UnixMilli()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	first, err := Started(pid)
	if err != nil {
		t.Fatal(err)
	}
	if after := time.Now().UnixMilli(); first < before-1000 || first > after+1000 {
		t.Fatalf("started %d, want between %d and %d", first, before, after)
	}
	if again, err := Started(pid); err != nil || again != first {
		t.Fatalf("read again: %d, %v; want %d", again, err, first)
	}
	cmd.Process.Kill()
	cmd.Wait()
	if _, err := Started(pid); err == nil {
		t.Fatal("a reaped process still has a start time")
	}
}
