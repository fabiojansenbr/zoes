package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheLastReplyIsTheNewestAssistantMessageOfTheMainChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"hi"}}`,
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[]}}`,
		`{"type":"assistant","uuid":"side","isSidechain":true,"message":{"role":"assistant","content":[]}}`,
		`{"type":"assistant","uuid":"err","isApiErrorMessage":true,"message":{"role":"assistant","content":[]}}`,
		`{"type":"system","uuid":"s1","subtype":"turn_duration"}`,
		`not json`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LastReply(path); got != "a1" {
		t.Fatalf("got %q", got)
	}
}

func TestATranscriptWithNoReplyHasNoLastReply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(path, []byte(`{"type":"user","uuid":"u1"}`+"\n"), 0o644)
	if got := LastReply(path); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := LastReply(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Fatalf("got %q", got)
	}
}
