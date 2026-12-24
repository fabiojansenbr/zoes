package hosts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"slices"

	"pocketd/internal/proto"
)

// Machine is host e as a phone could pair with it. It asks over a conn of its own: host.v1 would subscribe the link
// to every host.changed.
func (m *Manager) Machine(ctx context.Context, e Entry) proto.Machine {
	out := proto.Machine{ID: machineID(e.ID), Name: e.Name}
	_, notIP := netip.ParseAddr(e.Name)
	if notIP == nil {
		out.Name = "SSH machine"
	}
	if e.Link.State != StateOnline {
		return out
	}
	socket, token, _ := m.Endpoint(e.ID)
	c, err := Dial(ctx, socket, token, func(string, []byte) {}, proto.CapLaunch, proto.CapHost)
	if err != nil {
		return out
	}
	defer c.Close()
	out.Online, out.HostID = true, c.Hello.HostID
	if notIP == nil && c.Hello.Hostname != "" {
		out.Name = c.Hello.Hostname
	}
	out.Tailnet = c.Hello.Host != nil && c.Hello.Host.Tailnet
	if raw, err := c.Call(ctx, "project.list", map[string]any{"type": "project.list"}); err == nil {
		var l proto.ProjectList
		json.Unmarshal(raw, &l)
		out.Projects = len(l.Projects)
	}
	return out
}

// machineID stands for a host id, which can spell out its address.
func machineID(host string) string {
	sum := sha256.Sum256([]byte(host))
	return hex.EncodeToString(sum[:8])
}

// PairOffer opens a code on the machine that a phone pairs with it by. The link's own conn asks, since the code ends with
// the conn that began it.
func (m *Manager) PairOffer(ctx context.Context, id string) (proto.PairOffer, error) {
	var offer proto.PairOffer
	list := m.List()
	at := slices.IndexFunc(list, func(e Entry) bool { return machineID(e.ID) == id })
	if at < 0 {
		return offer, ErrUnknown
	}
	raw, err := m.Call(ctx, list[at].ID, "pair.offer", map[string]any{"type": "pair.begin"})
	if err == nil {
		err = json.Unmarshal(raw, &offer)
	}
	return offer, err
}
