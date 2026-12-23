package mcp

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pocketd/internal/proto"
)

func TestToolSearchForQueueListsZoesQueueAndItStaysListed(t *testing.T) {
	f := newFixture(t)
	_, out := f.rpc(t, "/mcp", f.token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tool_search","arguments":{"query":"queue"}}}`)
	found := out["result"].(map[string]any)["structuredContent"].(map[string]any)["tools"].([]any)
	var names []string
	for _, x := range found {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	if !slices.Contains(names, "zoes_queue") {
		t.Fatalf("tool_search \"queue\" found %v", names)
	}
	for range 2 {
		_, out = f.rpc(t, "/mcp", f.token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		if listed := toolNames(t, out); !slices.Contains(listed, "zoes_queue") {
			t.Fatalf("tools/list = %v, want zoes_queue to stay listed", listed)
		}
	}
}

func TestAnUnsupportedProtocolVersionHeaderIsRefusedAndASupportedOneAccepted(t *testing.T) {
	f := newFixture(t)
	post := func(version string) int {
		req, _ := http.NewRequest(http.MethodPost, f.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		req.Header.Set("Authorization", "Bearer "+f.token)
		if version != "" {
			req.Header.Set("MCP-Protocol-Version", version)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, v := range Versions {
		if got := post(v); got != http.StatusOK {
			t.Errorf("version %s: status %d", v, got)
		}
	}
	if got := post(""); got != http.StatusOK {
		t.Errorf("no header: status %d, want 200 (the spec assumes 2025-03-26)", got)
	}
	if got := post("1999-01-01"); got != http.StatusBadRequest {
		t.Errorf("unsupported version: status %d, want 400", got)
	}
}

func TestEnvironmentToolsAreListedUnderTheirNewNames(t *testing.T) {
	k := NewToolkit(nil)
	names := map[string]bool{}
	for _, tool := range k.search("environment") {
		names[tool.Name] = true
	}
	for _, name := range []string{"zoes_environment_links", "zoes_environment_link", "zoes_environment_unlink"} {
		if !names[name] {
			t.Fatal("missing " + name)
		}
	}
}

func TestARetryAcrossTheRenameKeysItsCommandAsTheOlderPocketdDid(t *testing.T) {
	c := &Call{Caller: proto.AgentSummary{ID: "s1"}}
	if got := commandID(c, "zoes_thread_send", "r1"); got != "mcp:s1:anywhere_thread_send:r1" {
		t.Fatalf("got %q", got)
	}
	if got := commandID(c, "delegate_task", "r1"); got != "mcp:s1:delegate_task:r1" {
		t.Fatalf("got %q", got)
	}
}

func TestAnUnknownOldNameIsRefusedUnderTheNameItWasCalledBy(t *testing.T) {
	f := newFixture(t)
	sc, isErr := f.call(t, "anywhere_nope", `{}`)
	e, _ := sc["error"].(map[string]any)
	if msg, _ := e["message"].(string); !isErr || msg != "Unknown tool anywhere_nope" {
		t.Fatalf("got %v", sc)
	}
}

func TestNoToolIsListedUnderTheOldAnywhereName(t *testing.T) {
	k := NewToolkit(nil)
	for _, query := range []string{"", "thread", "queue", "environment", "pending request", "workflow", "background"} {
		for _, tool := range k.search(query) {
			if strings.HasPrefix(tool.Name, "anywhere_") || strings.Contains(strings.ToLower(tool.Description), "anywhere_") {
				t.Fatalf("search %q lists %s", query, tool.Name)
			}
		}
	}
	for name := range k.tools {
		if strings.HasPrefix(name, "anywhere_") {
			t.Fatal(name)
		}
	}
	for _, name := range DirectOnly {
		if strings.HasPrefix(name, "anywhere_") {
			t.Fatal(name)
		}
	}
}

func TestAThreadListRunsUnderTheOldAnywhereName(t *testing.T) {
	f := newFixture(t)
	if old, now := f.ok(t, "anywhere_thread_list", `{}`), f.ok(t, "zoes_thread_list", `{}`); !reflect.DeepEqual(old, now) {
		t.Fatalf("anywhere_thread_list = %v, zoes_thread_list = %v", old, now)
	}
}

func TestEveryToolIsKnownUnderItsOldAnywhereName(t *testing.T) {
	f := newFixture(t)
	f.host.envs = &fakeEnvironments{}
	for name := range NewToolkit(nil).tools {
		rest, renamed := strings.CutPrefix(name, "zoes_")
		if !renamed {
			continue
		}
		sc, isErr := f.call(t, "anywhere_"+rest, `{}`)
		e, _ := sc["error"].(map[string]any)
		if msg, _ := e["message"].(string); isErr && strings.HasPrefix(msg, "Unknown tool") {
			t.Errorf("anywhere_%s: %s", rest, msg)
		}
	}
}

func TestASearchWithAKeywordListsEveryToolThatHasItAfterTheBestOfItsOtherTerms(t *testing.T) {
	k := NewToolkit(nil)
	var plain, family []string
	for i := range 15 {
		tool := Tool{Name: fmt.Sprintf("gadget_%02d", i), Description: "Does a zzthing."}
		if i < 4 {
			plain = append(plain, tool.Name)
		} else {
			tool.Keywords = "zzgizmo zzdoohickey"
			family = append(family, tool.Name)
		}
		k.Add(tool)
	}
	k.Add(Tool{Name: "zzgizmo_maker", Description: "Makes one."})
	for query, want := range map[string][]string{
		"zzthing":         append(slices.Clone(plain), family[:6]...),
		"zzgizmo":         family,
		"zzdoohickeys":    family,
		"zzthing zzgizmo": append(slices.Clone(plain[:3]), family...),
		"maker zzgizmo":   append([]string{"zzgizmo_maker"}, family...),
		"05 zzgizmo":      append([]string{"gadget_05", "gadget_04"}, family[2:]...),
		"zzgiz":           {"zzgizmo_maker"},
	} {
		var got []string
		for _, tool := range k.search(query) {
			got = append(got, tool.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("a search for %q found %v, want %v", query, got, want)
		}
	}
}

func TestAToolsTextIsAnsweredAsItIs(t *testing.T) {
	f := newFixture(t)
	k := NewToolkit(f.host)
	said := "Button \"Save\" at 0.50,0.90\nSave & close"
	k.Add(Tool{Name: "says", Run: func(context.Context, *Call) (any, error) { return said, nil }})
	out, _ := k.Call(t.Context(), Grant{Terminal: "t-parent"}, "says", nil)
	if got := out["content"].([]map[string]any)[0]["text"]; got != said || out["isError"] != false {
		t.Fatalf("%q", got)
	}
}
