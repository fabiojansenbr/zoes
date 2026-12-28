package main

import (
	"slices"

	"pocketd/internal/agent"
	"pocketd/internal/terminal"
)

// mayUseDevice is whether an agent or a terminal runs something that may be using a device on its own, as adb or a
// build does: an agent on a turn or with a command left running past it, or a command in a terminal without an agent.
func mayUseDevice(agents *agent.Registry, terminals []terminal.Info) bool {
	if agents.Busy() {
		return true
	}
	agentIn := map[string]bool{}
	for _, s := range agents.List() {
		if a, err := agents.Get(s.ID); err == nil && len(a.Timeline.Lasting()) > 0 {
			return true
		}
		agentIn[s.TerminalID] = true
	}
	return slices.ContainsFunc(terminals, func(t terminal.Info) bool { return t.Foreground != "" && !agentIn[t.ID] })
}
