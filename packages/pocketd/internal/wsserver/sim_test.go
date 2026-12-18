package wsserver

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pocketd/internal/hub"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
	"pocketd/internal/sim"
)

func withSim(s *Server) {
	s.Sim, s.SimPort = sim.New(func() []string { return nil }, ""), func() int { return 4618 }
}

func TestSimOpenWithoutItsCapIsMalformed(t *testing.T) {
	_, _, p := local(t, peer.OwnerOf(1), withSim)
	helloWith(p)
	p.send(`{"type":"sim.open","id":"sim-1"}`)
	if m := p.recv(); m["type"] != "error" || m["message"] != "Malformed message" {
		t.Fatalf("%v", m)
	}
}

func TestSimOpenWhereNoSimulatorIsServedIsMalformed(t *testing.T) {
	_, _, p := local(t, peer.OwnerOf(1))
	helloWith(p, proto.CapSim)
	p.send(`{"type":"sim.open","id":"sim-1"}`)
	if m := p.recv(); m["type"] != "error" || m["message"] != "Malformed message" {
		t.Fatalf("%v", m)
	}
}

func TestTheSimulatorPageIsServedOnlyOverPlainHTTPNeverOnTheTLSListeners(t *testing.T) {
	s := &Server{}
	withSim(s)
	plain := httptest.NewRequest(http.MethodGet, s.Sim.Path(), nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, plain)
	if w.Code != http.StatusOK {
		t.Fatalf("plain http: %d", w.Code)
	}
	overTLS := httptest.NewRequest(http.MethodGet, s.Sim.Path(), nil)
	overTLS.TLS = &tls.ConnectionState{}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, overTLS)
	if w.Code == http.StatusOK {
		t.Fatal("served the Simulator over a TLS listener")
	}
}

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

func TestOnlyAClientThatCanShowADeviceHearsWhichOneAnAgentOpened(t *testing.T) {
	for _, caps := range [][]string{{proto.CapSim, proto.CapSimShow}, {proto.CapSim}} {
		var s *Server
		_, _, p := local(t, peer.OwnerOf(1), withSim, func(srv *Server) { srv.SimShows, s = hub.New(), srv })
		helloWith(p, caps...)
		// An answered request says the hello before it is done, so the client is listening.
		p.send(`{"type":"sim.open","id":"sim-1"}`)
		if m := p.recv(); m["type"] != "sim.opened" {
			t.Fatalf("%v", m)
		}
		s.ShowDevice("a1", "mac", "UDID")
		if len(caps) == 1 {
			p.send(`{"type":"sim.open","id":"sim-2"}`)
			if m := p.recv(); m["type"] != "sim.opened" {
				t.Fatalf("an older client was sent %v", m)
			}
			continue
		}
		if m := p.recv(); m["type"] != "sim.show" || m["agentId"] != "a1" || m["hostId"] != "mac" || m["udid"] != "UDID" {
			t.Fatalf("%v", m)
		}
	}
}
