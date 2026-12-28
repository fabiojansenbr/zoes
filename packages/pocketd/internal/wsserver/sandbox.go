package wsserver

import (
	"context"
	"errors"
	"slices"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

// sandboxWithin bounds a verb's calls to the provider, and closing a session on a machine that has to wake first.
const sandboxWithin = 5 * time.Minute

func (c *conn) sandboxes() bool {
	return c.s.Sandboxes != nil && c.s.Hosts != nil && c.who.Has(peer.Own) && slices.Contains(c.caps, proto.CapSandbox)
}

func (c *conn) sandboxHello() {
	if !c.sandboxes() {
		return
	}
	if c.stopSandboxes == nil {
		feed, stop := c.s.Sandboxes.Subscribe()
		c.stopSandboxes = stop
		go c.forward(feed)
	}
	c.send(c.s.Sandboxes.List())
	c.send(c.s.Sandboxes.MachineList())
}

// sandboxVerb serves sandbox.v1 to the owner; most verbs call the provider or the sandbox, so all answer off the conn's
// reader.
func (c *conn) sandboxVerb(m proto.ClientMessage) error {
	if !c.sandboxes() {
		return proto.ErrMalformed
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, sandboxWithin)
		defer cancel()
		c.send(c.sandboxAnswer(ctx, m))
	}()
	return nil
}

func (c *conn) sandboxAnswer(ctx context.Context, m proto.ClientMessage) any {
	sb, hs := c.s.Sandboxes, c.s.Hosts
	var err error
	switch m.Type {
	case "sandbox.status":
		return sb.Account(ctx, m.ID)
	case "sandbox.connect":
		if err = sb.Connect(ctx, m.Password); err == nil {
			// Sandboxes that failed for want of a key try again with this one.
			for _, e := range hs.List() {
				if e.Sandbox != (hosts.Sandbox{}) {
					hs.Retry(e.ID)
				}
			}
			return c.sandboxAccount(ctx, m.ID)
		}
	case "sandbox.disconnect":
		sb.CancelSignIn()
		if err = sb.Disconnect(); err == nil {
			return c.sandboxAccount(ctx, m.ID)
		}
	case "sandbox.size":
		if err = sb.SetSize(instabox.Size{VCPUs: m.VCPUs, MemMiB: m.MemMiB}); err == nil {
			return c.sandboxAccount(ctx, m.ID)
		}
	case "sandbox.claude":
		return c.sandboxClaude(ctx, m)
	case "sandbox.claude.code":
		if err := sb.ClaudeCode(ctx, m.Password); err != nil {
			return proto.NewErrorCode(m.ID, proto.CodeSandboxSignin, err.Error())
		}
	case "sandbox.claude.cancel":
		sb.CancelSignIn()
	case "sandbox.github":
		if err := sb.SignInGitHub(ctx, m.Password); err != nil {
			return proto.NewErrorCode(m.ID, proto.CodeSandboxSignin, err.Error())
		}
		return c.sandboxAccount(ctx, m.ID)
	case "sandbox.signout":
		if err = sb.SignOut(m.Provider); err == nil {
			return c.sandboxAccount(ctx, m.ID)
		}
	case "sandbox.start":
		hs.UseDist(m.ArchiveDir)
		err = sb.Start(m.RequestID, *m.Spec, m.Machine)
	case "sandbox.retry":
		err = sb.Retry(m.RequestID)
	case "sandbox.check":
		found, err := sb.Check(ctx, m.RequestID)
		if err != nil {
			return sandboxError(m.ID, err)
		}
		return proto.NewSandboxUpdate(m.ID, found)
	case "sandbox.delete":
		err = sb.Delete(ctx, m.RequestID)
	case "sandbox.machine.create":
		hs.UseDist(m.ArchiveDir)
		made, err := sb.Make(ctx, instabox.Spec{Size: instabox.Size{VCPUs: m.VCPUs, MemMiB: m.MemMiB}, Kind: instabox.Kind{OS: m.OS, GPU: m.GPU, Count: m.GPUs}, Wait: m.Wait})
		if err != nil {
			return sandboxError(m.ID, err)
		}
		return proto.NewSandboxMade(m.ID, made.ID, made.Name)
	case "sandbox.machine.leave":
		err = sb.LeaveLine(ctx, m.Machine)
	case "sandbox.machine.check":
		err = sb.CheckMachine(ctx, m.Machine)
	case "sandbox.machine.delete":
		err = sb.DeleteMachine(m.Machine)
	case "host.wake":
		err = hs.Wake(m.HostID)
	case "host.agent_login":
		return c.agentLogin(ctx, m)
	case "host.agent_login.cancel":
		err = hs.CancelAgentLogin(m.HostID)
	}
	if err != nil {
		return sandboxError(m.ID, err)
	}
	return proto.NewAck(m.ID)
}

// sandboxAccount is the account for the request that changed it, once every owner has heard.
func (c *conn) sandboxAccount(ctx context.Context, id string) proto.SandboxAccount {
	a := c.s.Sandboxes.Account(ctx, "")
	c.s.Sandboxes.Publish(a)
	a.ID = id
	return a
}

func (c *conn) sandboxClaude(ctx context.Context, m proto.ClientMessage) any {
	url, err := c.s.Sandboxes.SignInClaude(ctx, func(err error) {
		if err != nil {
			c.send(proto.NewErrorCode(m.ID, proto.CodeSandboxSignin, err.Error()))
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), sandboxWithin)
		defer cancel()
		c.send(c.sandboxAccount(ctx, m.ID))
	})
	if err != nil {
		return proto.NewErrorCode(m.ID, proto.CodeSandboxSignin, err.Error())
	}
	return proto.NewSandboxClaude(m.ID, url)
}

// agentLogin signs provider in on the host with its own login, forwarding the callback here.
func (c *conn) agentLogin(ctx context.Context, m proto.ClientMessage) any {
	hs := c.s.Hosts
	address, err := hs.AgentLogin(ctx, m.HostID, m.Provider, func(ok bool, message string) {
		hs.broadcast(proto.NewHostAgentLoginDone(m.HostID, m.Provider, ok, message), proto.CapSandbox)
	})
	switch {
	case err == nil:
		return proto.NewHostAgentLogin(m.ID, m.HostID, m.Provider, address)
	case errors.Is(err, hosts.ErrUnknown), errors.Is(err, hosts.ErrBusy):
		return sandboxError(m.ID, err)
	}
	return proto.NewErrorCode(m.ID, proto.CodeAgentLogin, err.Error())
}

func sandboxError(id string, err error) proto.Error {
	switch {
	case errors.Is(err, hosts.ErrNoSandboxAccount), instabox.Unauthorized(err):
		return proto.NewErrorCode(id, proto.CodeNoSandboxAccount, err.Error())
	case instabox.NoCapacity(err):
		return proto.NewErrorCode(id, proto.CodeSandboxNoCapacity, err.Error())
	case errors.Is(err, hosts.ErrUnknown):
		return proto.NewErrorCode(id, proto.CodeUnknownHost, err.Error())
	case errors.Is(err, hosts.ErrNotSandbox):
		return proto.NewErrorCode(id, proto.CodeInvalidHost, err.Error())
	case errors.Is(err, hosts.ErrBusy):
		return proto.NewErrorCode(id, proto.CodeHostBusy, err.Error())
	}
	return proto.NewError(id, err.Error())
}
