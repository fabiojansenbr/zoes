package wsserver

import (
	"strings"
	"testing"

	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

// Only a Mac offers sim.v1, so the page is only handed out there.
func TestSimOpenHandsADriverThePagesLoopbackAddress(t *testing.T) {
	_, _, p := local(t, peer.Principal{Kind: peer.Device, Scopes: []peer.Scope{peer.Observe, peer.Drive}}, withSim)
	helloWith(p, proto.CapSim)
	p.send(`{"type":"sim.open","id":"sim-1"}`)
	m := p.recv()
	url, _ := m["url"].(string)
	if m["type"] != "sim.opened" || m["id"] != "sim-1" || !strings.HasPrefix(url, "http://127.0.0.1:4618/sim/") || !strings.HasSuffix(url, "/") {
		t.Fatalf("%v", m)
	}
}

func TestSimOpenIsRefusedToAWatcherAndToATerminalsProcess(t *testing.T) {
	for _, who := range []peer.Principal{
		{Kind: peer.Device, Scopes: []peer.Scope{peer.Observe}},
		{Kind: peer.PTY, Terminal: "t1", Scopes: peer.PTYScopes},
	} {
		_, _, p := local(t, who, withSim)
		helloWith(p, proto.CapSim)
		p.send(`{"type":"sim.open","id":"sim-1"}`)
		if m := p.recv(); m["type"] != "error" || m["code"] != proto.CodeScopeDenied {
			t.Errorf("%v: %v", who.Kind, m)
		}
	}
}
