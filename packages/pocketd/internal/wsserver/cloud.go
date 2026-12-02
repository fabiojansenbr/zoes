package wsserver

import (
	"context"
	"slices"
	"sync"

	"pocketd/internal/cloud"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

type cloudConn struct {
	// mu keeps a verb's reply ahead of the pushes it causes.
	mu   sync.Mutex
	stop func()
}

func (c *conn) cloudFeed(caps []string) {
	if c.s.Cloud == nil || !c.who.Has(peer.Own) || !slices.Contains(caps, proto.CapCloud) || c.cloud.stop != nil {
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.cloud.stop = cancel
	go func() {
		for {
			changed := c.s.Cloud.Changed()
			c.cloud.mu.Lock()
			c.send(c.cloudStatus(""))
			c.cloud.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	}()
}

func (c *conn) closeCloud() {
	if c.cloud.stop != nil {
		c.cloud.stop()
	}
}

func (c *conn) cloudStatus(id string) any {
	st, err := c.s.Cloud.Status()
	if err != nil {
		return proto.NewError(id, err.Error())
	}
	return wireCloudStatus(id, st)
}

func wireCloudStatus(id string, st cloud.Status) proto.CloudStatus {
	var pending *proto.CloudPending
	if st.Pending != nil {
		p := proto.CloudPendingOf(*st.Pending)
		pending = &p
	}
	return proto.NewCloudStatus(id, st.SignedIn, st.API, st.DeviceID, pending, st.Error)
}

func (c *conn) cloudVerb(m proto.ClientMessage) error {
	if c.s.Cloud == nil || !slices.Contains(c.caps, proto.CapCloud) {
		return proto.ErrMalformed
	}
	reply := func(err error) {
		c.cloud.mu.Lock()
		defer c.cloud.mu.Unlock()
		if err != nil {
			c.send(proto.NewError(m.ID, err.Error()))
			return
		}
		c.send(c.cloudStatus(m.ID))
	}
	switch m.Type {
	case "cloud.status":
		reply(nil)
	case "cloud.login":
		// The api's answer is a network call; the conn's other messages don't wait. The ticket is taken here, in
		// the order messages arrive, so a cancel sent after the login ends it.
		ticket := c.s.Cloud.Ticket()
		go func() {
			p, err := c.s.Cloud.LoginAfter(c.ctx, ticket, m.API, false)
			if err != nil {
				reply(err)
				return
			}
			c.cloud.mu.Lock()
			defer c.cloud.mu.Unlock()
			c.send(proto.NewCloudLogin(m.ID, proto.CloudPendingOf(p)))
		}()
	case "cloud.cancel":
		// Under the lock so the reply goes out before the push the cancel causes.
		c.cloud.mu.Lock()
		defer c.cloud.mu.Unlock()
		c.s.Cloud.Cancel()
		c.send(c.cloudStatus(m.ID))
	case "cloud.logout":
		logout := c.s.Cloud.StartLogout()
		go func() { reply(logout(c.ctx)) }()
	case "cloud.token":
		if m.Token != "" {
			return c.refreshToken(m)
		}
		return c.mintToken(m)
	case "cloud.machines":
		go func() {
			ms, err := c.s.Cloud.Machines(c.ctx)
			if err != nil {
				reply(err)
				return
			}
			out := make([]proto.CloudMachine, len(ms))
			for i, machine := range ms {
				out[i] = proto.CloudMachine{HostID: machine.HostID, Name: machine.Name, PublicKey: machine.PublicKey, Addresses: machine.Addresses, UpdatedAt: machine.UpdatedAt}
			}
			c.cloud.mu.Lock()
			defer c.cloud.mu.Unlock()
			c.send(proto.NewCloudMachines(m.ID, out))
		}()
	}
	return nil
}
