package main

import (
	"io"
	"os"

	"pocketd/internal/bots"
	"pocketd/internal/proc"
)

// guard is the Software house plugin's PreToolUse hook: it prints a deny for what a Bot leaves to the client,
// and nothing otherwise, so a failure lets the call go on as if there were no hook. teams holds every Team's
// folder. The hook names this binary and the folder when the plugin is extracted, so it needs no env.
func guard(teams string) error {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return nil
	}
	os.Stdout.Write(bots.Hook(input, bots.Session{Teams: teams, Bot: sessionBot(), Git: bots.LocalGit}))
	return nil
}

// sessionBot is the Bot whose claude runs this hook, read from the argv of the nearest claude above it that
// was started as one: the hook's input names a subagent's own type for the subagent's calls, and no Team.
func sessionBot() *bots.Bot {
	pid := os.Getppid()
	for range 16 {
		if pid <= 1 {
			return nil
		}
		if p, err := proc.Read(pid); err == nil {
			if b := bots.SessionBot(p.Argv); b != nil {
				return b
			}
		}
		parent, err := proc.Parent(pid)
		if err != nil {
			return nil
		}
		pid = parent
	}
	return nil
}
