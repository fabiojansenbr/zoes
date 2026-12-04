package main

import (
	"errors"
	"flag"
	"io"
	"testing"

	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

func parseBotsGitHubAppArgs(args ...string) (botsGitHubApp, error) {
	flags := flag.NewFlagSet("t", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return parseBotsGitHubApp(flags, args)
}

func TestSettingTheBotsAppTakesItsIdAndKey(t *testing.T) {
	r, err := parseBotsGitHubAppArgs("--app-id", "123456", "--key", "/tmp/app.pem")
	if want := (botsGitHubApp{id: "123456", key: "/tmp/app.pem"}); err != nil || r != want {
		t.Fatalf("r = %+v, err = %v", r, err)
	}
}

func TestClearingTheBotsAppTakesNothingElse(t *testing.T) {
	r, err := parseBotsGitHubAppArgs("--clear")
	if want := (botsGitHubApp{clear: true}); err != nil || r != want {
		t.Fatalf("r = %+v, err = %v", r, err)
	}
}

func TestTheBotsAppNeedsANumericIdAndAKeyOrClearAlone(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--app-id", "123456"},
		{"--key", "/tmp/app.pem"},
		{"--app-id", "my-app", "--key", "/tmp/app.pem"},
		{"--clear", "--app-id", "123456"},
		{"--app-id", "123456", "--key", "/tmp/app.pem", "extra"},
	} {
		if _, err := parseBotsGitHubAppArgs(args...); !errors.Is(err, errUsage) {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestBotSessionIsTheBotRunningInTheTerminalAndItsRepository(t *testing.T) {
	agents := []proto.AgentSummary{
		{ID: "a1", TerminalID: "t1", Cwd: "/w/one", Bot: &proto.Bot{Role: "dev", Name: "Dev"}},
		{ID: "a2", TerminalID: "t2", Cwd: "/w/two"},
	}
	repoOf := func(cwd string) string {
		if cwd == "/w/one" {
			return "tiny/proxy"
		}
		return ""
	}
	if got := botSession(agents, "t1", repoOf); got != (peer.BotSession{Bot: true, Repo: "tiny/proxy"}) {
		t.Errorf("the bot's terminal = %+v", got)
	}
	for _, id := range []string{"t2", "t3", ""} {
		if got := botSession(agents, id, repoOf); got != (peer.BotSession{}) {
			t.Errorf("terminal %q = %+v, want no bot", id, got)
		}
	}
}
