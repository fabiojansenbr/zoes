package wsserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"pocketd/internal/browser"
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

func TestADesktopTakingBrowserRequestsOnTheSocketIsPingedSoASilentOneLeaves(t *testing.T) {
	for _, answers := range []bool{false, true} {
		var bridge browser.Bridge
		p, _ := onSocket(t, fastPings, func(s *Server) { s.Browser = &bridge })
		p.helloAs("desktop", "registry.v2", proto.CapBrowser)
		requests := make(chan map[string]any, 1)
		if answers {
			// Reading answers the pings.
			go func() {
				for m := p.recvOrNil(); m != nil; m = p.recvOrNil() {
					if m["type"] == "browser.request" {
						requests <- m
					}
				}
			}()
		}
		time.Sleep(300 * time.Millisecond)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		go func() {
			if r := <-requests; r != nil {
				p.send(`{"type":"browser.result","id":` + q(r["id"].(string)) + `,"result":{"value":"here"}}`)
			}
		}()
		got, err := bridge.Call(ctx, "a1", "browser_snapshot", json.RawMessage("{}"))
		cancel()
		close(requests)
		if answers && (err != nil || string(got) != `"here"`) {
			t.Fatalf("a desktop answering pings was dropped: %s %v", got, err)
		}
		if !answers && (err == nil || !strings.HasPrefix(err.Error(), "Open this chat")) {
			t.Fatalf("a silent desktop still takes the chat's requests: %v", err)
		}
	}
}
