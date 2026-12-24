package catalog

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pocketd/internal/proto"
)

func lists(t *testing.T, read func([]byte) ([]proto.AgentModel, string, bool), out string) ([]string, string) {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if models, more, answered := read([]byte(line)); answered {
			return Values(models), more
		}
	}
	t.Fatalf("no line of %q answers", out)
	return nil, ""
}

func TestClaudeListsWhatInitializeAnswersButItsDefault(t *testing.T) {
	out := `{"type":"system","subtype":"init"}
{"type":"control_response","response":{"subtype":"success","request_id":"m","response":{"commands":[],"models":[{"value":"default","resolvedModel":"claude-opus-5-5","displayName":"Default (recommended)","supportedEffortLevels":["low"]},{"value":"fable","resolvedModel":"claude-fable-5-1","displayName":"Fable 5.1","supportsEffort":true,"supportedEffortLevels":["low","max"]},{"value":"claude-haiku-4-5-20251001","resolvedModel":"claude-haiku-4-5-20251001","displayName":"Haiku 4.5"}]}}}`
	if got, more := lists(t, claude, out); !slices.Equal(got, []string{"fable", "claude-haiku-4-5-20251001"}) || more != "" {
		t.Fatalf("got %q, more %q", got, more)
	}
	if _, _, answered := claude([]byte("Error: not logged in")); answered {
		t.Fatal("an error answered")
	}
}

func TestCodexListsAPageOfModelListAndAsksForTheNext(t *testing.T) {
	out := `{"id":1,"result":{"userAgent":"codex"}}
{"id":2,"result":{"data":[{"id":"gpt-6-sol","model":"gpt-6-sol","displayName":"GPT-6-Sol","isDefault":true},{"id":"luna","model":"gpt-5.6-luna"}],"nextCursor":"c2"}}`
	got, more := lists(t, codex, out)
	if !slices.Equal(got, []string{"gpt-6-sol", "gpt-5.6-luna"}) || more != `{"id":2,"method":"model/list","params":{"cursor":"c2"}}` {
		t.Fatalf("got %q, more %q", got, more)
	}
	if got, more := lists(t, codex, `{"id":2,"result":{"data":[{"id":"o4"}],"nextCursor":null}}`); !slices.Equal(got, []string{"o4"}) || more != "" {
		t.Fatalf("the last page: got %q, more %q", got, more)
	}
	if got, more := lists(t, codex, `{"id":2,"error":{"code":-32600,"message":"Not initialized"}}`); got != nil || more != "" {
		t.Fatalf("a refusal: got %q, more %q", got, more)
	}
}

func TestListGivesTheEffortsCodexModelsSupportOnceEachAsFirstListed(t *testing.T) {
	server := `while read -r line; do
case $line in
*'"cursor":"c2"'*) echo '{"id":2,"result":{"data":[{"model":"b","hidden":false,"supportedReasoningEfforts":[{"reasoningEffort":"medium","description":"m"},{"reasoningEffort":"ultra","description":"u"}],"defaultReasoningEffort":"medium"},{"model":"c"}],"nextCursor":null}}' ;;
*model/list*) echo '{"id":2,"result":{"data":[{"model":"a","hidden":false,"supportedReasoningEfforts":[{"reasoningEffort":"low","description":"l"},{"reasoningEffort":"medium","description":"m"}],"defaultReasoningEffort":"low"}],"nextCursor":"c2"}}' ;;
esac
done`
	models, err := List(context.Background(), "codex", []string{"sh", "-c", server}, nil)
	if err != nil || !slices.Equal(Values(models), []string{"a", "b", "c"}) || !slices.Equal(Efforts(models), []string{"low", "medium", "ultra"}) {
		t.Fatalf("got %v, %v", models, err)
	}
}

func TestPiListsProviderSlashIDOfGetAvailableModels(t *testing.T) {
	out := `{"type":"response","command":"get_state","success":true,"data":{"model":{"id":"deepseek-v4-pro","provider":"deepseek"}}}
{"type":"response","command":"get_available_models","success":true,"data":{"models":[{"id":"amazon.nova-lite-v1:0","name":"Nova Lite","provider":"amazon-bedrock","reasoning":false},{"id":"deepseek-v4-pro","name":"DeepSeek V4 Pro","provider":"deepseek","reasoning":true},{"name":"No id","provider":"deepseek"}]}}`
	if got, _ := lists(t, pi, out); !slices.Equal(got, []string{"amazon-bedrock/amazon.nova-lite-v1:0", "deepseek/deepseek-v4-pro"}) {
		t.Fatalf("got %q", got)
	}
	if got, _ := lists(t, pi, `{"type":"response","command":"get_available_models","success":false,"error":"No models configured"}`); got != nil {
		t.Fatalf("a refusal: got %q", got)
	}
}

func TestListFollowsEveryPageThenStopsAServerThatRunsOn(t *testing.T) {
	server := `while read -r line; do
case $line in
*'"cursor":"c2"'*) echo '{"id":2,"result":{"data":[{"model":"b"}],"nextCursor":null}}' ;;
*model/list*) echo '{"id":2,"result":{"data":[{"model":"a"}],"nextCursor":"c2"}}' ;;
esac
done`
	start := time.Now()
	got, err := List(context.Background(), "codex", []string{"sh", "-c", server}, nil)
	if err != nil || !slices.Equal(Values(got), []string{"a", "b"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

func TestListSaysSoWhenTheCLIExitsUnanswered(t *testing.T) {
	if got, err := List(context.Background(), "pi", []string{"sh", "-c", "echo not logged in"}, nil); got != nil || err == nil {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestTheAgentsWithNoListYetOfferTheDesktopsBackup(t *testing.T) {
	for kind, want := range map[string][]string{
		"claude": {"haiku", "sonnet", "opus"}, "grok": {"grok-4.6", "grok-4.5"}, "antigravity": {"gemini-3.8-flash-high"}, "codex": nil, "pi": nil, "omp": nil, "hermes": nil,
	} {
		if got := Values(Backup(kind)); !slices.Equal(got, want) {
			t.Fatalf("%s: %q", kind, got)
		}
	}
}

func TestAClaudeModelKeepsItsNameTheIDItRunsAsItsEffortsAndWhetherItIsOlder(t *testing.T) {
	line := `{"type":"control_response","response":{"response":{"models":[{"value":"opus","resolvedModel":"claude-opus-5-5","displayName":"Opus 5.5","supportedEffortLevels":["low","max"]},{"value":"claude-opus-4-8","resolvedModel":"claude-opus-4-8","displayName":"Opus 4.8","overflow":true}]}}}`
	got, _, _ := claude([]byte(line))
	want := []proto.AgentModel{{Value: "opus", Name: "Opus 5.5", Resolved: "claude-opus-5-5", Efforts: []string{"low", "max"}}, {Value: "claude-opus-4-8", Name: "Opus 4.8", Older: true, Efforts: []string{}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if Partial("claude", got) || !Partial("claude", got[:1]) {
		t.Fatal("a list without older models is the partial one")
	}
}

func TestACodexModelKeepsItsOwnEffortsAndTheOneItStartsOn(t *testing.T) {
	got, _, _ := codex([]byte(`{"id":2,"result":{"data":[{"model":"a","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"high"}],"defaultReasoningEffort":"low"},{"model":"b"}]}}`))
	if !reflect.DeepEqual(got, []proto.AgentModel{{Value: "a", Efforts: []string{"low", "high"}, DefaultEffort: "low"}, {Value: "b", Efforts: []string{}}}) {
		t.Fatalf("got %+v", got)
	}
}

func TestAPiModelTakesThinkingLevelsOnlyWhenItReasonsAndOmpsHaveFast(t *testing.T) {
	line := []byte(`{"command":"get_available_models","data":{"models":[{"id":"gpt-5.5","name":"GPT-5.5","provider":"openai","reasoning":true},{"id":"glm-5","name":"GLM 5","provider":"zai"},{"id":"gpt-4o-2024-08-06","provider":"github-copilot"},{"id":"gpt-4","provider":"github-copilot"},{"id":"gpt-4.1","provider":"github-copilot"}]}}`)
	want := []proto.AgentModel{
		{Value: "openai/gpt-5.5", Name: "GPT-5.5", Upstream: "openai"}, {Value: "zai/glm-5", Name: "GLM 5", Upstream: "zai", Efforts: []string{}},
		{Value: "github-copilot/gpt-4.1", Upstream: "github-copilot", Efforts: []string{}},
	}
	if got, _, _ := pi(line); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	got, _, _ := omp(line)
	for _, m := range got {
		if !reflect.DeepEqual(m.Settings, []proto.ModelSetting{onOff("fast", "Fast", false)}) {
			t.Fatalf("got %+v", m)
		}
	}
}

func TestListReadsAllAPrintingCLIPrints(t *testing.T) {
	got, err := List(context.Background(), "grok", []string{"sh", "-c", `cat; echo "Available models:"; echo "  * grok-4.6 (default)"; echo "  - grok-4.5"`}, nil)
	if err != nil || !slices.Equal(Values(got), []string{"grok-4.6", "grok-4.5"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestListOpensAnACPSessionInTheHomeFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := `while read -r line; do
case $line in
*'"cwd":"'"$HOME"'"'*) echo '{"jsonrpc":"2.0","id":2,"result":{"models":{"availableModels":[{"modelId":"m","name":"M"}]}}}' ;;
esac
done`
	got, err := List(context.Background(), "kimi", []string{"sh", "-c", server}, os.Environ())
	if err != nil || !slices.Equal(Values(got), []string{"m"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}
