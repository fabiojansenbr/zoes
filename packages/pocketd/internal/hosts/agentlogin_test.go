//go:build unix

package hosts

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const claudeLink = "https://claude.com/cai/oauth/authorize?code=true&client_id=9d1c&redirect_uri=http%3A%2F%2Flocalhost%3A49952%2Fcallback&state=s"

func TestASignInLinkIsOneThatComesBackToTheMachinesLoopback(t *testing.T) {
	for raw, want := range map[string]int{
		claudeLink: 49952,
		"https://auth.openai.com/oauth/authorize?redirect_uri=http%3A%2F%2F127.0.0.1%3A1455%2Fauth%2Fcallback":       1455,
		"https://auth.openai.com/oauth/authorize?redirect_uri=http%3A%2F%2F%5B%3A%3A1%5D%3A2000%2Fcb":                2000,
		"https://claude.ai/oauth/authorize?z-luvYwfMfNo8wxpUoe_HR_Te3bdOExfDJyEaxFgydT9k":                            0,
		"https://claude.ai/oauth/authorize?redirect_uri=https%3A%2F%2Fplatform.claude.com%2Foauth%2Fcode%2Fcallback": 0,
		"https://x.dev/a?redirect_uri=http%3A%2F%2Fevil.example%3A5000%2Fcb":                                         0,
		"https://x.dev/a?redirect_uri=http%3A%2F%2Flocalhost%3A80%2Fcb":                                              0,
		"http://x.dev/a?redirect_uri=http%3A%2F%2Flocalhost%3A5000%2Fcb":                                             0,
	} {
		if got, ok := loginLink(raw); ok != (want != 0) || ok && got != want {
			t.Errorf("%s: %d %v, want %d", raw, got, ok, want)
		}
	}
}

func TestTheCLIsOutputYieldsItsAddressesThroughHyperlinksAndItsExit(t *testing.T) {
	out := "Opening browser to sign in…\n" +
		"\x1b]8;;https://claude.ai/oauth/authorize?z-abc\x1b\\https://claude.ai/oauth/authorize?z-abc\x1b]8;;\x1b\\\n" +
		"ZOES_URL " + claudeLink + "\n" +
		"\x1b[1mhttps://auth.openai.com/x?redirect_uri=http%3A%2F%2F127.0.0.1%3A1455%2Fcb\x1b[0m\n" +
		"ZOES_EXIT 0\n"
	events := make(chan loginEvent, 16)
	scanLogin(strings.NewReader(out), events)
	var got []loginEvent
	for ev := range events {
		got = append(got, ev)
	}
	want := []loginEvent{{url: "https://claude.ai/oauth/authorize?z-abc"}, {url: claudeLink},
		{url: "https://auth.openai.com/x?redirect_uri=http%3A%2F%2F127.0.0.1%3A1455%2Fcb"}, {exit: 0, done: true}}
	if len(got) != len(want) {
		t.Fatalf("events = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// script runs loginScript for argv on this machine with a stand-in claude that asks BROWSER to open claudeLink.
type script struct {
	t       *testing.T
	dir     string
	cmd     *exec.Cmd
	stdin   interface{ Close() error }
	lines   chan string
	exitErr chan error
}

func runScript(t *testing.T, cli string) *script {
	t.Helper()
	dir := t.TempDir()
	if cli != "" {
		body := `#!/bin/sh
"$BROWSER" '` + claudeLink + `'
trap 'touch '` + dir + `/killed'; exit 143' TERM
while [ ! -e '` + dir + `/finish' ]; do sleep 0.05; done
exit 0
`
		if err := os.WriteFile(filepath.Join(dir, cli), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-c", loginScript([]string{"claude", "auth", "login"}))
	cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir}
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &script{t: t, dir: dir, cmd: cmd, stdin: in, lines: make(chan string, 16), exitErr: make(chan error, 1)}
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
		close(s.lines)
		s.exitErr <- cmd.Wait()
	}()
	t.Cleanup(func() { cmd.Process.Kill() })
	return s
}

func (s *script) line() string {
	s.t.Helper()
	select {
	case l := <-s.lines:
		return l
	case <-time.After(10 * time.Second):
		s.t.Fatal("no output from the script")
	}
	return ""
}

func TestTheLoginScriptHandsOverTheAddressTheCLIOpensAndSaysHowItEnded(t *testing.T) {
	if strings.Contains(loginScript([]string{"claude", "auth", "login"}), "'") {
		t.Fatal("the script holds a single quote, which ends the one it is sent in")
	}
	s := runScript(t, "claude")
	if got := s.line(); got != "ZOES_URL "+claudeLink {
		t.Fatalf("first line = %q", got)
	}
	os.WriteFile(filepath.Join(s.dir, "finish"), nil, 0o600)
	if got := s.line(); got != "ZOES_EXIT 0" {
		t.Fatalf("then %q", got)
	}
	if err := <-s.exitErr; err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.dir, "tmp.*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestTheLoginScriptKillsTheCLIWhenSSHsInputEnds(t *testing.T) {
	s := runScript(t, "claude")
	s.line()
	s.stdin.Close()
	select {
	case <-s.exitErr:
	case <-time.After(10 * time.Second):
		t.Fatal("the script outlives its input")
	}
	if _, err := os.Stat(filepath.Join(s.dir, "killed")); err != nil {
		t.Fatalf("the CLI was left running: %v", err)
	}
}

func TestTheLoginScriptSaysWhenTheCLIIsntInstalled(t *testing.T) {
	s := runScript(t, "")
	if got := s.line(); got != "ZOES_EXIT 127" {
		t.Fatalf("line = %q", got)
	}
}

// loginRig is a started Manager with one online host and a stand-in ssh: the login's prints the CLI's link, then ends as
// the files finish or fail say; a forward's prints READY and stays, noting its pid.
type loginRig struct {
	m    *Manager
	host Host
	bin  string
}

func newLoginRig(t *testing.T, mutate func(*Host)) *loginRig {
	t.Helper()
	bin := t.TempDir()
	ssh := `#!/bin/sh
echo "$*" >> '` + bin + `/ssh.log'
case "$*" in
*" -L "*)
	echo $$ > '` + bin + `/forward.pid'
	echo READY
	exec cat ;;
*"sh -lc"*)
	printf '\033]8;;https://claude.ai/oauth/authorize?z-abc\033\\https://claude.ai/oauth/authorize?z-abc\033]8;;\033\\\n'
	echo 'ZOES_URL ` + claudeLink + `'
	while [ ! -e '` + bin + `/finish' ] && [ ! -e '` + bin + `/fail' ]; do /bin/sleep 0.05; done
	if [ -e '` + bin + `/fail' ]; then echo 'ZOES_EXIT 1'; else echo 'ZOES_EXIT 0'; fi ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(ssh), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := openManager(t, Paths{Home: t.TempDir(), RemoteDir: ".cp"}, func() []string { return []string{"PATH=" + bin + ":/bin:/usr/bin"} }, "1.2.0", "Mac")
	if err != nil {
		t.Fatal(err)
	}
	e, err := m.Add(alias("cloud-1"), "")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.links[e.ID] = Link{State: StateOnline}
	h := e.Host
	if mutate != nil {
		mutate(&h)
		m.hosts[m.index(e.ID)] = h
	}
	m.mu.Unlock()
	return &loginRig{m, h, bin}
}

type loginResult struct {
	ok      bool
	message string
}

func (r *loginRig) start(t *testing.T, provider string) (string, chan loginResult, error) {
	t.Helper()
	done := make(chan loginResult, 1)
	url, err := r.m.AgentLogin(context.Background(), r.host.ID, provider, func(ok bool, message string) { done <- loginResult{ok, message} })
	return url, done, err
}

func (r *loginRig) await(t *testing.T, done chan loginResult) loginResult {
	t.Helper()
	select {
	case e := <-done:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("the login never ended")
	}
	return loginResult{}
}

func (r *loginRig) forwardGone(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.bin, "forward.pid"))
	if err != nil {
		t.Fatalf("no forward ran: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	for range 100 {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the forward (pid %d) is still up", pid)
}

func (r *loginRig) log() string {
	b, _ := os.ReadFile(filepath.Join(r.bin, "ssh.log"))
	return string(b)
}

func TestAgentLoginForwardsTheCLIsCallbackPortHereAndEndsWhenTheCLIDoes(t *testing.T) {
	r := newLoginRig(t, nil)
	url, done, err := r.start(t, "claude")
	if err != nil || url != claudeLink {
		t.Fatalf("url = %q, %v", url, err)
	}
	if log := r.log(); !strings.Contains(log, "-L 127.0.0.1:49952:127.0.0.1:49952") || !strings.Contains(log, "claude auth login") {
		t.Fatalf("ssh ran: %s", log)
	}
	select {
	case e := <-done:
		t.Fatalf("ended early: %+v", e)
	case <-time.After(100 * time.Millisecond):
	}
	os.WriteFile(filepath.Join(r.bin, "finish"), nil, 0o600)
	if e := r.await(t, done); !e.ok || e.message != "" {
		t.Fatalf("ended %+v", e)
	}
	r.forwardGone(t)
	if len(r.m.logins) != 0 {
		t.Fatal("the login is still listed")
	}
}

func TestAgentLoginSaysWhyTheCLIFailed(t *testing.T) {
	r := newLoginRig(t, nil)
	_, done, err := r.start(t, "codex")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(r.bin, "fail"), nil, 0o600)
	if e := r.await(t, done); e.ok || e.message != "codex login ended before it signed in" {
		t.Fatalf("ended %+v", e)
	}
	r.forwardGone(t)
}

func TestCancellingALoginEndsItAndTakesTheForwardDown(t *testing.T) {
	r := newLoginRig(t, nil)
	_, done, err := r.start(t, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.CancelAgentLogin(r.host.ID); err != nil {
		t.Fatal(err)
	}
	if e := r.await(t, done); e.ok || e.message != "Cancelled" {
		t.Fatalf("ended %+v", e)
	}
	r.forwardGone(t)
	if err := r.m.CancelAgentLogin("nope"); err != ErrUnknown {
		t.Fatalf("an unknown host: %v", err)
	}
	if err := r.m.CancelAgentLogin(r.host.ID); err != nil {
		t.Fatalf("cancelling nothing: %v", err)
	}
}

func TestANewLoginReplacesTheOneUnderWay(t *testing.T) {
	r := newLoginRig(t, nil)
	_, first, err := r.start(t, "claude")
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := r.start(t, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if e := r.await(t, first); e.ok || e.message != "Cancelled" {
		t.Fatalf("the first ended %+v", e)
	}
	os.WriteFile(filepath.Join(r.bin, "finish"), nil, 0o600)
	if e := r.await(t, second); !e.ok {
		t.Fatalf("the second ended %+v", e)
	}
}

func TestRemovingTheHostEndsItsLogin(t *testing.T) {
	r := newLoginRig(t, nil)
	_, done, err := r.start(t, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.Remove(r.host.ID, false); err != nil {
		t.Fatal(err)
	}
	if e := r.await(t, done); e.ok {
		t.Fatalf("ended %+v", e)
	}
	r.forwardGone(t)
}

func TestAgentLoginRefusesWhatItCantDo(t *testing.T) {
	r := newLoginRig(t, nil)
	ctx := context.Background()
	noop := func(bool, string) {}
	if _, err := r.m.AgentLogin(ctx, "nope", "claude", noop); err != ErrUnknown {
		t.Errorf("unknown host: %v", err)
	}
	if _, err := r.m.AgentLogin(ctx, r.host.ID, "gemini", noop); err == nil {
		t.Error("an agent with no login here")
	}
	r.m.mu.Lock()
	r.m.links[r.host.ID] = Link{State: StateAsleep}
	r.m.mu.Unlock()
	if _, err := r.m.AgentLogin(ctx, r.host.ID, "claude", noop); err == nil || !strings.Contains(err.Error(), "isn't connected") {
		t.Errorf("an asleep host: %v", err)
	}
	win := newLoginRig(t, func(h *Host) { h.Windows = true })
	if _, err := win.m.AgentLogin(ctx, win.host.ID, "claude", noop); err == nil || !strings.Contains(err.Error(), "Windows") {
		t.Errorf("a Windows host: %v", err)
	}
}
