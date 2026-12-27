//go:build unix

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"pocketd/internal/state"
)

// channelHome serves from user/sub, which the build finds through HOME alone, as an installed one does.
func channelHome(user, sub string) func(*Harness) {
	return func(h *Harness) {
		h.Home = filepath.Join(user, sub)
		h.Sock = filepath.Join(h.Home, "pocketd.sock")
		if err := os.MkdirAll(h.Home, 0o700); err != nil {
			h.t.Fatal(err)
		}
		h.Env = slices.DeleteFunc(h.Env, func(kv string) bool {
			return strings.HasPrefix(kv, "POCKET_HOME=") || strings.HasPrefix(kv, "POCKETD_SOCK=") || strings.HasPrefix(kv, "HOME=")
		})
		h.Env = append(h.Env, "HOME="+user)
	}
}

func TestADevPocketdRefusesAReleaseBuildAndLeavesTheReleaseHomeAlone(t *testing.T) {
	release := filepath.Join(t.TempDir(), "pocketd")
	build := exec.Command("go", "build", "-ldflags", "-X pocketd/internal/config.channel=release -X main.version=e2e-release", "-o", release, "../cmd/pocketd")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	user, err := os.MkdirTemp(tempRoot, "pk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(user) })
	t.Cleanup(func() { endHolders(user) })
	rel := Start(t, channelHome(user, ".zoes"), func(h *Harness) { h.exe = release })
	id, shell := counting(rel)
	last := rel.countsPast(id, 0)
	dev := Start(t, channelHome(user, ".zoes/dev"), ownBinary)
	owner := dev.Owner("host.v1")
	pid := dev.Status().PID

	dev.replaceBinary(release)
	out, code := dev.Pocketd("upgrade")

	if code == 0 || !strings.Contains(out, "check") || !strings.Contains(out, rel.Home) {
		t.Fatalf("upgrade exited %d: %s", code, out)
	}
	owner.WaitFor("upgradeFailed", func(m Message) bool { return m.Type == "host.changed" && m.Host.UpgradeFailed == "e2e-release" })
	if s := dev.Status(); s.PID != pid || s.Home != dev.Home {
		t.Fatalf("Dev's pocketd is %d on %q, was %d", s.PID, s.Home, pid)
	}
	if syscall.Kill(shell, 0) != nil {
		t.Fatal("the release shell died")
	}
	rel.countsPast(id, last[len(last)-1]+5)
	rel.Stop(syscall.SIGTERM)
	if f, _ := state.Load(state.Path(rel.Home)); len(f.Terminals) != 1 || f.Terminals[0].TerminalID != id {
		t.Fatalf("the release home's terminals: %+v", f.Terminals)
	}
}
