package wsserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"pocketd/internal/browser"
	"pocketd/internal/devices"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

func TestBrowserControlNegotiatesOnlyWithTheLocalOwner(t *testing.T) {
	for _, who := range []peer.Principal{peer.OwnerOf(1), peer.OwnerByToken("remote")} {
		var bridge browser.Bridge
		_, _, p := local(t, who, func(s *Server) { s.Browser = &bridge })
		p.send(`{"type":"hello","id":"h","clientId":"desktop","protocolVersion":3,"caps":["registry.v2","browser.v1"]}`)
		hello := p.recv()
		caps, _ := hello["caps"].([]any)
		if slices.Contains(caps, any(proto.CapBrowser)) != (who.Pid > 0) {
			t.Fatalf("caps: %v", hello)
		}
		if who.Pid <= 0 {
			continue
		}
		if p.recv()["type"] != "agent.list" {
			t.Fatal("missing agent list")
		}
		// A round trip ensures the hello handler has installed the route.
		p.send(`{"type":"agent.list","id":"list"}`)
		for p.recv()["type"] != "agent.list" {
		}
		done := make(chan string, 1)
		go func() {
			r, err := bridge.Call(t.Context(), "a1", "browser_snapshot", json.RawMessage("{}"))
			if err != nil {
				done <- err.Error()
				return
			}
			done <- string(r)
		}()
		req := p.recv()
		if req["type"] != "browser.request" || req["agentId"] != "a1" {
			t.Fatalf("request: %v", req)
		}
		// A repeated eligible hello must preserve the pending request's identity.
		p.send(`{"type":"hello","id":"repeat","clientId":"desktop","protocolVersion":3,"caps":["registry.v2","browser.v1"]}`)
		p.send(`{"type":"browser.result","id":` + q(req["id"].(string)) + `,"result":{"value":{"text":"Hello"}}}`)
		if got := <-done; got != `{"text":"Hello"}` {
			t.Fatalf("browser reply: %s", got)
		}
	}
}

func TestBrowserAcceptsTheWindowsDesktopTokenOnlyOnTheLocalSocket(t *testing.T) {
	local := context.WithValue(t.Context(), http.LocalAddrContextKey, &net.UnixAddr{Name: "pocketd.sock", Net: "unix"})
	remote := context.WithValue(t.Context(), http.LocalAddrContextKey, &net.TCPAddr{})
	desktop := peer.OwnerByToken("desktop")
	if !browserOwner(desktop, local) || browserOwner(desktop, remote) || browserOwner(peer.Principal{Kind: peer.PTY, Pid: 7}, local) {
		t.Fatal("browser must only be routed to the local owner")
	}
}

func TestAPairedPhoneThatDrivesAgentsShowsTheirBrowser(t *testing.T) {
	var bridge browser.Bridge
	var s *Server
	_, d, p := setup(t, func(srv *Server) { srv.Browser = &bridge; s = srv })
	_, viewer, err := s.Devices.Add("viewer", "ios", []devices.Scope{"observe"})
	if err != nil {
		t.Fatal(err)
	}
	offers := func(p *phone, token, client string) bool {
		t.Helper()
		p.send(`{"type":"hello","id":"h","token":` + q(token) + `,"clientId":` + q(client) + `,"protocolVersion":3,"caps":["registry.v2","browser.v1"]}`)
		hello := p.recvType("hello.ok")
		p.recvType("agent.list")
		caps, _ := hello["caps"].([]any)
		return slices.Contains(caps, any(proto.CapBrowser))
	}
	other := func() *phone {
		ws, _, err := p.dial(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &phone{t: t, ws: ws, url: p.url}
	}
	if offers(other(), viewer, "c") {
		t.Fatal("a phone that only watches was offered the browser")
	}
	if offers(other(), "tok", proto.ClientDesktop) {
		t.Fatal("a desktop away from this machine was offered the browser")
	}
	if !offers(p, "tok", "c") {
		t.Fatal("the paired phone wasn't offered the browser")
	}
	// The owner's desktop is here too, and takes a tab by default.
	desk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.ServeHTTP(w, r.WithContext(peer.With(r.Context(), peer.OwnerOf(1))))
	}))
	t.Cleanup(desk.Close)
	desktop := &phone{t: t, url: "ws" + strings.TrimPrefix(desk.URL, "http")}
	if desktop.ws, _, err = desktop.dial(nil); err != nil {
		t.Fatal(err)
	}
	if !offers(desktop, "", proto.ClientDesktop) {
		t.Fatal("the desktop wasn't offered the browser")
	}
	// Sending the chat a message from the phone routes its tab there; the round trip also installs the route.
	p.send(`{"type":"agent.prompt","id":"p1","agentId":"a1","text":"open the site"}`)
	p.recvType("ack")
	if len(d.prompts) != 1 {
		t.Fatalf("prompts %v", d.prompts)
	}
	done := make(chan string, 1)
	go func() {
		r, err := bridge.Call(t.Context(), "a1", "browser_snapshot", json.RawMessage("{}"))
		if err != nil {
			done <- err.Error()
			return
		}
		done <- string(r)
	}()
	req := p.recvType("browser.request")
	if req["agentId"] != "a1" || req["tool"] != "browser_snapshot" {
		t.Fatalf("request: %v", req)
	}
	p.send(`{"type":"browser.result","id":` + q(req["id"].(string)) + `,"result":{"value":{"text":"Hello"}}}`)
	if got := <-done; got != `{"text":"Hello"}` {
		t.Fatalf("browser reply: %s", got)
	}
}
