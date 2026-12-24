//go:build unix

package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"pocketd/internal/accounts"
	"pocketd/internal/state"
)

// The SessionStart hook may get to the new presence before attach has
// started following the saved transcript. The shared chat already contains
// that history. Only lines written after SessionStart should be appended.
func TestContextReturnBeforeClaudeTranscriptAttach(t *testing.T) {
	d := newDaemon(t)
	pr := chatIn(t, d)
	path := transcript(t, "already reviewed")
	id := pr.t.Info().ID
	d.mu.Lock()
	d.restoring = map[string]*hint{id: {a: pr.a, pr: pr, moved: true, saved: state.Terminal{
		TerminalID: id, Provider: "claude", SwitchingProvider: true, ConversationID: "original", TranscriptPath: path,
	}}}
	d.mu.Unlock()
	d.sessionStart(pr, hookInput{SessionID: "original", TranscriptPath: path, Source: "resume"})
	appendLine(t, path, userLine("new message"))
	eventually(t, "new prompt", func() bool {
		items, _ := pr.a.Timeline.Page(0, 10)
		return len(items) > 0 && items[len(items)-1].Text == "new message"
	})
	items, _ := pr.a.Timeline.Page(0, 10)
	if len(items) != 1 {
		t.Fatalf("replayed old context on return: %d items", len(items))
	}
}

// agyOnWork is a store whose Antigravity default is a signed-in account named work.
func agyOnWork(t *testing.T) *accounts.Store {
	t.Helper()
	root := t.TempDir()
	agy := filepath.Join(root, "antigravity", "work", "antigravity-cli")
	os.MkdirAll(agy, 0o700)
	os.WriteFile(filepath.Join(agy, "antigravity-oauth-token"), []byte(`{"token":{"refresh_token":"1//x"}}`), 0o600)
	os.WriteFile(filepath.Join(root, "accounts.json"), []byte(`{"accounts":[{"id":"work","provider":"antigravity"}],"defaults":{"antigravity":"work"}}`), 0o600)
	return &accounts.Store{Root: root, Home: t.TempDir()}
}

func TestAHandoffToAntigravityRunsOnItsDefaultAccount(t *testing.T) {
	d := newDaemon(t)
	d.Accounts = agyOnWork(t)
	pr := chatIn(t, d)
	pr.typed = false
	pr.a.SetChatOnly(true)
	d.sessionStart(pr, hookInput{SessionID: "original", TranscriptPath: transcript(t, "hi"), Source: "startup"})
	// The transcript may still be coming in, which refuses the handoff until it settles.
	eventually(t, "a handoff to work", func() bool {
		_, dst, err := d.prepareContext(pr, "antigravity", "")
		return err == nil && dst.Account == "work"
	})
}
