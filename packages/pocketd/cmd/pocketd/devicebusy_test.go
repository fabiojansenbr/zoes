package main

import (
	"encoding/json"
	"testing"

	"pocketd/internal/agent"
	"pocketd/internal/hub"
	"pocketd/internal/terminal"
	"pocketd/internal/timeline"
)

func TestADeviceMayBeInUseWhileAnAgentOrATerminalRunsSomething(t *testing.T) {
	reg := agent.NewRegistry(hub.New())
	a := reg.Restore(agent.Restored{ID: "a", Cwd: "/w", Provider: "claude", Terminal: "t1"}, quietDriver{})
	shell, chat := terminal.Info{ID: "t2"}, terminal.Info{ID: "t1", Foreground: "pocketd pipe claude"}
	is := func(want bool, when string) {
		t.Helper()
		if got := mayUseDevice(reg, []terminal.Info{chat, shell}); got != want {
			t.Fatalf("%s: %v", when, got)
		}
	}
	is(false, "an idle chat and a shell at its prompt")
	shell.Foreground = "flutter run"
	is(true, "a command in a terminal")
	shell.Foreground = ""

	a.Working()
	is(true, "an agent on a turn")
	a.Timeline.Apply(timeline.Event{Kind: "tool_start", ToolUseID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"adb logcat","run_in_background":true}`)}, 1)
	a.Timeline.Apply(timeline.Event{Kind: "tool_background", ToolUseID: "c1", TaskID: "b1"}, 1)
	a.TurnEnded(false)
	if reg.Busy() {
		t.Fatal("the turn hasn't ended, so this shows nothing")
	}
	is(true, "a command the agent left running past its turn")
	a.Timeline.Apply(timeline.Event{Kind: "tool_end", TaskID: "b1", OK: true}, 2)
	is(false, "once that ended")
}
