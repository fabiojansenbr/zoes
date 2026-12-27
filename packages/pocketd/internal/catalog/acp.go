package catalog

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"pocketd/internal/proto"
)

// acpInput opens an ACP agent and a session in the home folder, whose reply
// lists its models.
const acpInput = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false,"session":{"configOptions":{"boolean":{}}}},"clientInfo":{"name":"zoes","version":"0"}}}
{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":` + homeFolder + `,"mcpServers":[]}}`

// cursorInput declares the model picker a Cursor chat does, so it lists the
// models and settings a session takes.
const cursorInput = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false,"_meta":{"parameterizedModelPicker":true}},"clientInfo":{"name":"zoes","version":"0"}}}
{"jsonrpc":"2.0","id":2,"method":"cursor/list_available_models","params":{}}`

type option struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Type     string   `json:"type"`
	Current  any      `json:"currentValue"`
	Options  []choice `json:"options"`
}

type choice struct {
	Value   string   `json:"value"`
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Options []choice `json:"options"`
	Meta    struct {
		Levels []string `json:"thinking_levels"`
	} `json:"_meta"`
}

// choices are o's, with the ones it groups.
func (o option) choices() []choice { return flat(o.Options) }

func flat(list []choice) []choice {
	var out []choice
	for _, c := range list {
		if c.Options != nil {
			out = append(out, flat(c.Options)...)
		} else if c.Value != "" {
			out = append(out, c)
		}
	}
	return out
}

func (o option) isSwitch() bool {
	_, on := o.Current.(bool)
	return o.Type == "boolean" || on
}

// setting is o with a choice to make, else nil.
func (o option) setting() *proto.ModelSetting {
	choices := o.choices()
	if o.ID == "" || len(choices) < 2 {
		return nil
	}
	current, _ := o.Current.(string)
	s := &proto.ModelSetting{ID: o.ID, Name: cmp.Or(o.Name, o.ID), Default: current}
	for _, c := range choices {
		s.Choices = append(s.Choices, proto.SettingChoice{Value: c.Value, Name: cmp.Or(c.Name, c.Label, c.Value)})
	}
	return s
}

func onOff(id, name string, on bool) proto.ModelSetting {
	return proto.ModelSetting{ID: id, Name: name, Default: fmt.Sprint(on), Choices: []proto.SettingChoice{{Value: "false", Name: "Off"}, {Value: "true", Name: "On"}}}
}

// answer reads line into result when it answers the second message of an input.
func answer(line []byte, result any) bool {
	var l struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(line, &l) != nil || string(l.ID) != "2" || l.Method != "" {
		return false
	}
	json.Unmarshal(l.Result, result)
	return true
}

func unique(models []proto.AgentModel) []proto.AgentModel {
	var out []proto.AgentModel
	for _, m := range models {
		if m.Value != "" && !slices.ContainsFunc(out, func(o proto.AgentModel) bool { return o.Value == m.Value }) {
			out = append(out, m)
		}
	}
	return out
}

type session struct {
	ConfigOptions []option `json:"configOptions"`
	Models        struct {
		Current   string `json:"currentModelId"`
		Available []struct {
			ID   string `json:"modelId"`
			Name string `json:"name"`
		} `json:"availableModels"`
	} `json:"models"`
}

// acp reads an ACP agent's reply to session/new.
func acp(line []byte) ([]proto.AgentModel, string, bool) {
	var s session
	if !answer(line, &s) {
		return nil, "", false
	}
	return s.list(), "", true
}

// list is what s offers: its model option's choices, each with the thinking
// levels Vibe gives it or the session's, else its models with the one it is on
// first. Each takes the session's switches.
func (s session) list() []proto.AgentModel {
	var switches []proto.ModelSetting
	var model *option
	efforts := []string{}
	for i, o := range s.ConfigOptions {
		switch {
		case o.isSwitch():
			if o.ID != "" {
				on, _ := o.Current.(bool)
				switches = append(switches, onOff(o.ID, cmp.Or(o.Name, o.ID), on))
			}
		case o.ID == "model", o.Category == "model" && o.ID != "provider" && model == nil:
			model = &s.ConfigOptions[i]
		case o.Category == "thought_level" && len(efforts) == 0:
			if choices := o.choices(); len(choices) > 1 {
				for _, c := range choices {
					efforts = append(efforts, c.Value)
				}
			}
		}
	}
	var out []proto.AgentModel
	if model != nil {
		for _, c := range model.choices() {
			own := efforts
			if c.Meta.Levels != nil {
				own = c.Meta.Levels
			}
			if len(own) < 2 {
				own = []string{}
			}
			out = append(out, proto.AgentModel{Value: c.Value, Name: cmp.Or(c.Name, c.Label), Efforts: own, Settings: switches})
		}
	}
	if len(out) == 0 {
		for _, m := range s.Models.Available {
			listed := proto.AgentModel{Value: m.ID, Name: m.Name, Efforts: []string{}, Settings: switches}
			// Hermes names each "<who serves it> · <id>", which a list cuts short to the same words for every model of one upstream.
			_, id, found := strings.Cut(m.ID, ":")
			if !found {
				id = m.ID
			}
			if who, ok := strings.CutSuffix(m.Name, " \u00b7 "+id); ok {
				listed.Name, listed.Upstream = "", who
			}
			out = append(out, listed)
		}
	}
	out = unique(out)
	if i := slices.IndexFunc(out, func(m proto.AgentModel) bool { return m.Value == s.Models.Current }); i > 0 && model == nil {
		out = slices.Concat(out[i:i+1], out[:i], out[i+1:])
	}
	return out
}

// opencode is acp with each model under who serves it, named without the
// "Provider/" OpenCode puts first, and without its "default" effort: a picker
// has one itself. Each runs as any agent the session's mode lists but plan,
// which is plan mode's.
func opencode(line []byte) ([]proto.AgentModel, string, bool) {
	var s session
	if !answer(line, &s) {
		return nil, "", false
	}
	var agent []proto.ModelSetting
	for _, o := range s.ConfigOptions {
		if o.ID != "mode" {
			continue
		}
		o.Name = "Agent"
		o.Options = slices.DeleteFunc(o.choices(), func(c choice) bool { return c.Value == "plan" })
		for i, c := range o.Options {
			o.Options[i].Name = title(c.Value)
		}
		if mode := o.setting(); mode != nil {
			agent = append(agent, *mode)
		}
	}
	models := s.list()
	for i, m := range models {
		if who, _, ok := strings.Cut(m.Value, "/"); ok {
			m.Upstream = who
		}
		if _, name, ok := strings.Cut(m.Name, "/"); ok {
			m.Name = name
		}
		m.Efforts = slices.DeleteFunc(slices.Clone(m.Efforts), func(e string) bool { return e == "default" })
		m.Settings = slices.Concat(m.Settings, agent)
		models[i] = m
	}
	SortByName(models)
	return models, "", true
}

// title is "docs-writer" as "Docs Writer".
func title(id string) string {
	words := strings.FieldsFunc(id, func(r rune) bool { return r == '-' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// SortByName orders models by their names, whatever their case.
func SortByName(models []proto.AgentModel) {
	slices.SortStableFunc(models, func(a, b proto.AgentModel) int {
		return strings.Compare(strings.ToLower(cmp.Or(a.Name, a.Value)), strings.ToLower(cmp.Or(b.Name, b.Value)))
	})
}

// cursor reads its list: one model for all its variants, with what tells them
// apart, as effort or "Fast", as the model's own settings.
func cursor(line []byte) ([]proto.AgentModel, string, bool) {
	var r struct {
		Models []struct {
			Value         string   `json:"value"`
			Name          string   `json:"name"`
			ConfigOptions []option `json:"configOptions"`
		} `json:"models"`
	}
	if !answer(line, &r) {
		return nil, "", false
	}
	var out []proto.AgentModel
	for _, m := range r.Models {
		listed := proto.AgentModel{Value: m.Value, Name: m.Name, Efforts: []string{}}
		for _, o := range m.ConfigOptions {
			if s := o.setting(); s != nil {
				listed.Settings = append(listed.Settings, *s)
			}
		}
		out = append(out, listed)
	}
	return unique(out), "", true
}
