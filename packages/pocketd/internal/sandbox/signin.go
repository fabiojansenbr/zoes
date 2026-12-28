package sandbox

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"pocketd/internal/envdir"
)

const (
	// signInWithin is how long the user has in the browser, and linkWithin how long the CLI has to say where to go.
	signInWithin = 15 * time.Minute
	linkWithin   = 30 * time.Second
)

var claudeToken = regexp.MustCompile(`(sk-ant-oat01-[A-Za-z0-9_-]+)[^A-Za-z0-9_-]`)

type signin struct {
	cancel context.CancelFunc
	// codes takes the code the page gave.
	codes chan string
}

// SignInClaude runs Claude's own sign-in on this machine, apart from the login the user has here, and answers with the
// page that gives a code for ClaudeCode. done runs once the token is saved or the sign-in ends without one, and not
// when it was cancelled.
func (s *Service) SignInClaude(ctx context.Context, done func(error)) (string, error) {
	run, cancel := context.WithTimeout(context.Background(), signInWithin)
	cur := &signin{cancel, make(chan string)}
	s.mu.Lock()
	if s.signin != nil {
		s.signin.cancel()
	}
	s.signin = cur
	s.mu.Unlock()
	end := func() {
		cancel()
		s.mu.Lock()
		if s.signin == cur {
			s.signin = nil
		}
		s.mu.Unlock()
	}
	dir, err := os.MkdirTemp("", "zoes-signin-")
	if err != nil {
		end()
		return "", err
	}
	found := make(chan string, 1)
	ended := make(chan error, 1)
	go func() {
		token, err := claudeSignIn(run, s.Env(), dir, func(url string) { found <- url }, cur.codes)
		os.RemoveAll(dir)
		cancelled := errors.Is(run.Err(), context.Canceled)
		if errors.Is(run.Err(), context.DeadlineExceeded) {
			err = errors.New("Sign-in timed out")
		}
		end()
		if err == nil && !cancelled {
			err = s.setSignIn("claude_token = ?", token)
		}
		ended <- err
	}()
	select {
	case url := <-found:
		go func() {
			if err := <-ended; !errors.Is(err, context.Canceled) {
				done(err)
			}
		}()
		return url, nil
	case err := <-ended:
		if err == nil {
			err = errors.New("The sign-in ended before it gave a link")
		}
		return "", err
	case <-time.After(linkWithin):
		cancel()
		return "", errors.New("The sign-in gave no link")
	case <-ctx.Done():
		cancel()
		return "", ctx.Err()
	}
}

// ClaudeCode gives the sign-in under way the code its page showed.
func (s *Service) ClaudeCode(ctx context.Context, code string) error {
	code = strings.TrimSpace(code)
	// Claude Code asks again for one like this, and would take what comes next as a code of its own.
	if code == "" || !strings.Contains(code, "#") || strings.ContainsFunc(code, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return errors.New("That isn't the whole code. Copy all of it, with the # in the middle.")
	}
	s.mu.Lock()
	cur := s.signin
	s.mu.Unlock()
	if cur == nil {
		return errors.New("That sign-in is over. Start again.")
	}
	select {
	case cur.codes <- code:
		return nil
	case <-time.After(linkWithin):
		return errors.New("The sign-in isn't waiting for a code")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) CancelSignIn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signin != nil {
		s.signin.cancel()
	}
}

// lookPath finds name on env's PATH, which a pocketd started at login doesn't have as its own.
func lookPath(env []string, name, missing string) (string, error) {
	for _, dir := range filepath.SplitList(envdir.Value(env, "PATH")) {
		if exe, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return exe, nil
		}
	}
	return "", errors.New(missing)
}

func without(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

// watched shows see everything written so far, at each write.
type watched struct {
	buf bytes.Buffer
	see func([]byte)
}

func (w *watched) Write(b []byte) (int, error) {
	w.buf.Write(b)
	w.see(w.buf.Bytes())
	return len(b), nil
}
