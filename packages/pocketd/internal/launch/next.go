package launch

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"pocketd/internal/accounts"
	"pocketd/internal/agent"
	"pocketd/internal/naming"
	"pocketd/internal/nextprompt"
	"pocketd/internal/providers"
)

// Suggest guesses the message a's user would send next, on the cheap model
// naming runs; "" when its agent has no such run or there's nothing to guess.
func (l *Launcher) Suggest(a *agent.Agent) (string, error) {
	if t := a.Turn(); t != "idle" && t != "done" {
		return "", errors.New("The agent is still working")
	}
	items, _ := a.Timeline.Page(0, 1<<20)
	transcript := nextprompt.Context(items)
	if transcript == "" {
		return "", nil
	}
	env := l.env(a)
	exe, ok := l.find(a.Provider(), env)
	if !ok {
		return "", nil
	}
	argv := naming.Command(a.Provider(), exe)
	if argv == nil {
		return "", nil
	}
	if a.Provider() == providers.Claude.ID {
		// Runs after every turn: the user's hooks mustn't take it for a session, nor --resume list it. The session is
		// untrusted text, so neither CLI gets tools it could be talked into using.
		argv = append(argv, "--no-session-persistence", "--settings", `{"disableAllHooks":true}`, "--tools", "")
	} else {
		argv = slices.Insert(argv, 2, "--ephemeral", "-s", "read-only")
	}
	if !filepath.IsAbs(exe) {
		argv = InShell(shellOf(env), argv)
	}
	out, err := naming.Run(context.Background(), argv, nextprompt.Prompt(transcript), env)
	if err != nil {
		return "", err
	}
	return nextprompt.Parse(out), nil
}

// env runs a's provider on a's own account, as its shell would.
func (l *Launcher) env(a *agent.Agent) []string {
	env := l.d.LoginEnv()
	id := a.Summary().Account
	if l.d.Accounts == nil || id == "" {
		return env
	}
	account := l.d.Accounts.Env(a.Provider(), id)
	if account == nil {
		return env
	}
	return slices.Concat(slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(accounts.Unset, k)
	}), account)
}
