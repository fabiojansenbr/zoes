package catalog

import (
	"encoding/json"
	"regexp"
	"strings"

	"pocketd/internal/proto"
)

var colour = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

var bulleted = regexp.MustCompile(`^[*+-]\s+(\S+)`)

// grok reads the ids `grok models` bullets. It names no efforts, so each takes its provider's.
func grok(out string) []proto.AgentModel {
	var models []proto.AgentModel
	for line := range strings.Lines(colour.ReplaceAllString(out, "")) {
		if m := bulleted.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			models = append(models, proto.AgentModel{Value: m[1]})
		}
	}
	return unique(models)
}

var dashed = regexp.MustCompile(`^(\S+) [-\x{2014}] (.+)$`)

// fx reads what `fx models --json` lists, as ids or objects, under a key or as
// the array itself, and the "id - Name" lines of an fx that prints no JSON.
func fx(out string) []proto.AgentModel {
	var printed any
	if at := strings.IndexAny(out, "{["); at < 0 || json.Unmarshal([]byte(out[at:]), &printed) != nil {
		return dashedLines(out)
	}
	list, _ := printed.([]any)
	if keyed, ok := printed.(map[string]any); ok {
		list = firstList(keyed, "models", "ids", "data")
	}
	var models []proto.AgentModel
	for _, item := range list {
		if id, ok := item.(string); ok {
			models = append(models, proto.AgentModel{Value: strings.TrimSpace(id), Efforts: []string{}})
			continue
		}
		m, _ := item.(map[string]any)
		listed := proto.AgentModel{Value: firstText(m, "id", "modelId", "model_id", "model", "value"), Name: firstText(m, "name", "displayName", "title"), Efforts: []string{}}
		for _, e := range firstList(m, "effortOptions", "effort_options", "efforts", "supportedEffort") {
			effort, _ := e.(string)
			if keyed, ok := e.(map[string]any); ok {
				effort = firstText(keyed, "value")
			}
			if effort != "" {
				listed.Efforts = append(listed.Efforts, effort)
			}
		}
		if len(listed.Efforts) < 2 {
			listed.Efforts = []string{}
		}
		models = append(models, listed)
	}
	return unique(models)
}

func dashedLines(out string) []proto.AgentModel {
	var models []proto.AgentModel
	for line := range strings.Lines(colour.ReplaceAllString(out, "")) {
		if m := dashed.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(m[2], "(default)"), "(Default)"))
			models = append(models, proto.AgentModel{Value: m[1], Name: name, Efforts: []string{}})
		}
	}
	return unique(models)
}

func firstList(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		if list, ok := m[k].([]any); ok {
			return list
		}
	}
	return nil
}

func firstText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
