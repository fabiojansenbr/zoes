package wsserver

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/timeline"
)

// slowLink reads at most 16 KB every 10 ms, about 1.6 MB/s: a phone on a weak link.
type slowLink struct{ net.Conn }

func (c slowLink) Read(b []byte) (int, error) {
	time.Sleep(10 * time.Millisecond)
	return c.Conn.Read(b[:min(len(b), 16<<10)])
}

func overSlowLink(t *testing.T, p *phone) *phone {
	t.Helper()
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		return slowLink{c}, err
	}}
	ws, _, err := p.dial(&websocket.DialOptions{HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(-1)
	return &phone{t: t, ws: ws}
}

func TestALargePageDrainingOverASlowLinkIsNotTakenForADeadPeer(t *testing.T) {
	reg, _, p := setup(t, fastPings)
	a, _ := reg.Get("a1")
	text := strings.Repeat("x", 64<<10)
	for range 40 {
		a.Record(timeline.Event{Kind: "user", Text: text})
	}
	slow := overSlowLink(t, p)
	slow.helloAs("c")
	slow.send(`{"type":"agent.timeline","id":"t","agentId":"a1","limit":40}`)
	for {
		m := slow.recv()
		if m["type"] == "agent.timeline" {
			if n := len(m["items"].([]any)); n != 40 {
				t.Fatalf("%d items", n)
			}
			return
		}
	}
}

func TestAPeerThatStopsReadingIsClosedEvenWhileMessagesKeepComing(t *testing.T) {
	reg, _, p := setup(t, fastPings, func(s *Server) { s.drainLimit = 200 * time.Millisecond })
	text := strings.Repeat("x", 64<<10)
	p.ws.SetReadLimit(-1)
	p.helloAs("c")
	a, _ := reg.Get("a1")
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				a.Record(timeline.Event{Kind: "user", Text: text})
			}
		}
	}()
	time.Sleep(time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := p.ws.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("still open")
			}
			return
		}
	}
}
