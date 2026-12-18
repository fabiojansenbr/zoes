package main

import (
	"context"
	"net"

	"pocketd/internal/broker"
	"pocketd/internal/hosts"
	"pocketd/internal/orch"
	"pocketd/internal/proto"
	"pocketd/internal/sim"
)

// deviceHosts is the linked hosts as places with devices.
type deviceHosts struct{ m *hosts.Manager }

func (h deviceHosts) List() []sim.Machine {
	var out []sim.Machine
	for _, e := range h.m.List() {
		out = append(out, sim.Machine{ID: e.ID, Name: e.Name, Online: e.Link.State == hosts.StateOnline})
	}
	return out
}

func (h deviceHosts) Dial(_ context.Context, id string) (net.Conn, error) { return h.m.DialDevices(id) }

// approveDevice asks on every client before an agent does to a device what can't be undone.
func approveDevice(b *broker.Broker) func(context.Context, string, string) error {
	return func(ctx context.Context, agent, what string) error {
		a := b.Ask(ctx, proto.PermissionRequest{AgentID: agent, ToolName: what, Detail: proto.ToolDetail{Kind: "other", Name: what}}, "device:"+agent)
		if a.Decision != "allow" {
			return &orch.Failure{Code: orch.CodeForbidden, Message: "The user said no to: " + what}
		}
		return nil
	}
}
