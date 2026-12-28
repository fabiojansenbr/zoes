//go:build unix

package sandbox

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"github.com/creack/pty"

	"pocketd/internal/proc"
)

// claudePage is the address that ends in a code to paste back. The one claude hands a browser needs this machine's.
var (
	claudePage    = regexp.MustCompile(`(https://claude\.(?:ai|com)/\S*?oauth/authorize\?[A-Za-z0-9%=&._~+-]+)[^A-Za-z0-9%=&._~+-]`)
	claudeRefused = regexp.MustCompile(`OAuth error: ([^\r\n\x1b]+)`)
)

func claudeSignIn(ctx context.Context, env []string, dir string, found func(url string), codes <-chan string) (string, error) {
	exe, err := lookPath(env, "claude", "Install Claude Code on this machine first")
	if err != nil {
		return "", err
	}
	cmd := exec.Command(exe, "setup-token")
	cmd.Dir = dir
	cmd.Env = append(without(env, "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CONFIG_DIR", "BROWSER", "TERM"),
		"CLAUDE_CONFIG_DIR="+filepath.Join(dir, "claude"), "BROWSER=true", "TERM=xterm-256color")
	// Wide enough that the token stays on one line.
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 1000, Rows: 50})
	if err != nil {
		return "", err
	}
	go cmd.Wait()
	defer func() {
		proc.EndSession(cmd.Process.Pid, time.Second)
		f.Close()
	}()
	token, refused := make(chan string, 1), make(chan string, 1)
	go func() {
		defer close(token)
		asked := false
		first := func(c chan string, m [][]byte) {
			if m != nil {
				select {
				case c <- string(m[1]):
				default:
				}
			}
		}
		out := &watched{see: func(out []byte) {
			first(token, claudeToken.FindSubmatch(out))
			first(refused, claudeRefused.FindSubmatch(out))
			if m := claudePage.FindSubmatch(out); m != nil && !asked {
				asked = true
				found(string(m[1]))
			}
		}}
		io.Copy(out, f)
	}()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case t, ok := <-token:
			if !ok {
				return "", errors.New("Claude sign-in ended before it finished")
			}
			return t, nil
		case <-refused:
			return "", errors.New("Claude didn't accept that code. Sign in again to get a new one.")
		case code := <-codes:
			if _, err := io.WriteString(f, code); err != nil {
				return "", err
			}
			// Apart, so claude takes it as the Enter key and not as part of what was pasted.
			time.Sleep(200 * time.Millisecond)
			if _, err := io.WriteString(f, "\r"); err != nil {
				return "", err
			}
		}
	}
}
