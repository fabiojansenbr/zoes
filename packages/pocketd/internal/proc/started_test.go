package proc

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestAProcessStartedWhenItWasRun(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	cmd := exec.Command(exe, "-test.run=^TestAProcessThatWaits$")
	cmd.Env = append(os.Environ(), "PROC_TEST_WAIT=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	defer func() { cmd.Process.Kill(); cmd.Wait() }()

	// Linux counts in hundredths of a second.
	const slack = 20 * time.Millisecond
	got, err := Started(cmd.Process.Pid)
	if err != nil || got.Before(before.Add(-slack)) || got.After(after.Add(slack)) {
		t.Fatalf("started %v, %v; it was run between %v and %v", got, err, before, after)
	}
}

func TestAProcessThatWaits(t *testing.T) {
	if os.Getenv("PROC_TEST_WAIT") != "" {
		time.Sleep(time.Minute)
	}
}
