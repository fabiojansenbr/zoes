package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type turn struct {
	ItemSeq int64  `json:"itemSeq"`
	Files   int    `json:"files"`
	Added   int    `json:"added"`
	Status  string `json:"status"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

func recorded(id string) func(Message) bool {
	return func(m Message) bool { return m.Type == "checkpoint.update" && m.AgentID == id }
}

func turnsOf(t *testing.T, p *Phone, id string) []turn {
	t.Helper()
	req := fmt.Sprintf("l-%d", time.Now().UnixNano())
	p.Send(map[string]any{"type": "checkpoint.list", "id": req, "agentId": id})
	var got struct {
		Turns []turn `json:"turns"`
	}
	m := p.WaitFor("checkpoint.list", func(m Message) bool { return (m.Type == "checkpoint.list" || m.Type == "error") && m.ID == req })
	if m.Type == "error" {
		t.Fatalf("checkpoint.list: %s", m.Raw)
	}
	json.Unmarshal([]byte(m.Raw), &got)
	return got.Turns
}

type preview struct {
	Paths   []string `json:"paths"`
	Edited  []string `json:"edited"`
	Others  []string `json:"others"`
	Commits int      `json:"commits"`
	Files   bool     `json:"files"`
	Reason  string   `json:"reason"`
}

func previewOf(t *testing.T, p *Phone, id string, seq int64) preview {
	t.Helper()
	req := fmt.Sprintf("p-%d", seq)
	p.Send(map[string]any{"type": "checkpoint.preview", "id": req, "agentId": id, "itemSeq": seq})
	m := p.WaitFor("checkpoint.preview", func(m Message) bool { return (m.Type == "checkpoint.preview" || m.Type == "error") && m.ID == req })
	if m.Type == "error" {
		t.Fatalf("checkpoint.preview: %s", m.Raw)
	}
	var got preview
	json.Unmarshal([]byte(m.Raw), &got)
	return got
}

type rewound struct {
	Prompt   string   `json:"prompt"`
	Restored []string `json:"restored"`
	Removed  []string `json:"removed"`
}

func rewind(t *testing.T, p *Phone, id string, seq int64, files bool) rewound {
	t.Helper()
	req := fmt.Sprintf("r-%d", seq)
	p.Send(map[string]any{"type": "checkpoint.rewind", "id": req, "agentId": id, "itemSeq": seq, "files": files})
	m := p.WaitFor("checkpoint.rewind", func(m Message) bool { return (m.Type == "checkpoint.rewind" || m.Type == "error") && m.ID == req })
	if m.Type == "error" {
		t.Fatalf("checkpoint.rewind: %s", m.Raw)
	}
	var got rewound
	json.Unmarshal([]byte(m.Raw), &got)
	return got
}

// promptOnceSettled sends text, again while the agent comes back from a restart, and waits for want.
func promptOnceSettled(t *testing.T, p *Phone, id, text string, want ...func(Message) bool) {
	t.Helper()
	for try := 0; ; try++ {
		req := fmt.Sprint("ps-", time.Now().UnixNano())
		p.Send(map[string]any{"type": "agent.prompt", "id": req, "agentId": id, "text": text})
		got := p.WaitFor("the prompt taken", func(m Message) bool {
			want = slices.DeleteFunc(want, func(ok func(Message) bool) bool { return ok(m) })
			return (m.Type == "error" || m.Type == "ack") && m.ID == req
		})
		if got.Type == "ack" {
			break
		}
		if got.Code != "agent_resuming" || try == 100 {
			t.Fatalf("got %s", got.Raw)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(want) > 0 {
		p.WaitAll(text, want...)
	}
}

func TestAChatRewoundToAPromptGoesBackToBeforeItInFilesAndConversation(t *testing.T) {
	h, phone, term, id := chatClaude(t)
	rewindsFilesAndConversation(t, h, phone, term, id, "resumed at: ")
}

func TestACodexChatRewoundToAPromptGoesBackToBeforeItInFilesAndConversation(t *testing.T) {
	h, phone, term, id := chatCodex(t, nil)
	rewindsFilesAndConversation(t, h, phone, term, id, "revert: before ")
}

func TestAPiChatRewoundToAPromptGoesBackToBeforeItInFilesAndConversation(t *testing.T) {
	for _, provider := range []string{"pi", "omp"} {
		t.Run(provider, func(t *testing.T) {
			h, phone, term, id := chatPi(t, provider, nil)
			rewindsFilesAndConversation(t, h, phone, term, id, "fork: ")
		})
	}
}

func TestAnACPChatRewoundToAPromptGoesOnInANewSessionThatCarriesTheConversationKept(t *testing.T) {
	for _, provider := range []string{"antigravity", "opencode", "cursor", "grok", "hermes"} {
		t.Run(provider, func(t *testing.T) {
			h, phone, term, id := chatACP(t, provider, nil)
			rewindsFilesAndConversation(t, h, phone, term, id, "")
		})
	}
}

// rewindsFilesAndConversation has the chat id write three turns, rewinds it to the second, and checks the files,
// the timeline, the turns kept and the agent's own history; the agent shows settled on term once it went back.
func rewindsFilesAndConversation(t *testing.T, h *Harness, phone *Phone, term, id, settled string) {
	t.Helper()
	notes := filepath.Join(h.Repo, "notes.txt")
	for _, text := range []string{"put-file notes.txt one", "put-file notes.txt two", "put-file extra/made.txt new"} {
		phone.Prompt(id, text)
		phone.WaitAll(text, streamOf(id, "assistant", "echo: wrote "+strings.Fields(text)[1]), statusOf(id, "done"), recorded(id))
	}
	turns := turnsOf(t, phone, id)
	if len(turns) != 3 {
		t.Fatalf("turns %+v", turns)
	}
	for i, tn := range turns {
		if tn.Files != 1 || tn.Added != 1 || tn.Status != "captured" || tn.End == "" {
			t.Fatalf("turn %d: %+v", i, tn)
		}
	}
	if tree := func(c string) string { return gitOut(t, h.Repo, "rev-parse", c+"^{tree}") }; tree(turns[1].Start) != tree(turns[0].End) {
		t.Fatalf("the second turn didn't start where the first ended: %+v", turns)
	}
	os.WriteFile(filepath.Join(h.Repo, "mine.txt"), []byte("the user's\n"), 0o644)

	pv := previewOf(t, phone, id, turns[1].ItemSeq)
	if !slices.Equal(pv.Paths, []string{"extra/made.txt", "notes.txt"}) || len(pv.Edited) != 0 || !pv.Files {
		t.Fatalf("preview %+v", pv)
	}
	got := rewind(t, phone, id, turns[1].ItemSeq, true)
	if got.Prompt != "put-file notes.txt two" || !slices.Equal(got.Restored, []string{"notes.txt"}) || !slices.Equal(got.Removed, []string{"extra/made.txt"}) {
		t.Fatalf("rewound %+v", got)
	}
	if b, _ := os.ReadFile(notes); string(b) != "one\n" {
		t.Fatalf("notes.txt = %q", b)
	}
	if _, err := os.Stat(filepath.Join(h.Repo, "extra")); !os.IsNotExist(err) {
		t.Fatal("the folder the third turn made stayed")
	}
	if b, _ := os.ReadFile(filepath.Join(h.Repo, "mine.txt")); string(b) != "the user's\n" {
		t.Fatal("a file no turn wrote changed")
	}
	if settled != "" {
		h.WaitScreen(term, settled)
	}
	if left := turnsOf(t, phone, id); len(left) != 1 || left[0].ItemSeq != turns[0].ItemSeq {
		t.Fatalf("turns left %+v", left)
	}
	if tl := timelineOf(phone, id); slices.ContainsFunc(tl, func(s string) bool { return strings.Contains(s, "two") || strings.Contains(s, "made") }) {
		t.Fatalf("the timeline kept the dropped turns: %q", tl)
	}
	promptOnceSettled(t, phone, id, "history", streamOf(id, "assistant", "echo: put-file notes.txt one"), statusOf(id, "done"), recorded(id))
	if tl := timelineOf(phone, id); !slices.Contains(tl, "user history") || !slices.Contains(tl, "user put-file notes.txt one") {
		t.Fatalf("the timeline lost the turn kept or the next one: %q", tl)
	}
	if after := turnsOf(t, phone, id); len(after) != 2 {
		t.Fatalf("the turn after the rewind has no checkpoint: %+v", after)
	}
}

func TestAChatRewoundWithoutFilesLeavesThemAsTheyAre(t *testing.T) {
	h, phone, term, id := chatClaude(t)
	for _, text := range []string{"put-file a.txt one", "put-file a.txt two"} {
		phone.Prompt(id, text)
		phone.WaitAll(text, streamOf(id, "assistant", "echo: wrote a.txt"), statusOf(id, "done"), recorded(id))
	}
	turns := turnsOf(t, phone, id)
	if len(turns) != 2 {
		t.Fatalf("turns %+v\n%s", turns, pocketdLog(t, h))
	}
	got := rewind(t, phone, id, turns[1].ItemSeq, false)
	if got.Prompt != "put-file a.txt two" || len(got.Restored)+len(got.Removed) != 0 {
		t.Fatalf("%+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Repo, "a.txt")); string(b) != "two\n" {
		t.Fatalf("a.txt = %q", b)
	}
	h.WaitScreen(term, "resumed at: ")
	promptOnceSettled(t, phone, id, "history", streamOf(id, "assistant", "echo: put-file a.txt one"))
}

func TestRewindingAChatsFirstPromptStartsItsConversationOver(t *testing.T) {
	h, phone, term, id := chatClaude(t)
	phone.Prompt(id, "put-file a.txt one")
	phone.WaitAll("the turn", streamOf(id, "assistant", "echo: wrote a.txt"), statusOf(id, "done"), recorded(id))
	turns := turnsOf(t, phone, id)
	if len(turns) != 1 {
		t.Fatalf("turns %+v", turns)
	}
	rewind(t, phone, id, turns[0].ItemSeq, true)
	if _, err := os.Stat(filepath.Join(h.Repo, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("the file the first turn made stayed")
	}
	h.WaitScreen(term, "new session: ")
	promptOnceSettled(t, phone, id, "history", streamOf(id, "assistant", "echo: "), statusOf(id, "done"))
	if tl := timelineOf(phone, id); slices.Contains(tl, "user write a.txt one") {
		t.Fatalf("the timeline kept the first prompt: %q", tl)
	}
}

func TestRewindingACodexChatsFirstPromptRevertsItsWholeThread(t *testing.T) {
	h, phone, term, id := chatCodex(t, nil)
	phone.Prompt(id, "put-file a.txt one")
	phone.WaitAll("the turn", streamOf(id, "assistant", "echo: wrote a.txt"), statusOf(id, "done"), recorded(id))
	turns := turnsOf(t, phone, id)
	if len(turns) != 1 {
		t.Fatalf("turns %+v", turns)
	}
	rewind(t, phone, id, turns[0].ItemSeq, true)
	if _, err := os.Stat(filepath.Join(h.Repo, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("the file the first turn made stayed")
	}
	h.WaitScreen(term, "revert: before ")
	promptOnceSettled(t, phone, id, "history", streamOf(id, "assistant", "echo: "), statusOf(id, "done"))
}

func TestAChatsLaunchPromptIsATurnWithItsOwnChanges(t *testing.T) {
	h := Start(t, launchReady(""))
	phone := h.Owner()
	create(phone, "r1", inRepo(h, map[string]any{"chat": true, "prompt": "put-file notes.txt one"}))
	made := reply(phone, "agent.created", "error")
	if made.Type != "agent.created" {
		t.Fatalf("got %s", made.Raw)
	}
	phone.WaitFor("the launch prompt's turn", recorded(made.AgentID))
	if turns := turnsOf(t, phone, made.AgentID); len(turns) != 1 || turns[0].Files != 1 || turns[0].Added != 1 || turns[0].Status != "captured" {
		t.Fatalf("turns %+v", turns)
	}
}
