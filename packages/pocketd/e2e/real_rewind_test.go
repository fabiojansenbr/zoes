//go:build !windows

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// realAgents has the harness's sessions run the claude and codex on this machine, signed in as its user, instead of
// the fakes: PATH drops the fakes and the account dispatchers, and each agent keeps its own config folder. It goes
// after launchReady, whose login profiles it replaces.
func realAgents(h *Harness) {
	real := os.Getenv("HOME")
	path := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		return strings.HasPrefix(dir, binDir) || strings.Contains(dir, "/agent-accounts/")
	})
	env := map[string]string{
		// The agents find their sign-ins under the user's own home; pocketd keeps its state in the harness's.
		"HOME":              real,
		"PATH":              strings.Join(path, string(os.PathListSeparator)),
		"CLAUDE_CONFIG_DIR": filepath.Join(real, ".claude"),
		"CODEX_HOME":        filepath.Join(real, ".codex"),
	}
	h.Env = slices.DeleteFunc(h.Env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		_, set := env[name]
		return set && name != "HOME" || name == "CLAUDE_CODE_SANDBOXED"
	})
	var sh strings.Builder
	for name, value := range env {
		if name != "HOME" {
			h.Env = append(h.Env, name+"="+value)
		}
		fmt.Fprintf(&sh, "export %s='%s'\n", name, value)
	}
	for _, name := range []string{".zshenv", ".bash_profile", ".profile"} {
		if err := os.WriteFile(filepath.Join(h.Home, name), []byte(sh.String()), 0o644); err != nil {
			h.t.Fatal(err)
		}
	}
}

// TestARealChatRewoundToAPromptForgetsItAndPutsItsFilesBack runs the rewind with the agents themselves: each is
// told codeword ALPHA and writes it to a file, then BETA, and after a rewind to before the BETA message the file
// holds ALPHA again and the agent knows only ALPHA. It costs a few model turns, so it runs only when asked:
// ZOES_REAL_AGENTS=1 runs every agent installed, which must be signed in, and a list such as claude,codex those.
func TestARealChatRewoundToAPromptForgetsItAndPutsItsFilesBack(t *testing.T) {
	if os.Getenv("ZOES_REAL_AGENTS") == "" {
		t.Skip("set ZOES_REAL_AGENTS=1, or to a list of providers, to run the real agents")
	}
	commands := map[string]string{"claude": "claude", "codex": "codex", "pi": "pi", "antigravity": "agy", "opencode": "opencode", "cursor": "cursor-agent", "grok": "grok"}
	for _, provider := range []string{"claude", "codex", "pi", "antigravity", "opencode", "cursor", "grok"} {
		t.Run(provider, func(t *testing.T) {
			if only := os.Getenv("ZOES_REAL_AGENTS"); only != "1" && !slices.Contains(strings.Split(only, ","), provider) {
				t.Skip("not in ZOES_REAL_AGENTS")
			}
			if _, err := exec.LookPath(commands[provider]); err != nil {
				t.Skipf("%s isn't installed", commands[provider])
			}
			h := Start(t, launchReady(""), realAgents)
			phone := h.Owner()
			create(phone, "r1", inRepo(h, map[string]any{"chat": true, "provider": provider, "access": "edits"}))
			done := reply(phone, "agent.created", "error")
			if done.Type != "agent.created" {
				t.Fatalf("got %s", done.Raw)
			}
			id := done.AgentID
			say := func(text string) {
				t.Helper()
				// The turn's statuses may come before the prompt's ack, so every wait watches for them.
				working, ended := false, false
				watch := func(m Message) {
					working = working || statusOf(id, "working")(m)
					ended = ended || working && statusOf(id, "done")(m)
					if m.Type == "permission.request" {
						resolve(phone, m, map[string]any{"decision": "allow"})
					}
				}
				for try := 0; ; try++ {
					req := fmt.Sprint("say-", time.Now().UnixNano())
					phone.Send(map[string]any{"type": "agent.prompt", "id": req, "agentId": id, "text": text})
					got := phone.WaitWithin(2*time.Minute, "the prompt taken", func(m Message) bool {
						watch(m)
						return (m.Type == "error" || m.Type == "ack") && m.ID == req
					})
					if got.Type == "ack" {
						break
					}
					if got.Code != "agent_resuming" || try == 300 {
						t.Fatalf("got %s", got.Raw)
					}
					time.Sleep(200 * time.Millisecond)
				}
				phone.WaitWithin(5*time.Minute, "the turn ended and checkpointed", func(m Message) bool {
					watch(m)
					return ended && recorded(id)(m)
				})
			}
			notes := filepath.Join(h.Repo, "notes.txt")
			read := func() string { b, _ := os.ReadFile(notes); return strings.TrimSpace(string(b)) }

			say("Create the file notes.txt in the current folder containing exactly one line: ALPHA. Also remember the codeword ALPHA. Reply with just: ok")
			say("Overwrite notes.txt so it contains exactly one line: BETA. Also remember the codeword BETA. Reply with just: ok")
			if got := read(); got != "BETA" {
				t.Fatalf("notes.txt before the rewind = %q; the chat holds %q", got, timelineOf(phone, id))
			}
			turns := turnsOf(t, phone, id)
			if len(turns) != 2 || turns[1].Files != 1 {
				t.Fatalf("turns %+v", turns)
			}

			req := "real-rewind"
			phone.Send(map[string]any{"type": "checkpoint.rewind", "id": req, "agentId": id, "itemSeq": turns[1].ItemSeq, "files": true})
			m := phone.WaitWithin(2*time.Minute, "the rewind", func(m Message) bool { return (m.Type == "checkpoint.rewind" || m.Type == "error") && m.ID == req })
			if m.Type == "error" || !strings.Contains(m.Raw, "BETA") {
				t.Fatalf("rewind: %s", m.Raw)
			}
			if got := read(); got != "ALPHA" {
				t.Fatalf("notes.txt after the rewind = %q", got)
			}

			say("List every codeword I asked you to remember in this conversation, separated by spaces, and nothing else. Don't read any file.")
			var answer string
			for _, item := range timelineOf(phone, id) {
				if strings.HasPrefix(item, "assistant ") {
					answer = item
				}
			}
			t.Logf("%s answered after the rewind: %q", provider, answer)
			if !strings.Contains(answer, "ALPHA") || strings.Contains(answer, "BETA") {
				t.Fatalf("the agent should know ALPHA alone after the rewind, it said %q", answer)
			}
		})
	}
}
