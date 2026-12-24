// Package catalog asks an agent's CLI for the models it offers, as the
// desktop's model pickers do (agents::providers), for agents whose sessions
// don't list them as they open.
package catalog

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"pocketd/internal/proto"
	"pocketd/internal/providers"
)

// Wait bounds one ask, as the desktop's does.
var Wait = 45 * time.Second

// An ask runs a CLI with args and writes input, whose homeFolder is filled in.
// Its read takes each line the CLI prints and, once that is the answer, gives
// the models it lists and the line that asks for more, if any. A CLI that
// prints its list and exits has whole instead, which takes all it printed.
type ask struct {
	args  []string
	input string
	read  func(line []byte) (models []proto.AgentModel, more string, answered bool)
	whole func(out string) []proto.AgentModel
}

const homeFolder = "{home}"

const piInput = `{"type":"get_available_models"}`

var asks = map[string]ask{
	// Asks without a prompt, so it costs no tokens; no hooks, so the user's don't take it for a session.
	providers.Claude.ID: {
		args:  []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--settings", `{"disableAllHooks":true}`},
		input: `{"type":"control_request","request_id":"models","request":{"subtype":"initialize"}}`,
		read:  claude,
	},
	providers.Codex.ID: {
		args:  []string{"app-server"},
		input: `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"codex_app_server_daemon","title":null,"version":"0"},"capabilities":null}}` + "\n" + `{"method":"initialized"}` + "\n" + codexList(""),
		read:  codex,
	},
	providers.Pi.ID: {args: []string{"--mode", "rpc", "--no-session"}, input: piInput, read: pi},
	// Pi's extensions can add models, so its list loads them; omp's only run for a session.
	providers.Omp.ID:         {args: []string{"--mode", "rpc", "--no-session", "--no-extensions"}, input: piInput, read: omp},
	providers.Cursor.ID:      {args: []string{"acp"}, input: cursorInput, read: cursor},
	providers.Grok.ID:        {args: []string{"models"}, whole: grok},
	providers.Fx.ID:          {args: []string{"models", "--json"}, whole: fx},
	providers.OpenCode.ID:    {args: []string{"acp"}, input: acpInput, read: opencode},
	providers.Hermes.ID:      {args: []string{"acp"}, input: acpInput, read: acp},
	providers.Antigravity.ID: {args: []string{"acp"}, input: acpInput, read: acp},
	providers.Kimi.ID:        {args: []string{"acp"}, input: acpInput, read: acp},
	providers.Cline.ID:       {args: []string{"--acp"}, input: acpInput, read: acp},
	// Its server is a program of its own, which takes no subcommand.
	providers.Vibe.ID: {input: acpInput, read: acp},
}

// backup is what a kind offers when its CLI lists nothing: the desktop's fallback.
var backup = map[string][]proto.AgentModel{
	providers.Claude.ID:      {{Value: "haiku"}, {Value: "sonnet"}, {Value: "opus"}},
	providers.Cursor.ID:      {{Value: "composer-2.5"}, {Value: "gpt-5.4"}, {Value: "claude-sonnet-4-6"}, {Value: "grok-4.6"}},
	providers.Grok.ID:        {{Value: "grok-4.6"}, {Value: "grok-4.5"}},
	providers.Fx.ID:          {{Value: "zai/glm-5.2-fast"}},
	providers.Antigravity.ID: {{Value: "gemini-3.8-flash-high"}},
}

// Values is what each of models starts its provider on.
func Values(models []proto.AgentModel) []string {
	var out []string
	for _, m := range models {
		out = append(out, m.Value)
	}
	return out
}

// Efforts are the ones models take, each once, as first listed.
func Efforts(models []proto.AgentModel) []string {
	var out []string
	for _, m := range models {
		for _, e := range m.Efforts {
			if !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}
	return out
}

// Partial says models lack Claude Code's older ones, which it leaves out when
// its own fetch of the catalog failed.
func Partial(provider string, models []proto.AgentModel) bool {
	return provider == providers.Claude.ID && !slices.ContainsFunc(models, func(m proto.AgentModel) bool { return m.Older })
}

// Command lists provider's models with its CLI at exe; nil for a provider no
// CLI is asked of.
func Command(provider, exe string) []string {
	a, ok := asks[provider]
	if !ok {
		return nil
	}
	return append([]string{exe}, a.args...)
}

// Backup is what provider offers when its CLI lists nothing.
func Backup(provider string) []proto.AgentModel { return backup[provider] }

// List runs argv, provider's Command, in the home folder and gives the models
// it answers with. The CLI is killed, with what it started, once it has.
func List(ctx context.Context, provider string, argv, env []string) (models []proto.AgentModel, err error) {
	a := asks[provider]
	ctx, cancel := context.WithTimeout(ctx, Wait)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, _ = os.UserHomeDir()
	cmd.Env = env
	killGroup(cmd)
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	defer func() {
		cancel()
		cmd.Wait()
	}()
	if a.whole != nil {
		in.Close()
		printed, err := io.ReadAll(out)
		return a.whole(string(printed)), err
	}
	// Stdin stays open: a server may quit unanswered once it closes.
	home, _ := json.Marshal(cmd.Dir)
	io.WriteString(in, strings.ReplaceAll(a.input, homeFolder, string(home))+"\n")
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		listed, more, answered := a.read(sc.Bytes())
		if !answered {
			continue
		}
		models = append(models, listed...)
		if more == "" {
			return models, nil
		}
		io.WriteString(in, more+"\n")
	}
	return nil, cmp.Or(ctx.Err(), errors.New("exited without an answer"))
}

// claude reads Claude Code's answer to initialize, but "default", which only stands for one of the others.
func claude(line []byte) ([]proto.AgentModel, string, bool) {
	var l struct {
		Type     string `json:"type"`
		Response struct {
			Response struct {
				Models []struct {
					Value         string   `json:"value"`
					DisplayName   string   `json:"displayName"`
					ResolvedModel string   `json:"resolvedModel"`
					Overflow      bool     `json:"overflow"`
					Efforts       []string `json:"supportedEffortLevels"`
				} `json:"models"`
			} `json:"response"`
		} `json:"response"`
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "control_response" {
		return nil, "", false
	}
	var models []proto.AgentModel
	for _, m := range l.Response.Response.Models {
		if m.Value != "" && m.Value != "default" {
			resolved := m.ResolvedModel
			if resolved == m.Value {
				resolved = ""
			}
			models = append(models, proto.AgentModel{Value: m.Value, Name: m.DisplayName, Resolved: resolved, Older: m.Overflow, Efforts: append([]string{}, m.Efforts...)})
		}
	}
	return models, "", true
}

func codexList(cursor string) string {
	params := map[string]any{}
	if cursor != "" {
		params["cursor"] = cursor
	}
	b, _ := json.Marshal(map[string]any{"id": 2, "method": "model/list", "params": params})
	return string(b)
}

// codex reads a page of the app-server's model/list, which leaves out hidden models.
func codex(line []byte) ([]proto.AgentModel, string, bool) {
	var l struct {
		ID     json.RawMessage `json:"id"`
		Result struct {
			Data []struct {
				ID                        string `json:"id"`
				Model                     string `json:"model"`
				DisplayName               string `json:"displayName"`
				SupportedReasoningEfforts []struct {
					ReasoningEffort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
				DefaultReasoningEffort string `json:"defaultReasoningEffort"`
			} `json:"data"`
			NextCursor string `json:"nextCursor"`
		} `json:"result"`
	}
	if json.Unmarshal(line, &l) != nil || string(l.ID) != "2" {
		return nil, "", false
	}
	var models []proto.AgentModel
	for _, m := range l.Result.Data {
		efforts := []string{}
		for _, e := range m.SupportedReasoningEfforts {
			if e.ReasoningEffort != "" {
				efforts = append(efforts, e.ReasoningEffort)
			}
		}
		if id := cmp.Or(m.Model, m.ID); id != "" {
			models = append(models, proto.AgentModel{Value: id, Name: m.DisplayName, Efforts: efforts, DefaultEffort: m.DefaultReasoningEffort})
		}
	}
	more := ""
	if l.Result.NextCursor != "" {
		more = codexList(l.Result.NextCursor)
	}
	return models, more, true
}

// copilotHides matches the models only Copilot's own tools run, and dated twins of the ones it offers.
var copilotHides = regexp.MustCompile(`^(exec-agent-|copilot-search-|gpt-3\.5-turbo|gpt-4o-mini|gpt-4o-\d{4}-|gpt-4\.1-\d{4}-|(trajectory-compaction|gpt-4|gpt-4-0613|gpt-4-o-preview)$)`)

// pi reads Pi's and omp's answer to get_available_models, as the "provider/id"
// --model takes. One that doesn't reason takes no thinking level.
func pi(line []byte) ([]proto.AgentModel, string, bool) {
	var l struct {
		Command string `json:"command"`
		Data    struct {
			Models []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Provider  string `json:"provider"`
				Reasoning bool   `json:"reasoning"`
			} `json:"models"`
		} `json:"data"`
	}
	if json.Unmarshal(line, &l) != nil || l.Command != "get_available_models" {
		return nil, "", false
	}
	var models []proto.AgentModel
	for _, m := range l.Data.Models {
		if m.ID == "" || m.Provider == "" || m.Provider == "github-copilot" && copilotHides.MatchString(m.ID) {
			continue
		}
		model := proto.AgentModel{Value: m.Provider + "/" + m.ID, Name: m.Name, Upstream: m.Provider}
		if !m.Reasoning {
			model.Efforts = []string{}
		}
		models = append(models, model)
	}
	return models, "", true
}

// omp is pi with each model's "Fast", the priority tier of who serves it. Its
// list doesn't say which have one; omp says when one can't.
func omp(line []byte) ([]proto.AgentModel, string, bool) {
	models, more, answered := pi(line)
	for i := range models {
		models[i].Settings = []proto.ModelSetting{onOff("fast", "Fast", false)}
	}
	return models, more, answered
}
