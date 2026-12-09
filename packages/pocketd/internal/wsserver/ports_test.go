//go:build unix

package wsserver

import (
	"testing"

	"pocketd/internal/peer"
	"pocketd/internal/ports"
	"pocketd/internal/proto"
)

func withPorts(s *Server) { s.Ports = ports.NewMonitor(func() map[int]string { return nil }) }

func TestPortsAreListedAndAnUnknownPidIsRefused(t *testing.T) {
	_, _, p := local(t, peer.OwnerOf(1), withPorts)
	helloWith(p, proto.CapPorts)
	p.send(`{"type":"ports.list","id":"r1"}`)
	if m := p.recv(); m["type"] != "ports.list" || m["id"] != "r1" || len(m["ports"].([]any)) != 0 {
		t.Fatalf("%v", m)
	}
	p.send(`{"type":"port.stop","id":"r2","pid":4242}`)
	if m := p.recv(); m["type"] != "error" || m["id"] != "r2" || m["code"] != proto.CodePortUnknown {
		t.Fatalf("%v", m)
	}
}

func TestPortVerbsWithoutTheirCapAreMalformed(t *testing.T) {
	_, _, p := local(t, peer.OwnerOf(1), withPorts)
	helloWith(p)
	p.send(`{"type":"ports.list","id":"r1"}`)
	if m := p.recv(); m["type"] != "error" || m["message"] != "Malformed message" {
		t.Fatalf("%v", m)
	}
}

func TestAProcessInATerminalCannotListPorts(t *testing.T) {
	_, _, p := local(t, peer.Principal{Kind: peer.PTY, Terminal: "t1", Scopes: peer.PTYScopes}, withPorts)
	helloWith(p, proto.CapPorts)
	p.send(`{"type":"ports.list","id":"r1"}`)
	if m := p.recv(); m["code"] != proto.CodeScopeDenied {
		t.Fatalf("%v", m)
	}
}
