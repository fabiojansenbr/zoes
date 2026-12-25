//go:build unix

package lock

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestALockKeptForExecStaysHeldAfterTheOriginalCloses(t *testing.T) {
	home := t.TempDir()
	l, err := Acquire(home)
	if err != nil {
		t.Fatal(err)
	}
	fd, err := l.Keep()
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if _, err := Acquire(home); !errors.As(err, &ErrRunning{}) {
		t.Fatalf("took a lock an exec kept: %v", err)
	}
	adopted, err := Adopt(fd, home)
	if err != nil {
		t.Fatal(err)
	}
	adopted.Close()
	again, err := Acquire(home)
	if err != nil {
		t.Fatalf("the lock stayed after its kept fd closed: %v", err)
	}
	again.Close()
}

func TestALockKeptForExecIsRefusedByAnotherHome(t *testing.T) {
	home, other := t.TempDir(), t.TempDir()
	l, err := Acquire(home)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	running, err := Acquire(other)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	fd, err := l.Keep()
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)

	if _, err := Adopt(fd, other); err == nil || !strings.Contains(err.Error(), other) {
		t.Fatalf("another home took the lock: %v", err)
	}
	if Check(fd, t.TempDir()) == nil {
		t.Fatal("a home without a lock took one")
	}
}

func TestALockKeptForExecPassesUnderBothPathsOfAHomeThatMoved(t *testing.T) {
	dir := t.TempDir()
	legacy, home := filepath.Join(dir, "legacy"), filepath.Join(dir, "home")
	l, err := Acquire(legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fd, err := l.Keep()
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := os.Rename(legacy, home); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, legacy); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{legacy, home} {
		if err := Check(fd, h); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
}
