//go:build darwin || linux

package ports

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"pocketd/internal/proto"
)

func TestMain(m *testing.M) {
	if os.Getenv("PORTS_TEST_SERVE") != "" {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			os.Exit(1)
		}
		fmt.Println(l.Addr().(*net.TCPAddr).Port)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// serve starts a server of its own process group under this test, which stands for a Terminal's shell.
func serve(t *testing.T) (*exec.Cmd, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "PORTS_TEST_SERVE=1")
	cmd.Dir = t.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	var port int
	if _, err := fmt.Fscan(out, &port); err != nil {
		t.Fatal(err)
	}
	return cmd, port
}

func TestAServerUnderATerminalIsListedThenStopped(t *testing.T) {
	before := time.Now().Unix()
	cmd, port := serve(t)
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	roots := func() map[int]string { return map[int]string{os.Getpid(): "t1"} }
	m := NewMonitor(roots)

	found := m.List()
	i := slices.IndexFunc(found, func(p proto.Port) bool { return p.Port == port })
	if i < 0 {
		t.Fatalf("port %d not in %+v", port, found)
	}
	p := found[i]
	if p.Pid != cmd.Process.Pid || p.Pgid != cmd.Process.Pid || p.Address != "127.0.0.1" || p.TerminalID != "t1" ||
		len(p.Argv) == 0 || p.Argv[0] != os.Args[0] || p.StartedAt < before-2 || p.StartedAt > time.Now().Unix()+1 {
		t.Fatalf("port = %+v", p)
	}
	if want, _ := os.Stat(cmd.Dir); !sameDir(t, p.Cwd, want) {
		t.Fatalf("cwd = %s, want %s", p.Cwd, cmd.Dir)
	}

	if m.Stop(os.Getpid() + 1<<20) {
		t.Fatal("stopped a pid that listens on nothing")
	}
	if !m.Stop(cmd.Process.Pid) {
		t.Fatal("didn't stop the listener")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the server is still running")
	}
}

func sameDir(t *testing.T, path string, want os.FileInfo) bool {
	t.Helper()
	got, err := os.Stat(path)
	return err == nil && os.SameFile(got, want)
}
