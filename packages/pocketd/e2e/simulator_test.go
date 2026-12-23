//go:build unix

package e2e

import (
	"slices"
	"testing"
)

func TestOneSearchForTheSimulatorGivesAChatTheToolsThatDriveADevice(t *testing.T) {
	h, _, term, _ := chatClaude(t)
	url, auth := zoesOf(t, h, term)
	var found struct {
		Result struct{ IsError bool }
	}
	mcpPost(t, url, auth, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tool_search","arguments":{"query":"simulator"}}}`, &found)
	if found.Result.IsError {
		t.Fatal("the search failed")
	}
	var list struct {
		Result struct {
			Tools []struct{ Name string }
		}
	}
	mcpPost(t, url, auth, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, &list)
	var names []string
	for _, tool := range list.Result.Tools {
		names = append(names, tool.Name)
	}
	for _, tool := range []string{"device_ui", "device_tap", "device_type", "device_release"} {
		if !slices.Contains(names, tool) {
			t.Errorf("%s isn't listed after the search: %v", tool, names)
		}
	}
}
