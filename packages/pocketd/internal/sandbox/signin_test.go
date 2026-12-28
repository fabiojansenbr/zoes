//go:build unix

package sandbox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pocketd/internal/proto"
)

// fakeClaude prints what claude 2.1.358 does: a long address for the browser it opens, a short one to paste a code from.
const fakeClaude = `#!/bin/bash
[ -z "$CLAUDE_CODE_OAUTH_TOKEN" ] && [ -n "$CLAUDE_CONFIG_DIR" ] && [ -t 0 ] || exit 9
stty raw -echo
"$BROWSER" 'https://claude.com/cai/oauth/authorize?redirect_uri=http%3A%2F%2Flocalhost%3A5%2Fcallback'
printf 'Browser did not open? Use the URL below to sign in\r\n\r\nhttps://claude.ai/oauth/authorize?Zk3-_short\033[0m\r\n\r\nPaste code here if prompted > '
code=
# macOS has bash 3.2, whose read has no -N. With -n the Enter key reads as nothing, or as itself.
while IFS= read -r -n 1 c && [ -n "${c%$'\r'}" ]; do code=$code$c; done
if [ "$code" = good#1 ]; then
  printf '\033[32msk-ant-oat01-new_Token-1\033[0m\r\n'
else
  printf 'OAuth error: That code was not accepted.\r\nPress Enter to retry'
fi
sleep 30
`

// signingIn is a Claude sign-in waiting for its code, and how it ends.
func signingIn(t *testing.T) (*Service, chan error) {
	t.Helper()
	w, s, _ := setup(t)
	s.Env = func() []string { return append(w.env(w.here)(), "CLAUDE_CODE_OAUTH_TOKEN=mine") }
	write(t, w.here+"/bin/claude", fakeClaude, 0o755)
	done := make(chan error, 1)
	url, err := s.SignInClaude(context.Background(), func(err error) { done <- err })
	if err != nil || url != "https://claude.ai/oauth/authorize?Zk3-_short" {
		t.Fatalf("page %q, %v", url, err)
	}
	return s, done
}

func ending(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the sign-in never ended")
		return nil
	}
}

func TestAClaudeSignInTakesTheCodeItsPageGaveAndKeepsTheToken(t *testing.T) {
	s, done := signingIn(t)
	if s.ClaudeCode(context.Background(), "good") == nil {
		t.Fatal("took half a code")
	}
	if err := s.ClaudeCode(context.Background(), " good#1\n"); err != nil {
		t.Fatal(err)
	}
	if err := ending(t, done); err != nil || s.Store.Load().Claude != "sk-ant-oat01-new_Token-1" {
		t.Fatalf("kept %q, %v", s.Store.Load().Claude, err)
	}
	if s.ClaudeCode(context.Background(), "good#1") == nil {
		t.Fatal("took a code with no sign-in under way")
	}
}

func TestACodeClaudeRefusesEndsTheSignInAndKeepsTheTokenBefore(t *testing.T) {
	s, done := signingIn(t)
	if err := s.ClaudeCode(context.Background(), "bad#1"); err != nil {
		t.Fatal(err)
	}
	if err := ending(t, done); err == nil || !strings.Contains(err.Error(), "didn't accept") || s.Store.Load().Claude != "sk-ant-oat01-x" {
		t.Fatalf("kept %q, %v", s.Store.Load().Claude, err)
	}
}

func TestACancelledSignInKeepsTheTokenBefore(t *testing.T) {
	s, done := signingIn(t)
	s.CancelSignIn()
	eventually(t, "end", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.signin == nil })
	select {
	case err := <-done:
		t.Fatalf("a cancelled sign-in reported %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if got := s.Store.Load().Claude; got != "sk-ant-oat01-x" {
		t.Fatalf("token = %q", got)
	}
}

func TestASignInWithoutClaudeCodeSaysWhatToInstall(t *testing.T) {
	_, s, _ := setup(t)
	s.Env = func() []string { return []string{"PATH=/nowhere"} }
	if _, err := s.SignInClaude(context.Background(), func(error) {}); err == nil || !strings.Contains(err.Error(), "Install Claude Code") {
		t.Fatalf("err = %v", err)
	}
}

func TestAGitHubTokenIsKeptOnlyOnceGitHubSaysWhoseItIs(t *testing.T) {
	_, s, _ := setup(t)
	expires := ""
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" || r.Header.Get("Authorization") != "Bearer github_pat_good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if expires != "" {
			w.Header().Set(expiryHeader, expires)
		}
		w.Write([]byte(`{"login":"ada","name":"Ada","avatar_url":"https://avatars.example/ada"}`))
	}))
	t.Cleanup(api.Close)
	s.GitHub = api.URL
	for _, bad := range []string{"github_pat_bad", "two\nlines"} {
		if err := s.SignInGitHub(context.Background(), bad); !errors.Is(err, errGitHubToken) || s.Store.Load().GitHub != "gho_x" {
			t.Fatalf("%q: %v, kept %q", bad, err, s.Store.Load().GitHub)
		}
	}
	at := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	for _, c := range []struct {
		says string
		want int64
	}{{"2027-03-01 10:00:00 UTC", at}, {"2027-03-01 03:00:00 -0700", at}, {"", 0}} {
		expires = c.says
		if err := s.SignInGitHub(context.Background(), "github_pat_good"); err != nil {
			t.Fatal(err)
		}
		if a := s.Store.Load(); a.GitHub != "github_pat_good" || a.User != (proto.SandboxGitHub{Login: "ada", Name: "Ada", Avatar: "https://avatars.example/ada", Expires: c.want}) {
			t.Fatalf("kept %+v", a)
		}
	}
	if err := s.SignOut("github"); err != nil || s.Account(context.Background(), "").GitHub != nil || s.Store.Load().Claude == "" {
		t.Fatalf("signed out: %v", err)
	}
}
