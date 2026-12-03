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
	var account *proto.CloudAccount
	if st.Account != nil {
		account = &proto.CloudAccount{Login: st.Account.Login, Provider: st.Account.Provider, Since: st.Account.Since}
	}
	var signedOut *proto.CloudSignedOut
	if st.SignedOut != nil {
		signedOut = &proto.CloudSignedOut{At: st.SignedOut.At}
		if st.SignedOut.By != "" {
			signedOut.By = &st.SignedOut.By
		}
	}
	return proto.NewCloudStatus(id, st.SignedIn, st.API, st.DeviceID, st.DeviceName, pending, st.Error, account, signedOut)
}

func wireCloudMachines(id string, list cloud.MachineList, refused string) proto.CloudMachines {
	out := make([]proto.CloudMachine, len(list.Machines))
	for i, m := range list.Machines {
		out[i] = proto.CloudMachine{HostID: m.HostID, Name: m.Name, PublicKey: m.PublicKey, Addresses: m.Addresses, UpdatedAt: m.UpdatedAt, OS: m.OS, LastSeenAt: m.LastSeenAt}
		if m.Route != "" {
			out[i].Route = &list.Machines[i].Route
		}
	}
	return proto.NewCloudMachines(id, out, proto.CloudRelay{Used: list.Relay.Used, Limit: list.Relay.Limit}, refused)
}

func wireCloudDevices(id string, devices []cloud.Device) proto.CloudDevices {
	out := make([]proto.CloudDevice, len(devices))
	for i, d := range devices {
		out[i] = proto.CloudDevice{ID: d.ID, Kind: d.Kind, Name: d.Name, LastSeenAt: d.LastSeenAt, Current: d.Current}
	}
	return proto.NewCloudDevices(id, out)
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
		go c.cloudSend(m.ID, func() (any, error) {
			list, err := c.s.Cloud.Machines(c.ctx)
			return wireCloudMachines(m.ID, list, ""), err
		})
	case "cloud.route":
		go c.cloudSend(m.ID, func() (any, error) {
			list, refused, err := c.s.Cloud.Route(c.ctx, m.HostID, m.Route, m.From)
			refusal := ""
			if refused {
				refusal = proto.RefusedRelayFull
			}
			return wireCloudMachines(m.ID, list, refusal), err
		})
	case "cloud.devices":
		go c.cloudSend(m.ID, func() (any, error) {
			devices, err := c.s.Cloud.Devices(c.ctx)
			return wireCloudDevices(m.ID, devices), err
		})
	case "cloud.revoke":
		go c.cloudSend(m.ID, func() (any, error) {
			self, err := c.s.Cloud.Revoke(c.ctx, m.DeviceID)
			if err != nil || self {
				return wireCloudDevices(m.ID, nil), err
			}
			devices, err := c.s.Cloud.Devices(c.ctx)
			return wireCloudDevices(m.ID, devices), err
		})
	case "cloud.deleteAccount":
		go func() { reply(c.s.Cloud.DeleteAccount(c.ctx)) }()
	}
	return nil
}

// cloudSend sends what call answers, or its error.
func (c *conn) cloudSend(id string, call func() (any, error)) {
	msg, err := call()
	c.cloud.mu.Lock()
	defer c.cloud.mu.Unlock()
	if err != nil {
		c.send(proto.NewError(id, err.Error()))
		return
	}
	c.send(msg)
}
