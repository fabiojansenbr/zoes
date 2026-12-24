package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"pocketd/internal/handoff"
	"pocketd/internal/orch"
	"pocketd/internal/state"
	"pocketd/internal/statedb/dbtest"
)

func withoutStore(t *testing.T) (*orchestrator, string) {
	t.Helper()
	home := t.TempDir()
	store, err := orch.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return &orchestrator{store: store}, home
}

func TestAFirstStartTakesInASessionPerTerminalFromTerminalsJson(t *testing.T) {
	o, home := withoutStore(t)
	raw, err := os.ReadFile("testdata/terminals.json")
	if err != nil {
		t.Fatal(err)
	}
	path := state.Path(home)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, raw, 0o600)

	f := o.restoring(path)

	if len(f.Terminals) != 2 {
		t.Fatalf("restoring %+v", f)
	}
	s, _ := o.store.Session("a-2")
	if s == nil || s.Conversation != "c2" || s.Access != "edits" || s.Model != "opus" || s.Effort != "high" || s.Agent != "claude" || s.Terminal != "t-2" || !s.Chat || !s.Pinned || s.CreatedAt != 1700000000000 {
		t.Fatalf("session %+v", s)
	}
	saved, _ := o.store.Restorable()
	var e state.Terminal
	json.Unmarshal(saved["a-2"], &e)
	if e.TranscriptPath != "/h/.claude/projects/-w-repo/c2.jsonl" || e.Launch == nil || !e.Launch.Plan {
		t.Fatalf("saved %s", saved["a-2"])
	}

	os.Remove(path)
	if again := o.restoring(path); len(again.Terminals) != 1 || again.Terminals[0].AgentID != "a-2" {
		t.Fatalf("without the file %+v", again)
	}
}

func TestWhateverLaunchesASessionABotRanHasItAskUntilItIsSavedSoAndAnyOtherKeepsItsAccess(t *testing.T) {
	o, home := withoutStore(t)
	db := dbtest.Open(t, filepath.Join(home, "pocketd.db"))
	if _, err := db.Exec(`INSERT INTO ask_first (agent) VALUES ('a-bot')`); err != nil {
		t.Fatal(err)
	}
	var launched []state.Terminal
	resume := o.asking(db, func(e state.Terminal) (string, []string, string) {
		launched = append(launched, e)
		return "", nil, ""
	})
	bot := state.Terminal{TerminalID: "t-1", AgentID: "a-bot", Launch: &state.Launch{Access: "auto", Model: "opus"}}
	mine := state.Terminal{TerminalID: "t-2", AgentID: "a-mine", Launch: &state.Launch{Access: "auto"}}

	resume(bot)
	resume(mine)

	if got := *launched[0].Launch; got.Access != "ask" || got.Model != "opus" {
		t.Fatalf("the bot's session comes back with %+v", got)
	}
	if got := launched[1].Launch.Access; got != "auto" {
		t.Fatalf("the other session comes back with %s", got)
	}

	o.saved(state.File{Terminals: []state.Terminal{bot, mine}})
	o.settleAsked(db)
	if resume(bot); launched[2].Launch.Access != "ask" {
		t.Fatal("it stopped being owed while the store still held it acting unasked")
	}

	o.saved(state.File{Terminals: []state.Terminal{launched[2], mine}})
	o.settleAsked(db)
	if resume(bot); launched[3].Launch.Access != "auto" {
		t.Fatalf("the access its owner gave it later came back as %s", launched[3].Launch.Access)
	}
}

func TestWhatABotsSessionAskedForAndNotStartedIsCancelledOnce(t *testing.T) {
	o, home := withoutStore(t)
	db := dbtest.Open(t, filepath.Join(home, "pocketd.db"))
	if _, err := db.Exec(`INSERT INTO ask_first (agent) VALUES ('a-bot')`); err != nil {
		t.Fatal(err)
	}
	queue := func(task, parent string) {
		t.Helper()
		if err := o.store.Tx(func(tx *orch.Tx) error {
			_, err := tx.Exec(`INSERT INTO delegations (task_id, parent_id, access, status, created_at) VALUES (?, ?, 'auto', 'queued', 1)`, task, parent)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	status := func(task string) string {
		t.Helper()
		ts, err := o.store.Delegations(`task_id = ?`, task)
		if err != nil || len(ts) != 1 {
			t.Fatalf("task %s: %+v, %v", task, ts, err)
		}
		return ts[0].Status
	}
	queue("bots", "a-bot")
	queue("mine", "a-mine")

	o.endUnstarted(db)

	if got := status("bots"); got != orch.TaskCancelled {
		t.Fatalf("the worker a bot left waiting is %s", got)
	}
	if got := status("mine"); got != orch.TaskQueued {
		t.Fatalf("another session's worker is %s", got)
	}

	queue("later", "a-bot")
	o.endUnstarted(db)

	if got := status("later"); got != orch.TaskQueued {
		t.Fatalf("what the session asked for once bots were gone is %s", got)
	}
}

func TestAnUpgradeFromAPocketdWithoutTheStoreTakesInWhatItHandsDown(t *testing.T) {
	o, _ := withoutStore(t)
	f, err := handoff.Read("../../internal/handoff/testdata/format1.json")
	if err != nil {
		t.Fatal(err)
	}
	var handed []state.Terminal
	for _, e := range f.Terminals {
		handed = append(handed, e.Saved)
	}

	o.takeIn(handed)

	s, _ := o.store.Session("a-1")
	if s == nil || s.Conversation != "c1" || s.Terminal != "t-1" || s.Status != "working" || s.CreatedAt != 7 {
		t.Fatalf("session %+v", s)
	}
	if saved, _ := o.store.Restorable(); len(saved) != 1 || saved["a-1"] == nil {
		t.Fatalf("restorable %q", saved)
	}
}
