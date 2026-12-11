package wsserver

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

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
