package wsserver

import (
	"fmt"
	"slices"

	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

func (c *conn) simVerb(m proto.ClientMessage) error {
	if c.s.Sim == nil || !slices.Contains(c.caps, proto.CapSim) {
		return proto.ErrMalformed
	}
	c.send(proto.NewSimOpened(m.ID, fmt.Sprintf("http://127.0.0.1:%d%s", c.s.SimPort(), c.s.Sim.Path())))
	return nil
}

// ShowDevice tells the clients that can show agent's chat and a device together which one it uses.
func (s *Server) ShowDevice(agent, host, udid string) {
	if s.SimShows != nil {
		s.SimShows.Publish(proto.NewSimShow(agent, host, udid))
	}
}

// helloSim follows the devices agents open. A process in a Terminal has no screen to show them on.
func (c *conn) helloSim() {
	if c.s.SimShows == nil || !slices.Contains(c.caps, proto.CapSimShow) || c.who.Kind == peer.PTY || c.stopSim != nil {
		return
	}
	var msgs <-chan []byte
	msgs, c.stopSim = c.s.SimShows.Subscribe()
	go c.forward(msgs)
}

func (c *conn) closeSim() {
	if c.stopSim != nil {
		c.stopSim()
	}
}
