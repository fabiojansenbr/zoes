package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"pocketd/internal/hosts"
)

// sendWithin bounds a send no start waits for.
const sendWithin = time.Minute

// sendScript keeps what its stdin holds, a line each: Claude's token and GitHub's. An empty one takes away what an
// earlier send left, and no other login. %s is pocketd's home on the machine.
const sendScript = `umask 077
IFS= read -r claude; IFS= read -r github
home="$HOME/%[1]s"
mkdir -p "$home" || exit 1
put() { printf '%%b' "$2" > "$1.new" && mv "$1.new" "$1" || exit 1; }
if [ -n "$claude" ]; then
  put "$home/claude.token" "$claude"
  [ -e "$HOME/.claude.json" ] || echo '{"hasCompletedOnboarding":true}' > "$HOME/.claude.json"
else
  rm -f "$home/claude.token"
fi
if [ -n "$github" ]; then
  mkdir -p "$HOME/.config/gh"
  : > "$home/github.sent" || exit 1
  put "$HOME/.config/gh/hosts.yml" "github.com:\n    oauth_token: $github\n    git_protocol: https\n"
  put "$HOME/.git-credentials" "https://x-access-token:$github@github.com\n"
  git config --global credential.helper store || exit 1
elif [ -e "$home/github.sent" ]; then
  rm -f "$HOME/.config/gh/hosts.yml" "$HOME/.git-credentials" "$home/github.sent"
fi`

// send puts the sign-ins on the machine, unless it has these since it last connected.
func (s *Service) send(ctx context.Context, m Machine) error {
	release, err := s.hold(ctx, m.ID+" sign-ins")
	if err != nil {
		return err
	}
	defer release()
	a := s.Store.Load()
	which := a.signIns()
	s.mu.Lock()
	has, gone := s.sent[m.ID] == which, s.going[m.ID] || s.machine(m.ID) == nil
	s.mu.Unlock()
	switch {
	case gone:
		return ErrUnknown
	case has:
		return nil
	}
	if err := s.Machines.Run(ctx, m.Host, fmt.Sprintf(sendScript, s.Dir), []byte(a.Claude+"\n"+a.GitHub+"\n")); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine(m.ID) != nil {
		s.sent[m.ID] = which
	}
	return nil
}

// signIns tells one set of tokens from another without holding any.
func (a Account) signIns() string {
	sum := sha256.Sum256([]byte(a.Claude + "\n" + a.GitHub))
	return hex.EncodeToString(sum[:])
}

func (s *Service) sendNow() {
	s.mu.Lock()
	ctx := s.ctx
	s.mu.Unlock()
	if ctx != nil {
		s.sendAll(ctx)
	}
}

// sendAll starts sending the sign-ins to every connected machine without them.
func (s *Service) sendAll(ctx context.Context) {
	which := s.Store.Load().signIns()
	up := map[string]bool{}
	for _, e := range s.Machines.List() {
		up[e.ID] = e.Link.State == hosts.StateOnline
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.machines {
		if m.Host == "" || !up[m.Host] {
			delete(s.sent, m.ID)
			continue
		}
		if s.sent[m.ID] == which || s.sending[m.ID] || s.going[m.ID] {
			continue
		}
		s.sending[m.ID] = true
		go func(m Machine) {
			within, cancel := context.WithTimeout(ctx, sendWithin)
			defer cancel()
			err := s.send(within, m)
			logged("sign-ins", err)
			s.mu.Lock()
			delete(s.sending, m.ID)
			s.mu.Unlock()
			if err == nil {
				// They may have changed, or the machine dropped off, meanwhile.
				s.sendAll(ctx)
			}
		}(*m)
	}
}
