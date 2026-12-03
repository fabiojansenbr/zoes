package cloud

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"
)

var (
	ErrCodeExpired     = errors.New("the code expired before it was approved; run login again")
	ErrAlreadySignedIn = errors.New("already signed in to Zoes Cloud")
	ErrNotSignedIn     = errors.New("not signed in to Zoes Cloud")
	ErrLoginCancelled  = errors.New("the login was cancelled")
)

type Clock struct {
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time
}

func (c Clock) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

func (c Clock) Time() time.Time { return c.now() }

func (c Clock) Wait(d time.Duration) <-chan time.Time { return c.after(d) }

func (c Clock) after(d time.Duration) <-chan time.Time {
	if c.After == nil {
		return time.After(d)
	}
	return c.After(d)
}

// Poll keeps polling through a network error or a 5xx; a code the api refuses, the expiry and ctx end it.
func Poll(ctx context.Context, c *Client, dc DeviceCode, clock Clock) (Grant, error) {
	deadline := clock.now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	interval := time.Duration(dc.Interval) * time.Second
	for {
		select {
		case <-ctx.Done():
			return Grant{}, ctx.Err()
		case <-clock.after(interval):
		}
		g, err := c.DeviceToken(ctx, dc.DeviceCode)
		var se *StatusError
		switch {
		case err == nil:
			return g, nil
		case errors.Is(err, ErrPending):
		case errors.Is(err, ErrExpired):
			return Grant{}, ErrCodeExpired
		case ctx.Err() != nil:
			return Grant{}, ctx.Err()
		case errors.As(err, &se) && se.Status/100 == 4 && se.Status != http.StatusTooManyRequests:
			return Grant{}, err
		}
		if !clock.now().Before(deadline) {
			return Grant{}, ErrCodeExpired
		}
	}
}

type Pending struct {
	UserCode        string
	VerificationURI string
	// VerificationURIComplete has the code filled in; empty when the api sends none.
	VerificationURIComplete string
	// ExpiresAt is Unix milliseconds.
	ExpiresAt int64
}

// Status is what a client may see of the cloud state: never a token.
type Status struct {
	SignedIn bool
	API      string
	DeviceID string
	// DeviceName is the name this device gives the api.
	DeviceName string
	Pending    *Pending
	// Error is why the last login ended without signing in; the next login clears it. A code that expired is no
	// error: Expired says so for the CLI, which wants to tell its user, and a client shows nothing.
	Error   string
	Expired bool
	// Account is who is signed in, nil when unknown. SignedOut is who signed this device out, nil unless another
	// device did and no login has come since.
	Account   *Account
	SignedOut *SignedOut
}

// Service runs a login in the background for the desktop and the CLI. A second login while one is pending gets the
// same code.
type Service struct {
	Store *Store
	HTTP  *http.Client
	Clock Clock
	API   string
	Name  func() string
	// Ctx ends pending logins; nil means they live until they finish.
	Ctx      context.Context
	OnSignIn func()

	loginMu sync.Mutex
	mu      sync.Mutex
	pending *Pending
	cancel  context.CancelFunc
	// cancels counts Cancel calls, so a Login queued on loginMu can tell one came while it waited.
	cancels int
	// leaving counts logouts still signing a device out of the account, which holds its machines until then.
	leaving int
	lastErr string
	expired bool
	changed chan struct{}
}

func (s *Service) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	return s.changed
}

func (s *Service) Poke() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifyLocked()
}

func (s *Service) notifyLocked() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}

func (s *Service) Status() (Status, error) {
	// The row is read under mu, which finish holds while it stores a login, so a status never shows the pending
	// code gone and the device not yet there.
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.Store.Get()
	if err != nil {
		return Status{}, err
	}
	st := Status{SignedIn: row.SignedIn(), API: row.API, DeviceID: row.DeviceID, Error: s.lastErr, Expired: s.expired}
	if s.Name != nil {
		st.DeviceName = CleanName(s.Name())
	}
	if row.SignedIn() && row.Account.Login != "" {
		a := row.Account
		st.Account = &a
	}
	if !row.SignedIn() && row.SignedOut.At != 0 {
		so := row.SignedOut
		st.SignedOut = &so
	}
	if s.pending != nil {
		p := *s.pending
		st.Pending = &p
	}
	return st, nil
}

func (s *Service) Login(ctx context.Context, api string, force bool) (Pending, error) {
	return s.LoginAfter(ctx, s.Ticket(), api, force)
}

// Ticket marks a login's place among cancels. A caller that runs the login in the background takes it when the
// request arrives, so a cancel that arrives after it still ends the login.
func (s *Service) Ticket() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancels
}

// LoginAfter is Login for a request that took its Ticket, asked, on arrival. Until the code comes back, ctx ending ends it too.
func (s *Service) LoginAfter(ctx context.Context, asked int, api string, force bool) (Pending, error) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.mu.Lock()
	if s.cancels != asked {
		s.mu.Unlock()
		return Pending{}, ErrLoginCancelled
	}
	if s.pending != nil {
		p := *s.pending
		s.mu.Unlock()
		return p, nil
	}
	s.mu.Unlock()
	row, err := s.Store.Get()
	if err != nil {
		return Pending{}, err
	}
	if row.SignedIn() && !force {
		return Pending{}, ErrAlreadySignedIn
	}
	// A forced login leaves the old device alone until the new one is approved.
	var old *Row
	if row.SignedIn() {
		old = &row
	}
	if api == "" {
		api = s.API
	}
	if err := ValidBase(api); err != nil {
		return Pending{}, err
	}
	base := s.Ctx
	if base == nil {
		base = context.Background()
	}
	pctx, cancel := context.WithCancel(base)
	// Registered before the request so a Cancel or Logout during it ends this login too.
	s.mu.Lock()
	if s.cancels != asked {
		s.mu.Unlock()
		cancel()
		return Pending{}, ErrLoginCancelled
	}
	s.cancel = cancel
	s.mu.Unlock()
	left := context.AfterFunc(ctx, cancel)
	c := NewClient(api, s.HTTP)
	dc, err := c.DeviceCode(pctx, CleanName(s.Name()))
	stayed := left()
	s.mu.Lock()
	defer s.mu.Unlock()
	// The requester's leaving may have begun to cancel pctx and not yet done so.
	if err == nil && !stayed {
		err = ctx.Err()
	}
	if err == nil {
		err = pctx.Err()
	}
	if err != nil {
		cancel()
		s.cancel = nil
		return Pending{}, err
	}
	p := Pending{UserCode: dc.UserCode, VerificationURI: dc.VerificationURI, VerificationURIComplete: dc.VerificationURIComplete, ExpiresAt: s.Clock.now().Add(time.Duration(dc.ExpiresIn) * time.Second).UnixMilli()}
	s.pending, s.lastErr, s.expired = &p, "", false
	s.notifyLocked()
	go s.finish(pctx, c, dc, old)
	return p, nil
}

func (s *Service) finish(ctx context.Context, c *Client, dc DeviceCode, old *Row) {
	g, err := Poll(ctx, c, dc, s.Clock)
	var account Account
	if err == nil && ctx.Err() == nil {
		account = fetchAccount(ctx, c, g)
	}
	if err == nil && old != nil && ctx.Err() == nil {
		// Not under mu: it waits on the api. A cancel that lands meanwhile drops the new grant, and the old
		// device, now signed out, reads as signed out at its next 401.
		s.signOutRemote(context.Background(), *old)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The api refuses a report from this login until those logouts free the machines.
	for s.leaving > 0 && ctx.Err() == nil {
		if s.changed == nil {
			s.changed = make(chan struct{})
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		}
		s.mu.Lock()
	}
	// Checked under mu, as Cancel and Logout cancel under it: a grant that lands after them is dropped, not stored.
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		err = s.Store.SaveLogin(c.Base, g.DeviceID, g.RefreshToken)
	}
	if err == nil && account.Login != "" {
		if aerr := s.Store.SetAccount(g.DeviceID, account); aerr != nil {
			log.Printf("cloud: keeping the account: %v", aerr)
		}
	}
	s.pending, s.cancel = nil, nil
	switch {
	case errors.Is(err, ErrCodeExpired):
		s.expired = true
	case err != nil:
		s.lastErr = err.Error()
	}
	s.notifyLocked()
	if err == nil && s.OnSignIn != nil {
		go s.OnSignIn()
	}
}

func (s *Service) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelLocked()
}

func (s *Service) cancelLocked() {
	s.cancels++
	if s.cancel == nil {
		return
	}
	s.cancel()
	s.pending, s.cancel, s.lastErr, s.expired = nil, nil, "", false
	s.notifyLocked()
}

// fetchAccount asks the api who just signed in. It is best effort: a login doesn't fail for it, and the status shows
// no account until the next login.
func fetchAccount(ctx context.Context, c *Client, g Grant) Account {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	access, err := c.AccessToken(ctx, g.RefreshToken)
	if err == nil {
		var a Account
		if a, err = c.Account(ctx, access); err == nil {
			return a
		}
	}
	log.Printf("cloud: reading the account: %v", err)
	return Account{}
}

// signOutRemote deletes row's device from the account, which also frees the machines it reported for the next
// login to bind. It is best effort: a network failure or a 401 (already signed out) only gets logged.
func (s *Service) signOutRemote(ctx context.Context, row Row) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c := NewClient(row.API, s.HTTP)
	access, err := c.AccessToken(ctx, row.RefreshToken)
	if err == nil {
		err = c.DeleteDevice(ctx, access, row.DeviceID)
	}
	if err != nil {
		log.Printf("cloud: signing this device out of the account: %v", err)
	}
}

func (s *Service) Logout(ctx context.Context) error {
	return s.StartLogout()(ctx)
}

// StartLogout ends a pending login and drops this device's sign-in at once, and returns the call that signs the device
// out of the account, which waits on the api. A caller that gets requests in order starts it on arrival, so a login
// sent after it starts from signed out.
func (s *Service) StartLogout() func(ctx context.Context) error {
	// One step under mu, so no login can start or land between the cancel and the row going.
	s.mu.Lock()
	s.cancelLocked()
	row, err := s.Store.Get()
	if err == nil {
		err = s.Store.Logout(row.DeviceID)
	}
	remote := err == nil && row.SignedIn()
	s.lastErr, s.expired = "", false
	if remote {
		s.leaving++
	}
	s.notifyLocked()
	s.mu.Unlock()
	return func(ctx context.Context) error {
		if remote {
			// Not cut off when the requester leaves: its token is gone here, so nothing would sign it out later.
			s.signOutRemote(context.WithoutCancel(ctx), row)
			s.mu.Lock()
			s.leaving--
			s.notifyLocked()
			s.mu.Unlock()
		}
		return err
	}
}

// access is an access token for audience, from this device's refresh token. A device the api signed out loses its
// token here too, and keeps who signed it out.
func (s *Service) access(ctx context.Context, audience string) (*Client, string, Row, error) {
	row, err := s.Store.Get()
	if err != nil {
		return nil, "", row, err
	}
	if !row.SignedIn() {
		return nil, "", row, ErrNotSignedIn
	}
	c := NewClient(row.API, s.HTTP)
	access, err := c.AccessFor(ctx, row.RefreshToken, audience)
	if errors.Is(err, ErrSignedOut) {
		if serr := s.Store.DropSignedOut(row.DeviceID, err, s.Clock.now()); serr != nil {
			log.Printf("cloud: clearing the token: %v", serr)
		}
		s.Poke()
	}
	return c, access, row, err
}

func (s *Service) Machines(ctx context.Context) (MachineList, error) {
	c, access, _, err := s.access(ctx, "api")
	if err != nil {
		return MachineList{}, err
	}
	return c.Machines(ctx, access)
}

// MintToken is an access token for hostID, a machine of this account, for the desktop to present to that machine.
// It is the one place this device's refresh token turns into something a client holds.
func (s *Service) MintToken(ctx context.Context, hostID string) (string, time.Time, error) {
	if hostID == "" || hostID == "api" {
		return "", time.Time{}, ErrUnknownMachine
	}
	_, token, _, err := s.access(ctx, hostID)
	if err != nil {
		return "", time.Time{}, err
	}
	expires, ok := unverifiedExp(token)
	if !ok {
		return "", time.Time{}, errors.New("POST token: the api gave something that isn't an access token")
	}
	return token, expires, nil
}

// Route answers with the machine list after the change. refused is a relay with no free slot: the list is then the
// api's current one, so the caller can show who holds the slots.
func (s *Service) Route(ctx context.Context, hostID, route, from string) (list MachineList, refused bool, err error) {
	c, access, _, err := s.access(ctx, "api")
	if err != nil {
		return MachineList{}, false, err
	}
	list, err = c.SetRoute(ctx, access, hostID, route, from)
	if errors.Is(err, ErrRelayFull) {
		list, err = c.Machines(ctx, access)
		return list, true, err
	}
	return list, false, err
}

func (s *Service) Devices(ctx context.Context) ([]Device, error) {
	c, access, _, err := s.access(ctx, "api")
	if err != nil {
		return nil, err
	}
	return c.Devices(ctx, access)
}

// Revoke signs a device of the account out. self says it was this one, which is then signed out here too: asking the
// api for anything more would only find it signed out.
func (s *Service) Revoke(ctx context.Context, deviceID string) (self bool, err error) {
	c, access, row, err := s.access(ctx, "api")
	if err != nil {
		return false, err
	}
	if err := c.DeleteDevice(ctx, access, deviceID); err != nil {
		return false, err
	}
	if deviceID != row.DeviceID {
		return false, nil
	}
	return true, s.signOutLocal(row)
}

// DeleteAccount deletes the account, then signs this device out here only: its device went with the account.
func (s *Service) DeleteAccount(ctx context.Context) error {
	c, access, row, err := s.access(ctx, "api")
	if err != nil {
		return err
	}
	if err := c.DeleteAccount(ctx, access); err != nil {
		return err
	}
	return s.signOutLocal(row)
}

// signOutLocal drops row's device's sign-in here and ends a pending login, without telling the api. It does nothing
// when another sign-in or logout has replaced the device since row was read: a slow answer from the api must not end
// what came after it.
func (s *Service) signOutLocal(row Row) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.Store.Get()
	if err != nil || cur.DeviceID != row.DeviceID {
		return err
	}
	s.cancelLocked()
	err = s.Store.Logout(row.DeviceID)
	s.lastErr, s.expired = "", false
	s.notifyLocked()
	return err
}
