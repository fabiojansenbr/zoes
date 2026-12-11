package nextprompt

import (
	"strings"
	"testing"

	"pocketd/internal/proto"
)

func user(text string) proto.Item      { return proto.Item{Kind: "user", Text: text} }
func assistant(text string) proto.Item { return proto.Item{Kind: "assistant", Text: text} }

func TestContextIsTheLastExchangesWithEachAsksLastReply(t *testing.T) {
	items := []proto.Item{
		user("one"), assistant("r1"),
		user("two"), assistant("r2"),
		user("three"), assistant("thinking out loud"), {Kind: "assistant", Text: "sub", ParentToolUseID: "t1"}, assistant("r3"),
		{Kind: "user", Text: "wake up", Origin: "wake"},
		user("four"), assistant("r4"),
	}
	want := "User: two\n\nAgent: r2\n\nUser: three\n\nAgent: r3\n\nUser: four\n\nAgent: r4"
	if got := Context(items); got != want {
		t.Fatalf("Context = %q, want %q", got, want)
	}
}

func TestContextIsEmptyUntilTheLatestAskHasAReply(t *testing.T) {
	if got := Context([]proto.Item{user("one"), assistant("r1"), user("two")}); got != "" {
		t.Fatalf("Context = %q, want empty", got)
	}
	if got := Context(nil); got != "" {
		t.Fatalf("Context(nil) = %q, want empty", got)
	}
}

func TestContextKeepsTheTailOfALongReply(t *testing.T) {
	reply := strings.Repeat("a", replyTail) + "Want me to commit it?"
	got := Context([]proto.Item{user("fix it"), assistant(reply)})
	if !strings.HasSuffix(got, "Want me to commit it?") || strings.Count(got, "a") > replyTail {
		t.Fatalf("Context lost the reply's tail: %q…", got[:40])
	}
}

func TestParseCleansTheGuess(t *testing.T) {
	cases := map[string]string{
		`{"message": "Commit it and open a PR."}`:         "Commit it and open a PR.",
		"sure:\n```json\n{\"message\": \"ok go\"}\n```":   "ok go",
		`{"message": "\"Fix the fixture\""}`:              "Fix the fixture",
		`{"message": "User: run it again"}`:               "run it again",
		"{\"message\": \"first line\\n  second   line\"}": "first line second line",
		`{"message": null}`:                               "",
		`{"message": "null"}`:                             "",
		`{"message": "   "}`:                              "",
		`{"message": "/compact"}`:                         "",
		`{"message": "! rm -rf build"}`:                   "",
		`no json here`:                                    "",
		`{"title": "x"}`:                                  "",
		`{"message": "old"} then {"message": "newest"}`:   "newest",
		`{"message": "Add {id} to the route"}`:            "Add {id} to the route",
		`ok {"message": "Return {} when empty"} done`:     "Return {} when empty",
		`{"message": "Rename it to \"draft\""}`:           `Rename it to "draft"`,
		`{"message": "'tis fine, ship it"}`:               "'tis fine, ship it",
		`{"message": "“Ship it”"}`:                        "Ship it",
	}
	for out, want := range cases {
		if got := Parse(out); got != want {
			t.Errorf("Parse(%q) = %q, want %q", out, got, want)
		}
	}
}

func TestParseCapsALongGuessAtAWord(t *testing.T) {
	long := strings.Repeat("word ", 100)
	got := Parse(`{"message": "` + long + `"}`)
	if n := len([]rune(got)); n > MaxChars || n < MaxChars/2 || strings.HasSuffix(got, " ") {
		t.Fatalf("Parse kept %d runes: %q", n, got)
	}
	if got := Parse(`{"message": "` + strings.Repeat("x", MaxChars+1) + `"}`); len(got) != MaxChars {
		t.Fatalf("one long word is cut at the cap, got %d", len(got))
	}
}

func TestPromptHoldsTheContextInsideItsTags(t *testing.T) {
	p := Prompt("User: hi\n\nAgent: hello")
	if !strings.HasSuffix(p, "<session>\nUser: hi\n\nAgent: hello\n</session>") {
		t.Fatalf("Prompt = %q", p)
	}
}
