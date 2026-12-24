package wsserver

import (
	"context"
	"errors"
	"sync"
	"time"

	"pocketd/internal/devices"
	"pocketd/internal/hosts"
	"pocketd/internal/proto"
)

const (
	machineListWait  = 6 * time.Second
	machineOfferWait = 15 * time.Second
)

// machineVerb answers off the conn's reader: both verbs wait on other machines.
func (c *conn) machineVerb(m proto.ClientMessage) error {
	hs := c.s.Hosts
	if hs == nil {
		return errors.New("Machines are off")
	}
	if m.Type == "machine.offer" {
		// The code gives every scope a phone has.
		for _, s := range devices.PhoneScopes {
			if !c.who.Has(s) {
				c.send(proto.NewCodedError(m.ID, proto.CodeScopeDenied, "This device can't add machines.", ""))
				return nil
			}
		}
		go c.machineOffer(m, hs)
		return nil
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, machineListWait)
		defer cancel()
		entries := hs.List()
		machines := make([]proto.Machine, len(entries))
		var wg sync.WaitGroup
		for i, e := range entries {
			wg.Go(func() { machines[i] = hs.Machine(ctx, e) })
		}
		wg.Wait()
		c.send(proto.NewMachineList(m.ID, machines))
	}()
	return nil
}

func (c *conn) machineOffer(m proto.ClientMessage, hs *Hosts) {
	ctx, cancel := context.WithTimeout(c.ctx, machineOfferWait)
	defer cancel()
	offer, err := hs.PairOffer(ctx, m.HostID)
	if theirs, ok := errors.AsType[*proto.Error](err); ok {
		c.send(proto.NewCodedError(m.ID, theirs.Code, theirs.Message, ""))
		return
	}
	if errors.Is(err, hosts.ErrUnknown) {
		c.send(proto.NewCodedError(m.ID, proto.CodeUnknownHost, err.Error(), ""))
		return
	}
	if err != nil {
		// err can name the address.
		c.send(proto.NewError(m.ID, "Couldn't reach that machine"))
		return
	}
	c.send(proto.NewPairOffer(m.ID, offer.URL, offer.Code, offer.ExpiresAt))
}
