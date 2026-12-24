package catalog

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"pocketd/internal/proto"
)

func answered(t *testing.T, read func([]byte) ([]proto.AgentModel, string, bool), out string) []proto.AgentModel {
	t.Helper()
	for line := range strings.Lines(out) {
		if models, _, ok := read([]byte(line)); ok {
			return models
		}
	}
	t.Fatalf("no line of %q answers", out)
	return nil
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

const hermesSession = `{"jsonrpc":"2.0","id":1,"result":{"agentCapabilities":{"loadSession":true},"agentInfo":{"name":"hermes-agent","version":"0.22.5"},"protocolVersion":1}}
{"jsonrpc":"2.0","id":2,"result":{"_meta":{"hermes":{"sessionProvenance":{"sessionKind":"root"}}},"models":{"availableModels":[{"description":"Provider: Mixture of Agents","modelId":"moa:default","name":"Mixture of Agents · default"},{"description":"Provider: ChatGPT or Codex Subscription","modelId":"openai-codex:gpt-6.1-sol","name":"ChatGPT or Codex Subscription · gpt-6.1-sol"},{"description":"Provider: ChatGPT or Codex Subscription • current","modelId":"openai-codex:gpt-6-sol","name":"ChatGPT or Codex Subscription · gpt-6-sol"},{"modelId":"openai-codex:gpt-6-sol","name":"Twin"},{"modelId":"bare"}],"currentModelId":"openai-codex:gpt-6-sol"},"modes":{"availableModes":[{"id":"default","name":"Default"}],"currentModeId":"default"},"sessionId":"local-13bf"}}
{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"local-13bf","update":{"availableCommands":[],"sessionUpdate":"available_commands_update"}}}`

func TestHermesListsItsModelsUnderWhoServesEachWithTheOneItIsOnFirst(t *testing.T) {
	const chatGPT = "ChatGPT or Codex Subscription"
	equal(t, answered(t, acp, hermesSession), []proto.AgentModel{
		{Value: "openai-codex:gpt-6-sol", Upstream: chatGPT, Efforts: []string{}},
		{Value: "moa:default", Upstream: "Mixture of Agents", Efforts: []string{}},
		{Value: "openai-codex:gpt-6.1-sol", Upstream: chatGPT, Efforts: []string{}},
		{Value: "bare", Efforts: []string{}},
	})
	if got := answered(t, acp, `{"jsonrpc":"2.0","id":2,"error":{"code":-32000,"message":"Authentication required"}}`); got != nil {
		t.Fatalf("a refusal: got %+v", got)
	}
	if _, _, ok := acp([]byte(`{"jsonrpc":"2.0","id":2,"method":"fs/read_text_file","params":{}}`)); ok {
		t.Fatal("the agent's own request answered")
	}
}

func TestAnACPModelNamedInItsOwnWordsKeepsThem(t *testing.T) {
	equal(t, answered(t, acp, `{"id":2,"result":{"models":{"availableModels":[{"modelId":"a:b","name":"Fast · cheap"}]}}}`), []proto.AgentModel{{Value: "a:b", Name: "Fast · cheap", Efforts: []string{}}})
}

func TestAModelOptionListsItsChoicesGroupedOrNotWithTheThoughtLevelsAndSwitches(t *testing.T) {
	fast := []proto.ModelSetting{onOff("fast", "fast", false)}
	levels := []string{"low", "high"}
	equal(t, answered(t, acp, `{"jsonrpc":"2.0","id":2,"result":{"configOptions":[{"id":"fast","category":"model","type":"boolean","currentValue":false},{"id":"provider","category":"model","options":[{"value":"google","name":"Google"}]},{"id":"llm","category":"model","options":[{"group":"provider","options":[{"value":"m1","name":"Model One"},{"value":"m2"}]}]},{"id":"depth","category":"thought_level","currentValue":"high","options":[{"value":"only","name":"Only"}]},{"id":"thinking","category":"thought_level","currentValue":"high","options":[{"value":"low","name":"Low"},{"value":"high","name":"High"}]}],"models":{"availableModels":[{"modelId":"legacy","name":"Legacy"}]}}}`), []proto.AgentModel{
		{Value: "m1", Name: "Model One", Efforts: levels, Settings: fast}, {Value: "m2", Efforts: levels, Settings: fast},
	})
}

const vibeSession = `{"jsonrpc":"2.0","id":2,"result":{"sessionId":"s1","configOptions":[{"currentValue":"ask","options":[{"value":"ask","name":"Ask"},{"value":"auto-approve","name":"Auto Approve"}],"id":"mode","name":"Session Mode","category":"mode","type":"select"},{"currentValue":"mistral-5-0-flash","options":[{"value":"mistral-large-4-0","name":"Mistral Large 4","description":"mistral-large-4-0","_meta":{"thinking_levels":["low","medium","high"]}},{"value":"mistral-5-0-flash","name":"Mistral 5 Flash (Preview)","description":"mistral-5-0-flash","_meta":{"thinking_levels":["low","high","max"]}},{"value":"mistral-medium-3.5","name":"mistral-medium-3.5","description":"mistral-vibe-cli-latest","_meta":{"thinking_levels":["off","high"]}}],"id":"model","name":"Model","category":"model","type":"select"},{"currentValue":"high","options":[{"value":"low","name":"Low"},{"value":"high","name":"High"},{"value":"max","name":"Max"}],"id":"thinking","name":"Thinking","category":"thought_level","type":"select"}]}}`

func TestVibeListsEachModelWithItsOwnThinkingLevelsElseItsSessions(t *testing.T) {
	efforts := func(out string) (all [][]string) {
		for _, m := range answered(t, acp, out) {
			all = append(all, m.Efforts)
		}
		return all
	}
	equal(t, efforts(vibeSession), [][]string{{"low", "medium", "high"}, {"low", "high", "max"}, {"off", "high"}})
	session := []string{"low", "high", "max"}
	equal(t, efforts(strings.ReplaceAll(vibeSession, "_meta", "_unknown")), [][]string{session, session, session})
	equal(t, efforts(strings.ReplaceAll(vibeSession, `["off","high"]`, `["off"]`))[2], []string{})
}

const opencodeSession = `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}
{"jsonrpc":"2.0","id":2,"result":{"sessionId":"ses_e320","configOptions":[{"id":"model","name":"Model","category":"model","type":"select","currentValue":"opencode/big-pickle","options":[{"value":"opencode/big-pickle","name":"OpenCode/Big Pickle"},{"value":"amazon-bedrock/au.anthropic.claude-opus-4-6-v1","name":"amazon-bedrock/AU Anthropic Claude Opus 4.6"},{"value":"openai/alpha","name":"OpenAI/Alpha"}]},{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"default","options":[{"value":"low","name":"low"},{"value":"high","name":"high"},{"value":"max","name":"max"},{"value":"default","name":"default"}]},{"id":"mode","name":"Session Mode","category":"mode","type":"select","currentValue":"build","options":[{"value":"build","name":"build"},{"value":"plan","name":"plan"}]}]}}`

func TestOpenCodeListsItsModelsByNameUnderWhoServesEachWithEveryEffortButItsDefault(t *testing.T) {
	efforts := []string{"low", "high", "max"}
	equal(t, answered(t, opencode, opencodeSession), []proto.AgentModel{
		{Value: "openai/alpha", Name: "Alpha", Upstream: "openai", Efforts: efforts},
		{Value: "amazon-bedrock/au.anthropic.claude-opus-4-6-v1", Name: "AU Anthropic Claude Opus 4.6", Upstream: "amazon-bedrock", Efforts: efforts},
		{Value: "opencode/big-pickle", Name: "Big Pickle", Upstream: "opencode", Efforts: efforts},
	})
}

func TestOpenCodeModelsRunAsAnyAgentTheSessionListsButPlan(t *testing.T) {
	out := strings.Replace(opencodeSession, `{"value":"plan","name":"plan"}`, `{"value":"plan","name":"plan"},{"value":"docs-writer","name":"docs-writer"}`, 1)
	equal(t, answered(t, opencode, out)[0].Settings, []proto.ModelSetting{
		{ID: "mode", Name: "Agent", Default: "build", Choices: []proto.SettingChoice{{Value: "build", Name: "Build"}, {Value: "docs-writer", Name: "Docs Writer"}}},
	})
}

func TestCursorListsOneModelForItsVariantsWithWhatTellsThemApartAsItsSettings(t *testing.T) {
	got := answered(t, cursor, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}
{"jsonrpc":"2.0","id":2,"result":{"models":[{"value":"composer-2.5","name":"Composer 2.5","configOptions":[]},{"value":"gpt-5.4","name":"GPT-5.4","configOptions":[{"id":"reasoning","name":"Reasoning","category":"thought_level","type":"select","currentValue":"medium","options":[{"value":"low","name":"Low"},{"value":"medium","name":"Medium"},{"value":"high","name":"High"}]},{"id":"fast","name":"Fast","category":"model_config","type":"select","currentValue":"false","options":[{"value":"false","name":"Off"},{"value":"true","name":"On"}]},{"id":"context","name":"Context","category":"model_config","type":"select","currentValue":"272k","options":[{"value":"272k","name":"272K"}]}]},{"value":"gpt-5.4","name":"Twin"},{"value":"unnamed"},{"name":"No value"}]}}`)
	if !slices.Equal(Values(got), []string{"composer-2.5", "gpt-5.4", "unnamed"}) || got[0].Settings != nil {
		t.Fatalf("got %+v", got)
	}
	equal(t, got[1].Settings, []proto.ModelSetting{
		{ID: "reasoning", Name: "Reasoning", Default: "medium", Choices: []proto.SettingChoice{{Value: "low", Name: "Low"}, {Value: "medium", Name: "Medium"}, {Value: "high", Name: "High"}}},
		onOff("fast", "Fast", false),
	})
}

func TestGrokListsItsBulletedIDs(t *testing.T) {
	out := "Available models:\n  \x1b[32m*\x1b[0m grok-4.6 (default)\n  - grok-4.5\n  - grok-4.6\n--help for more\n"
	equal(t, grok(out), []proto.AgentModel{{Value: "grok-4.6"}, {Value: "grok-4.5"}})
}

func TestFxListsIDsObjectsOrLines(t *testing.T) {
	none := []string{}
	equal(t, fx(`{"kind":"models","count":2,"ids":["zai/glm-5.2-fast","openai/gpt-5.2"]}`), []proto.AgentModel{{Value: "zai/glm-5.2-fast", Efforts: none}, {Value: "openai/gpt-5.2", Efforts: none}})
	equal(t, fx("warming up\n"+`{"models":[{"id":"a","name":"A","efforts":["low",{"value":"high"}]},{"modelId":"b","effortOptions":["auto"]},{"name":"No id"}]}`),
		[]proto.AgentModel{{Value: "a", Name: "A", Efforts: []string{"low", "high"}}, {Value: "b", Efforts: none}})
	equal(t, fx(`["zai/glm-4.7"]`), []proto.AgentModel{{Value: "zai/glm-4.7", Efforts: none}})
	equal(t, fx("Available models\n\n\x1b[1mauto\x1b[0m - Auto (default)\ncomposer-2.5 - Composer 2.5\ncomposer-2.5 - Twin\n\nTip: use --model <id> to pick one - or not\n"),
		[]proto.AgentModel{{Value: "auto", Name: "Auto", Efforts: none}, {Value: "composer-2.5", Name: "Composer 2.5", Efforts: none}})
	equal(t, fx(""), []proto.AgentModel(nil))
}
