package hosts

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// agentLoginWithin is how long a vendor login may take before it is given up on.
	agentLoginWithin = 15 * time.Minute
	// loginLinkWithin is how long the CLI has to print a sign-in link that comes back to the machine it runs on.
	loginLinkWithin = 30 * time.Second
)

// loginCommands are what each agent's own sign-in runs as; claude and codex both listen for the browser on a loopback port.
var loginCommands = map[string][]string{
	"claude": {"claude", "auth", "login"},
	"codex":  {"codex", "login"},
}

// login is the vendor sign-in under way on one host.
type login struct {
	cancel   context.CancelFunc
	finished chan struct{}
}

// loginScript runs argv on the host, for sh -lc. The CLI's BROWSER is a script that saves the address it is asked to
// open, since claude prints only a short link without the loopback port the callback comes back on. The CLI is killed when
// ssh's stdin ends, which a cancel or a lost connection does. It must hold no single quote: it goes in one.
func loginScript(argv []string) string {
	return fmt.Sprintf(`exec 3<&0
d=$(mktemp -d) || exit 97
trap "rm -rf $d" EXIT
cat > "$d/open" <<EOF
#!/bin/sh
printf "%%s\n" "\$1" > "$d/url.tmp" && mv "$d/url.tmp" "$d/url"
EOF
chmod +x "$d/open"
command -v %[1]s >/dev/null 2>&1 || { echo "ZOES_EXIT 127"; exit 0; }
( n=0; while [ $n -lt 600 ]; do [ -s "$d/url" ] && { printf "ZOES_URL %%s\n" "$(cat "$d/url")"; break; }; n=$((n+1)); sleep 0.2; done ) &
poll=$!
BROWSER="$d/open" %[2]s </dev/null &
cli=$!
( while read -r _ <&3; do :; done; kill $cli 2>/dev/null ) >/dev/null 2>&1 &
watch=$!
wait $cli
code=$?
exec 2>/dev/null
kill $poll $watch
printf "ZOES_EXIT %%s\n" "$code"
`, argv[0], strings.Join(argv, " "))
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var (
	// ansi is the escape sequences terminals take, among them the hyperlinks claude prints.
	ansi         = regexp.MustCompile("\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b\\[[0-9;?]*[ -/]*[@-~]")
	loginAddress = regexp.MustCompile(`https://[^\s"'<>\x1b\x07]+`)
)

// loginLink is the port a sign-in link's redirect comes back on, when it comes back to this machine's loopback.
func loginLink(raw string) (port int, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return 0, false
	}
	r, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil || r.Scheme != "http" {
		return 0, false
	}
	switch r.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return 0, false
	}
	port, err = strconv.Atoi(r.Port())
	return port, err == nil && port >= 1024 && port <= 65535
}

type loginEvent struct {
	url  string
	exit int
	done bool
}

// scanLogin turns the CLI's output into the addresses it prints and its exit, and ends the stream at EOF.
func scanLogin(r io.Reader, events chan<- loginEvent) {
	defer close(events)
	lines := bufio.NewScanner(r)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	for lines.Scan() {
		line := ansi.ReplaceAllString(lines.Text(), "")
		if code, found := strings.CutPrefix(line, "ZOES_EXIT "); found {
			n, err := strconv.Atoi(strings.TrimSpace(code))
			if err != nil {
				n = -1
			}
			events <- loginEvent{exit: n, done: true}
			continue
		}
		for _, u := range loginAddress.FindAllString(strings.TrimPrefix(line, "ZOES_URL "), -1) {
			events <- loginEvent{url: u}
		}
	}
	io.Copy(io.Discard, r)
}

// AgentLogin starts provider's own sign-in on the host, and answers with the address that signs it in once opened in a
// browser here: the CLI's callback port on the host is forwarded to the same port on this machine. done runs once the
// CLI ends, the forward gone with it. The credential stays on the host.
func (m *Manager) AgentLogin(ctx context.Context, id, provider string, done func(ok bool, message string)) (string, error) {
	argv, known := loginCommands[provider]
	if !known {
		return "", fmt.Errorf("Can't sign %s in on a host", provider)
	}
	m.awakened(ctx, id)
	m.mu.Lock()
	h, ok := m.hostLocked(id)
	link := m.links[id]
	old := m.logins[id]
	m.used[id] = time.Now()
	m.mu.Unlock()
	switch {
	case !ok:
		return "", ErrUnknown
	case h.Windows:
		return "", fmt.Errorf("Signing %s in on %s isn't supported on Windows", provider, h.Name)
	case link.State != StateOnline:
		return "", fmt.Errorf("%s isn't connected", h.Name)
	}
	if old != nil {
		old.cancel()
		<-old.finished
	}
	m.mu.Lock()
	if m.logins[id] != nil {
		m.mu.Unlock()
		return "", ErrBusy
	}
	work, end := m.begin(id)
	runCtx, cancel := context.WithTimeout(work, agentLoginWithin)
	l := &login{cancel: cancel, finished: make(chan struct{})}
	m.logins[id] = l
	m.mu.Unlock()
	finish := func() {
		cancel()
		m.mu.Lock()
		delete(m.logins, id)
		m.mu.Unlock()
		close(l.finished)
		end()
	}
	signIn, wait, err := m.runLogin(ctx, runCtx, h, argv)
	if err != nil {
		finish()
		return "", err
	}
	go func() {
		ok, message := wait()
		finish()
		done(ok, message)
	}()
	return signIn, nil
}

// CancelAgentLogin ends the host's sign-in under way, if any; its done says it was cancelled.
func (m *Manager) CancelAgentLogin(id string) error {
	m.mu.Lock()
	_, ok := m.hostLocked(id)
	l := m.logins[id]
	m.mu.Unlock()
	if !ok {
		return ErrUnknown
	}
	if l != nil {
		l.cancel()
	}
	return nil
}

// runLogin starts the CLI over ssh and its callback forward, and returns the sign-in address once both are up; wait
// blocks until the CLI ends and takes the forward down.
func (m *Manager) runLogin(ctx, runCtx context.Context, h Host, argv []string) (string, func() (bool, string), error) {
	provider := argv[0]
	cmd, err := m.command(runCtx, m.sshArgs(m.renewed(runCtx, h), nil, "sh -lc "+shellQuote(loginScript(argv))))
	if err != nil {
		return "", nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", nil, err
	}
	out, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		pw.Close()
		close(exited)
	}()
	events := make(chan loginEvent, 8)
	go scanLogin(out, events)
	// Ending stdin ends the script's wait on it, which kills the CLI; runCtx ending kills ssh itself.
	stop := func() {
		stdin.Close()
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
		}
	}

	exit, ended := 0, false
	var signIn string
	var port int
	var other bool
	timeout := time.NewTimer(loginLinkWithin)
	defer timeout.Stop()
	for signIn == "" {
		select {
		case ev, open := <-events:
			switch {
			case !open:
				stop()
				return "", nil, endedBeforeLink(h.Name, provider, exit, ended, other)
			case ev.done:
				exit, ended = ev.exit, true
			case ev.url != "":
				if p, ok := loginLink(ev.url); ok {
					signIn, port = ev.url, p
				} else {
					other = true
				}
			}
		case <-timeout.C:
			stop()
			return "", nil, noLink(h.Name, provider, other)
		case <-ctx.Done():
			stop()
			return "", nil, ctx.Err()
		}
	}
	forward, err := m.forwardCallback(runCtx, h, port)
	if err != nil {
		stop()
		return "", nil, err
	}
	wait := func() (bool, string) {
		defer forward()
		for ev := range events {
			if ev.done {
				exit, ended = ev.exit, true
			}
		}
		<-exited
		switch {
		case errors.Is(runCtx.Err(), context.DeadlineExceeded):
			return false, "Sign-in timed out"
		case runCtx.Err() != nil:
			return false, "Cancelled"
		case ended && exit == 0:
			return true, ""
		case ended:
			return false, fmt.Sprintf("%s login ended before it signed in", provider)
		}
		return false, fmt.Sprintf("Lost the connection to %s before %s signed in", h.Name, provider)
	}
	return signIn, wait, nil
}

func endedBeforeLink(host, provider string, exit int, ended, other bool) error {
	switch {
	case ended && exit == 127:
		return fmt.Errorf("%s isn't installed on %s", provider, host)
	case other:
		return noLink(host, provider, true)
	}
	return fmt.Errorf("%s login on %s ended before it gave a sign-in link", provider, host)
}

func noLink(host, provider string, other bool) error {
	if other {
		return fmt.Errorf("%s on %s wants a code pasted by hand, which Zoes can't forward", provider, host)
	}
	return fmt.Errorf("%s on %s gave no sign-in link", provider, host)
}

// forwardCallback makes port here reach the same port on the host, over a second ssh, and says when it is up. The
// returned func takes it down.
func (m *Manager) forwardCallback(ctx context.Context, h Host, port int) (func(), error) {
	bind := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	cmd, err := m.command(ctx, m.sshArgs(h, forwardOptions(bind+":"+bind), tunnelCommand))
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ready := make(chan bool, 1)
	go func() {
		lines := bufio.NewScanner(stdout)
		for lines.Scan() {
			if lines.Text() == "READY" {
				ready <- true
			}
		}
		close(ready)
	}()
	stop := func() {
		stdin.Close()
		cmd.Process.Kill()
		cmd.Wait()
	}
	select {
	case ok := <-ready:
		if ok {
			return stop, nil
		}
	case <-time.After(readyWithin):
	}
	stop()
	switch text := stderr.String(); {
	case strings.Contains(text, "Address already in use"), strings.Contains(text, "Could not request local forwarding"):
		return nil, fmt.Errorf("Port %d is busy on this Mac", port)
	default:
		return nil, &SSHError{classify(text)}
	}
}
