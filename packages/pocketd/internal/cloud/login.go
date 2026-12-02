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
)

// Clock is what a test replaces to run a poll without waiting.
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

func (c Clock) after(d time.Duration) <-chan time.Time {
	if c.After == nil {
		return time.After(d)
	}
	return c.After(d)
}

// Poll waits for the user to approve dc, polling at the interval the api gave. A network error or a 5xx doesn't end
// it; a code the api refuses, the expiry and ctx do.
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
	Pending  *Pending
	// Error is why the last login ended without signing in; the next login clears it.
	Error string
}

// Service runs a login in the background for the desktop and the CLI, and keeps the row in step. A second login
// while one is pending gets the same code.
type Service struct {
	Store *Store
	HTTP  *http.Client
	Clock Clock
	// API is the default base URL when a login names none.
	API string
	// Name is what the device is called in the account's list.
	Name func() string
	// Ctx ends pending logins; nil means they live until they finish.
	Ctx context.Context
	// OnSignIn runs after a login is stored, so the reporter reports at once.
	OnSignIn func()

	loginMu sync.Mutex
	mu      sync.Mutex
	pending *Pending
	cancel  context.CancelFunc
	lastErr string
	changed chan struct{}
}

// Changed closes when the status changes; ask again for the next change.
func (s *Service) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	return s.changed
}

// Poke tells whoever waits on Changed that the status moved.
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
	st := Status{SignedIn: row.SignedIn(), API: row.API, DeviceID: row.DeviceID, Error: s.lastErr}
	if s.pending != nil {
		p := *s.pending
		st.Pending = &p
	}
	return st, nil
}

// Login asks the api for a code and returns it, then waits for the approval in the background. force signs in
// again over a device that is still signed in.
func (s *Service) Login(ctx context.Context, api string, force bool) (Pending, error) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.mu.Lock()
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
	s.cancel = cancel
	s.mu.Unlock()
	c := NewClient(api, s.HTTP)
	dc, err := c.DeviceCode(pctx, CleanName(s.Name()))
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		err = pctx.Err()
	}
	if err != nil {
		cancel()
		s.cancel = nil
		return Pending{}, err
	}
	p := Pending{UserCode: dc.UserCode, VerificationURI: dc.VerificationURI, VerificationURIComplete: dc.VerificationURIComplete, ExpiresAt: s.Clock.now().Add(time.Duration(dc.ExpiresIn) * time.Second).UnixMilli()}
	s.pending, s.lastErr = &p, ""
	s.notifyLocked()
	go s.finish(pctx, c, dc, old)
	return p, nil
}

func (s *Service) finish(ctx context.Context, c *Client, dc DeviceCode, old *Row) {
	g, err := Poll(ctx, c, dc, s.Clock)
	if err == nil && old != nil && ctx.Err() == nil {
		// Not under mu: it waits on the api. A cancel that lands meanwhile drops the new grant, and the old
		// device, now signed out, reads as signed out at its next 401.
		s.signOutRemote(context.Background(), *old)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Checked under mu, as Cancel and Logout cancel under it: a grant that lands after them is dropped, not stored.
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		err = s.Store.SaveLogin(c.Base, g.DeviceID, g.RefreshToken)
	}
	s.pending, s.cancel = nil, nil
	if err != nil {
		s.lastErr = err.Error()
	}
	s.notifyLocked()
	if err == nil && s.OnSignIn != nil {
		go s.OnSignIn()
	}
}

// Cancel ends a pending login and leaves the sign-in as it is.
func (s *Service) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel == nil {
		return
	}
	s.cancel()
	s.pending, s.cancel, s.lastErr = nil, nil, ""
	s.notifyLocked()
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

// Logout ends a pending login, signs the device out of the account as far as it can reach the api, and forgets
// it locally whatever the api said.
func (s *Service) Logout(ctx context.Context) error {
	s.Cancel()
	if row, err := s.Store.Get(); err == nil && row.SignedIn() {
		s.signOutRemote(ctx, row)
	}
	err := s.Store.Logout()
	s.mu.Lock()
	s.lastErr = ""
	s.mu.Unlock()
	s.Poke()
	return err
}

// Machines lists the account's machines.
func (s *Service) Machines(ctx context.Context) ([]Machine, error) {
	row, err := s.Store.Get()
	if err != nil {
		return nil, err
	}
	if !row.SignedIn() {
		return nil, ErrNotSignedIn
	}
	c := NewClient(row.API, s.HTTP)
	access, err := c.AccessToken(ctx, row.RefreshToken)
	if errors.Is(err, ErrSignedOut) {
		if err := s.Store.ClearRefresh(row.DeviceID); err != nil {
			log.Printf("cloud: clearing the token: %v", err)
		}
		s.Poke()
		return nil, ErrSignedOut
	}
	if err != nil {
		return nil, err
	}
	return c.Machines(ctx, access)
}
