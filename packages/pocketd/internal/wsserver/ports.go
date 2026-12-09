package wsserver

import (
	"slices"

	"pocketd/internal/machine"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

func (c *conn) servesPorts() bool {
	return c.s.Ports != nil && slices.Contains(c.caps, proto.CapPorts)
}

// helloPorts follows the ports from the first hello. A command line may hold secrets, so a process in a Terminal
// hears of none, as with the screens of terminal.v1.
func (c *conn) helloPorts() {
	if !c.servesPorts() || c.who.Kind == peer.PTY || c.stopPorts != nil {
		return
	}
	var msgs <-chan []byte
	msgs, c.stopPorts = c.s.Ports.Subscribe()
	if last := c.s.Ports.Last(); len(last) > 0 {
		c.send(proto.NewPortList("", last))
	}
	go c.forward(msgs)
}

func (c *conn) closePorts() {
	if c.stopPorts != nil {
		c.stopPorts()
	}
}

// portVerb serves ports.v1; without the cap its verbs are unknown.
func (c *conn) portVerb(m proto.ClientMessage) error {
	if !c.servesPorts() {
		return proto.ErrMalformed
	}
	if c.who.Kind == peer.PTY {
		c.send(proto.NewErrorCode(m.ID, proto.CodeScopeDenied, m.Type+" isn't open to a process in a Pocket Terminal"))
		return nil
	}
	if m.Type == "ports.list" {
		c.send(proto.NewPortList(m.ID, c.s.Ports.List()))
		return nil
	}
	if c.who.Kind != peer.Owner && c.s.Settings != nil && !c.s.Settings.PhoneTerminals() {
		c.send(proto.NewErrorCode(m.ID, proto.CodeTerminalsOff, "Terminals are off for phones on this "+machine.Word))
		return nil
	}
	// A server may take the whole grace to end.
	go func() {
		if !c.s.Ports.Stop(m.Pid) {
			c.send(proto.NewErrorCode(m.ID, proto.CodePortUnknown, "Nothing here is listening with that process"))
			return
		}
		c.send(proto.NewPortStopped(m.ID, m.Pid))
		c.s.Ports.List()
	}()
	return nil
}
