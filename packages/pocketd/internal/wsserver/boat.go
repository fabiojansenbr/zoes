package wsserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"pocketd/internal/boat"
	"pocketd/internal/hosts"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

// Boat is the Boat account whose machines the hosts include.
type Boat struct {
	Store *boat.Store
	API   string
	OAuth boat.OAuth

	source *boat.Source
	client *boat.Client
	mu     sync.Mutex
	signin *boat.Signin
}

// NewBoat serves the account in store, signing in through oauth and calling the API at api. Every caller shares one
// token source, so a refresh never runs twice at once.
func NewBoat(store *boat.Store, api string, oauth boat.OAuth) *Boat {
	source := &boat.Source{Store: store, OAuth: oauth}
	return &Boat{Store: store, API: api, OAuth: oauth, source: source, client: boat.New(api, source)}
}

// Client is the account's client, or nil while nobody is signed in.
func (b *Boat) Client() *boat.Client {
	if !b.Store.Connected() {
		return nil
	}
	return b.client
}

// boatWithin bounds a verb's calls to Boat; a create waits for the sandbox only, not for its install.
const boatWithin = 2 * time.Minute

// boatVerb serves boat.v1 to the owner; each verb calls Boat, so it answers off the conn's reader.
func (c *conn) boatVerb(m proto.ClientMessage) error {
	if c.s.Boat == nil || c.s.Hosts == nil || !c.who.Has(peer.Own) || !slices.Contains(c.caps, proto.CapBoat) {
		return proto.ErrMalformed
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, boatWithin)
		defer cancel()
		c.send(c.boatAnswer(ctx, m))
	}()
	return nil
}

func (c *conn) boatAnswer(ctx context.Context, m proto.ClientMessage) any {
	b, hs := c.s.Boat, c.s.Hosts
	switch m.Type {
	case "boat.signin":
		return c.signin(m)
	case "boat.signin.cancel":
		b.endSignin(nil)
		return proto.NewAck(m.ID)
	case "boat.disconnect":
		b.endSignin(nil)
		if err := b.source.SignOut(ctx); err != nil {
			return proto.NewError(m.ID, err.Error())
		}
		return proto.NewBoatAccount(m.ID, false, "", nil, "", false)
	case "boat.create":
		if f := b.need(m.ID, "sandbox.create", "sandbox.read", "ssh"); f != nil {
			return f
		}
		hs.UseDist(m.ArchiveDir)
		e, err := hs.CreateBoat(ctx, m.Name, m.Size, func(id string) func(hosts.Progress) { return hs.progress(id, false) })
		if err != nil {
			return b.failure(m.ID, err)
		}
		return proto.NewHostUpdate(m.ID, wireHost(e))
	case "host.wake":
		if f := b.need(m.ID, "sandbox.resume", "sandbox.read", "ssh"); f != nil {
			return f
		}
		return b.ackOr(m.ID, hs.Wake(m.HostID))
	case "host.sleep":
		if f := b.need(m.ID, "sandbox.stop"); f != nil {
			return f
		}
		return b.ackOr(m.ID, hs.Sleep(ctx, m.HostID))
	case "host.agent_login":
		return c.agentLogin(ctx, m)
	case "host.agent_login.cancel":
		return b.ackOr(m.ID, hs.CancelAgentLogin(m.HostID))
	}
	return b.account(ctx, m.ID)
}

// signin starts the browser sign-in, which ends in a boat.account push to every owner conn, or an error to this one.
func (c *conn) signin(m proto.ClientMessage) any {
	b, hs := c.s.Boat, c.s.Hosts
	b.endSignin(nil)
	var flow *boat.Signin
	started, err := b.OAuth.Begin(boat.SigninWithin, func(t boat.Tokens, err error) error {
		b.mu.Lock()
		self := flow
		b.mu.Unlock()
		b.endSignin(self)
		if err != nil {
			c.send(proto.NewErrorCode(m.ID, proto.CodeBoatSignin, err.Error()))
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), boatWithin)
		defer cancel()
		if err := b.saveSignin(ctx, t); err != nil {
			c.send(proto.NewErrorCode(m.ID, proto.CodeBoatSignin, "Zoes couldn't save the Boat sign-in"))
			return err
		}
		// Boat hosts that failed for want of an account try again with this one.
		for _, e := range hs.List() {
			if e.Boat != "" {
				hs.Retry(e.ID)
			}
		}
		hs.broadcast(b.account(ctx, ""), proto.CapBoat)
		return nil
	})
	if err != nil {
		return proto.NewErrorCode(m.ID, proto.CodeBoatSignin, "Zoes couldn't listen for Boat's answer")
	}
	b.mu.Lock()
	flow, b.signin = started, started
	b.mu.Unlock()
	return proto.NewBoatSignin(m.ID, started.URL)
}

// endSignin ends the sign-in under way, or forgets flow once it is over.
func (b *Boat) endSignin(flow *boat.Signin) {
	b.mu.Lock()
	cur := b.signin
	if flow == nil || cur == flow {
		b.signin = nil
	}
	b.mu.Unlock()
	if flow == nil && cur != nil {
		cur.Cancel()
	}
}

// saveSignin keeps the tokens, then names the account.
func (b *Boat) saveSignin(ctx context.Context, t boat.Tokens) error {
	if err := b.source.SignIn(t); err != nil {
		return err
	}
	if len(boat.Missing(b.Store.Load().Scope, "account.read")) == 0 {
		if name, err := b.client.Name(ctx); err == nil && name != "" {
			b.source.SetAccount(name)
		}
	}
	return nil
}

// agentLogin signs provider in on the host with its own login, forwarding the callback here.
func (c *conn) agentLogin(ctx context.Context, m proto.ClientMessage) any {
	hs := c.s.Hosts
	address, err := hs.AgentLogin(ctx, m.HostID, m.Provider, func(ok bool, message string) {
		hs.broadcast(proto.NewHostAgentLoginDone(m.HostID, m.Provider, ok, message), proto.CapBoat)
	})
	switch {
	case err == nil:
		return proto.NewHostAgentLogin(m.ID, m.HostID, m.Provider, address)
	case errors.Is(err, hosts.ErrUnknown), errors.Is(err, hosts.ErrBusy):
		return c.s.Boat.failure(m.ID, err)
	}
	return proto.NewErrorCode(m.ID, proto.CodeAgentLogin, err.Error())
}

// account reads the plan and wallet; a signed-in account Boat can't answer for still shows connected.
func (b *Boat) account(ctx context.Context, id string) proto.BoatAccount {
	c := b.Client()
	if c == nil {
		return proto.NewBoatAccount(id, false, "", nil, "", false)
	}
	name := b.Store.Load().Account
	a, err := c.Account(ctx)
	if err != nil {
		return proto.NewBoatAccount(id, b.Store.Connected(), "", nil, name, false)
	}
	return proto.NewBoatAccount(id, true, a.Plan, a.Balance(), name, a.Trial())
}

// scopeActions says what each scope lets Zoes do, for the message when the user didn't allow it.
var scopeActions = map[string]string{
	"account.read":   "read your account",
	"sandbox.read":   "see your machines",
	"sandbox.create": "create machines",
	"sandbox.resume": "wake machines",
	"sandbox.stop":   "stop machines",
	"sandbox.delete": "delete machines",
	"ssh":            "connect to machines",
}

// need is an error for a verb that takes scopes the user didn't allow, or nil.
func (b *Boat) need(id string, scopes ...string) *proto.Error {
	missing := boat.Missing(b.Store.Load().Scope, scopes...)
	if len(missing) == 0 || !b.Store.Connected() {
		return nil
	}
	actions := make([]string, len(missing))
	for i, s := range missing {
		actions[i] = scopeActions[s]
	}
	f := proto.NewErrorCode(id, proto.CodeBoatScope, "Boat didn't let Zoes "+strings.Join(actions, " or ")+". Sign in with Boat again and leave it ticked.")
	return &f
}

func (b *Boat) ackOr(id string, err error) any {
	if err != nil {
		return b.failure(id, err)
	}
	return proto.NewAck(id)
}

func (b *Boat) failure(id string, err error) proto.Error {
	switch {
	case errors.Is(err, hosts.ErrNoBoat), boat.Unauthorized(err):
		return proto.NewErrorCode(id, proto.CodeNoBoat, hosts.ErrNoBoat.Error())
	case errors.Is(err, hosts.ErrUnknown):
		return proto.NewErrorCode(id, proto.CodeUnknownHost, err.Error())
	case errors.Is(err, hosts.ErrNotBoat):
		return proto.NewErrorCode(id, proto.CodeInvalidHost, err.Error())
	case errors.Is(err, hosts.ErrBusy):
		return proto.NewErrorCode(id, proto.CodeHostBusy, err.Error())
	case boat.Forbidden(err):
		return proto.NewErrorCode(id, proto.CodeBoatScope, "Boat didn't allow that. Sign in with Boat again and leave every permission ticked.")
	}
	return proto.NewError(id, err.Error())
}
