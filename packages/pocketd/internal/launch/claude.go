package launch

import (
	"errors"
	"pocketd/internal/machine"
	"slices"

	"pocketd/internal/bots"
	"pocketd/internal/ghapp"
	"pocketd/internal/proto"
	"pocketd/internal/providers"
	"pocketd/internal/state"
)

const badClaudeEffort = "Claude's effort is low, medium, high, xhigh or max"

type claude struct{}

var claudeAccess = map[string][]string{
	"settings": nil,
	"ask":      {"--permission-mode", "default"},
	"edits":    {"--permission-mode", "acceptEdits"},
	"auto":     {"--permission-mode", "auto"},
	"full":     {"--permission-mode", "bypassPermissions"},
}

// allowBypass lets claude take bypassPermissions without starting in it.
const allowBypass = "--allow-dangerously-skip-permissions"

// chatFlags run claude for the chat: stream-json both ways, its asks to use a
// tool as control requests rather than a dialog, Full allowed so the chat
// can switch to it whatever it launched or resumed at, and its text as it
// streams, which the transcript holds only once a block is whole.
var chatFlags = []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--permission-prompt-tool", "stdio", allowBypass}

// Bots is where a Bot's claude finds the Software house: the plugin pocketd extracted, and the folder that
// holds every Team's folder. GitHub is whom a Bot of a role in a folder acts as on GitHub; nil leaves every
// Bot with no GitHub credentials, because a Bot is never the user.
type Bots struct {
	Plugin, Teams string
	GitHub        func(cwd, role string) ghapp.Env
}

// github is the env b runs in from cwd: nothing for a session that is no Bot, so it runs as it always has.
func (bs Bots) github(b *bots.Bot, cwd string) ghapp.Env {
	switch {
	case b == nil:
		return ghapp.Env{}
	case bs.GitHub == nil:
		return ghapp.NoCreds(b.Role.Spec().Name, "pocketd couldn't set up the bots' GitHub identity")
	}
	return bs.GitHub(cwd, b.Role.Spec().Name)
}

// flags run claude as b, when it starts and when it resumes: its role's agent from the plugin, which brings
// the agent's prompt, model and skills, and in a Team the team folder and the line that names it.
func (bs Bots) flags(b bots.Bot) []string {
	argv := []string{"--plugin-dir", bs.Plugin, "--agent", b.Role.Agent()}
	if b.Team != "" {
		dir := bots.TeamDir(bs.Teams, b.Team)
		argv = append(argv, "--add-dir", dir, "--append-system-prompt", bots.TeamPrompt(b.Team, dir))
	}
	return argv
}

// bot refuses a Bot anywhere but on claude, and one pocketd has no plugin to run.
func (bs Bots) bot(provider string, b *bots.Bot) *Failure {
	switch {
	case b == nil:
		return nil
	case provider != providers.Claude.ID:
		return fail("invalid_spec", "Only Claude runs bots")
	case bs.Plugin == "" || bs.Teams == "":
		return fail("bots_unavailable", "pocketd couldn't set up the bots")
	}
	return nil
}

func (claude) switchEffort(effort string) error {
	if !slices.Contains(providers.Claude.Efforts, effort) {
		return errors.New(badClaudeEffort)
	}
	return nil
}

func (claude) chat(s proto.LaunchSpec) bool { return s.Chat }

func (claude) attaches(proto.LaunchSpec) bool { return true }

// argv names the session after the prompt when there's no Worktree name.
func (c claude) argv(s proto.LaunchSpec, argv []string, name, prompt string) ([]string, bool, *Failure) {
	if s.Effort != "" && !slices.Contains(providers.Claude.Efforts, s.Effort) {
		return nil, false, fail("invalid_spec", badClaudeEffort)
	}
	if s.Plan {
		argv = append(argv, "--permission-mode", "plan")
	} else {
		argv = append(argv, claudeAccess[s.Access]...)
	}
	if c.chat(s) {
		argv = append(argv, chatFlags...)
	} else if s.Access == "full" && !s.Plan {
		argv = append(argv, allowBypass)
	}
	if s.Model != "" {
		argv = append(argv, "--model", s.Model)
	}
	if s.Effort != "" {
		argv = append(argv, "--effort", s.Effort)
	}
	if name == "" {
		name = Slug(prompt)
	}
	if name != "" {
		argv = append(argv, "-n", name)
	}
	return argv, false, nil
}

func (claude) chatResume(state.Terminal, state.Launch) ([]string, bool) { return nil, false }

func (claude) resume(t state.Terminal, l state.Launch, argv []string) []string {
	if i := slices.Index(argv, "--resume"); t.Fresh && i > 0 {
		argv = slices.Clone(argv)
		argv[i] = "--session-id"
	}
	mode := map[string]string{"edits": "acceptEdits", "auto": "auto"}[l.Access]
	if l.Access == "full" && t.KeepAccess {
		mode = "bypassPermissions"
		if !t.Chat {
			argv = append(argv, allowBypass)
		}
	}
	if l.Plan {
		mode = "plan"
	}
	if mode == "" && l.Access != "settings" {
		mode = "default"
	}
	if mode != "" {
		argv = append(argv, "--permission-mode", mode)
	}
	if l.Model != "" {
		argv = append(argv, "--model", l.Model)
	}
	if l.Effort != "" {
		argv = append(argv, "--effort", l.Effort)
	}
	if t.ResumeAt != "" {
		argv = append(argv, "--resume-session-at", t.ResumeAt)
	}
	if t.Chat {
		argv = append(argv, chatFlags...)
	}
	return argv
}

func (claude) untrusted(env []string, dir string) *Failure {
	if trustedAt(env, dir) {
		return nil
	}
	return fail("folder_not_trusted", "Trust this folder in Claude on your "+machine.Word+" first")
}

func (claude) login(exe string) []string { return []string{exe, "auth", "login"} }

func (claude) logout(exe string) []string { return []string{exe, "auth", "logout"} }
