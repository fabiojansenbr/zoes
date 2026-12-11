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
		`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"role":"assistant","content":[]}}`,
		`{"type":"assistant","uuid":"side","parentUuid":"a1","isSidechain":true,"message":{"role":"assistant","content":[]}}`,
		`{"type":"assistant","uuid":"err","parentUuid":"a1","isApiErrorMessage":true,"message":{"role":"assistant","content":[]}}`,
		`{"type":"system","uuid":"s1","parentUuid":"err","subtype":"turn_duration"}`,
		`not json`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if reply, leaf := LastReply(path); reply != "a1" || leaf != "s1" {
		t.Fatalf("got %q, %q", reply, leaf)
	}
}

func TestTheLastReplyFollowsTheBranchARewindLeftOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"one"}}`,
		`{"type":"assistant","uuid":"a1","parentUuid":"u1"}`,
		`{"type":"user","uuid":"u2","parentUuid":"a1","message":{"role":"user","content":"two"}}`,
		`{"type":"assistant","uuid":"dropped","parentUuid":"u2"}`,
		`{"type":"attachment","uuid":"h1","parentUuid":"dropped"}`,
		`{"type":"user","uuid":"u3","parentUuid":"a1","message":{"role":"user","content":"two again"}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if reply, leaf := LastReply(path); reply != "a1" || leaf != "u3" {
		t.Fatalf("got %q, %q", reply, leaf)
	}
}

func TestATranscriptWithNoReplyHasNoLastReply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(path, []byte(`{"type":"user","uuid":"u1"}`+"\n"), 0o644)
	if got, _ := LastReply(path); got != "" {
		t.Fatalf("got %q", got)
	}
	if got, _ := LastReply(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Fatalf("got %q", got)
	}
}
