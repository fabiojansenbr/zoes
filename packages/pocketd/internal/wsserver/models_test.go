package wsserver

import (
	"reflect"
	"testing"

	"pocketd/internal/proto"
)

func TestAgentModelsSendsWhatTheProvidersCLIListsWithoutHoldingTheConnection(t *testing.T) {
	listed := make(chan struct{})
	_, _, p := setup(t, func(s *Server) {
		s.Models = func(provider string) []proto.AgentModel {
			<-listed
			return []proto.AgentModel{{Value: "opus", Name: provider + " opus"}}
		}
	})
	p.hello()
	p.send(`{"type":"agent.models","id":"m1","provider":"claude"}`)
	p.send(`{"type":"agent.list","id":"l1"}`)
	if m := p.recv(); m["type"] != "agent.list" {
		t.Fatalf("held by the listing: %v", m)
	}
	close(listed)
	m := p.recv()
	if m["type"] != "agent.models" || m["id"] != "m1" || m["provider"] != "claude" || !reflect.DeepEqual(m["models"], []any{map[string]any{"value": "opus", "name": "claude opus"}}) {
		t.Fatalf("%v", m)
	}
}
