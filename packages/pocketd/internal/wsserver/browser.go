package wsserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"

	"github.com/coder/websocket"
	"pocketd/internal/browser"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

// Linux and macOS identify the owner by PID. The Windows desktop
// authenticates with its owner token over a local AF_UNIX socket.
func browserOwner(who peer.Principal, ctx context.Context) bool {
	if who.Kind != peer.Owner {
		return false
	}
	if who.Pid > 0 {
		return true
	}
	addr, ok := ctx.Value(http.LocalAddrContextKey).(net.Addr)
	return who.TokenID != "" && ok && addr.Network() == "unix"
}

// browserDesktop is the desktop app of the owner at this machine.
func browserDesktop(local, direct bool, who peer.Principal, ctx context.Context, clientID string) bool {
	return local && !direct && browserOwner(who, ctx) && clientID == proto.ClientDesktop
}

// browserPhone is the app on a phone paired to drive agents, here or by the cloud: its tab shows on the phone, and
// what it reads of a page reaches the agent as untrusted page content, as from any site.
func browserPhone(who peer.Principal, clientID string) bool {
	return who.Kind == peer.Device && who.Has(peer.Drive) && clientID != proto.ClientDesktop
}

// touchBrowser routes the chat's next tab to the app the user just sent it a message from.
func (c *conn) touchBrowser(m proto.ClientMessage) {
	if c.browser == nil || m.AgentID == "" {
		return
	}
	switch m.Type {
	case "agent.prompt", "agent.send_now", "queue.send_now", "agent.handoff":
		c.s.Browser.Touch(m.AgentID, c.browser)
	}
}

func (c *conn) helloBrowser() {
	if c.s.Browser == nil || !slices.Contains(c.caps, proto.CapBrowser) {
		if c.stopBrowser != nil {
			c.stopBrowser()
			c.stopBrowser = nil
			c.browser = nil
		}
		return
	}
	if c.browser != nil {
		return
	}
	c.browser = &browser.Desktop{Done: c.ctx.Done(), Phone: c.clientID != proto.ClientDesktop, Send: func(ctx context.Context, request browser.Request) error {
		raw, err := json.Marshal(request)
		if err != nil {
			return err
		}
		return c.ws.Write(ctx, websocket.MessageText, raw)
	}}
	c.stopBrowser = c.s.Browser.Connect(c.browser)
}

func (c *conn) answerBrowser(m proto.ClientMessage) error {
	var result browser.Result
	if c.browser == nil || json.Unmarshal(m.BrowserResult, &result) != nil {
		c.send(proto.NewError(m.ID, "No desktop browser request"))
		return nil
	}
	c.s.Browser.Answer(c.browser, m.ID, result)
	c.send(proto.NewAck(m.ID))
	return nil
}
