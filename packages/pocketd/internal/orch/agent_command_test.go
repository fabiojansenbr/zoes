package orch

import (
	"context"
	"strings"
	"testing"
)

func TestAgentCommandsAreRefusedBeforeTheyEnterTheEngine(t *testing.T) {
	e := NewEngine(openTest(t), &fakeEffector{})
	defer e.Close()
	asked := false
	e.AuthorizeAgent = func(_ context.Context, caller string, cmd Command) (string, error) {
		asked = caller == "caller" && cmd.Kind == CmdMessageSend
		return "", refuse(CodeForbidden, "denied")
	}
	_, err := e.DispatchAgent(context.Background(), "caller", NewCommand("", CmdMessageSend, "remote/child", SendPayload{Text: "go"}))
	if !asked || err == nil {
		t.Fatalf("asked %v error %v", asked, err)
	}
}

func TestUserCommandsByHandDoNotAskTheAgentPolicy(t *testing.T) {
	e := NewEngine(openTest(t), &fakeEffector{})
	defer e.Close()
	asked := false
	e.AuthorizeAgent = func(context.Context, string, Command) (string, error) {
		asked = true
		return "", refuse(CodeForbidden, "denied")
	}
	_, _ = e.Dispatch(NewCommand("", CmdMessageSend, "session", SendPayload{Text: "go"}))
	if asked {
		t.Fatal("user action entered agent policy")
	}
}

func TestAnAccessCeilingNarrowsTheTaskBeforeTheLaunchIsSaved(t *testing.T) {
	st := parentState("working", 0)
	st.Session.Access = "full"
	cmd := NewCommand("c", CmdDelegate, "p", DelegatePayload{Agent: "codex", Brief: "fix", Environment: "vps"})
	cmd.AccessCeiling = "edits"
	d, err := decide(st, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if d.Delegations[0].Access != "edits" || launchPayload(t, d.Effects[0]).Access != "edits" {
		t.Fatalf("%+v", d)
	}
	if st.Session.Access != "full" {
		t.Fatal("caller's access changed")
	}
}

func TestAStepDownSaysWhetherTheMachineOrTheAgentCausedIt(t *testing.T) {
	for _, c := range []struct {
		agent, caller, ceiling string
		access, stepped        string
		byMachine              bool
	}{
		{"claude", "full", "", "full", "", false},
		{"claude", "full", "full", "full", "", false},
		{"claude", "full", "ask", "ask", "ask", true},
		{"claude", "edits", "auto", "edits", "", false},
		{"claude", "settings", "ask", "settings", "", false},
		{"codex", "auto", "", "edits", "edits", false},
		{"codex", "auto", "auto", "edits", "edits", false},
		{"codex", "full", "auto", "edits", "edits", true},
	} {
		st := parentState("working", 0)
		st.Session.Access, st.Target = c.caller, agents(c.agent)
		cmd := NewCommand("c", CmdDelegate, "p", DelegatePayload{Agent: c.agent, Brief: "fix", Environment: "vps"})
		cmd.AccessCeiling = c.ceiling
		d, err := decide(st, cmd)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if got := d.Delegations[0]; got.Access != c.access || got.SteppedDown != c.stepped || got.SteppedDownByMachine != c.byMachine {
			t.Errorf("%+v: access %q stepped %q by machine %v", c, got.Access, got.SteppedDown, got.SteppedDownByMachine)
		}
	}
}

func TestAnAgentThatNeedsMoreThanTheMachineAllowsIsRefusedNamingTheSetting(t *testing.T) {
	for _, agent := range []string{"pi", "amp"} {
		st := parentState("working", 0)
		st.Session.Access, st.Target = "full", agents(agent)
		cmd := NewCommand("c", CmdDelegate, "p", DelegatePayload{Agent: agent, Brief: "fix", Environment: "vps"})
		cmd.AccessCeiling = "ask"
		if _, err := decide(st, cmd); err == nil || !strings.Contains(err.Error(), "at most ask access (Settings › Machines › Highest access for their tasks)") {
			t.Errorf("%s: %v", agent, err)
		}
	}
}

func TestALaunchOnAMachineReportsTheStepDownItsCeilingCaused(t *testing.T) {
	st := parentState("working", 0)
	st.Session.Access = "full"
	cmd := NewCommand("c", CmdSessionCreate, "p", LaunchPayload{Agent: "codex", Prompt: "go", Env: "vps"})
	cmd.AccessCeiling = "ask"
	d, err := decide(st, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if p := launchPayload(t, d.Effects[0]); p.Access != "ask" || p.SteppedDown != "ask" {
		t.Fatalf("access %q stepped %q", p.Access, p.SteppedDown)
	}
}
