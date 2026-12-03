package cloud

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	checkEvery  = 60 * time.Second
	reportEvery = 6 * time.Hour
	backoffMin  = time.Second
	backoffMax  = 5 * time.Minute
)

// Reporter idles while signed out, so a login picks it up without a restart.
type Reporter struct {
	Store  *Store
	HTTP   *http.Client
	Clock  Clock
	HostID string
	Name   func() string
	Addrs  func() []string
	// OS is this machine's system, like "macOS 15.1"; nil or empty when unknown.
	OS          func() string
	OnSignedOut func()
	// OnAccount runs when a report learns an account other than the row held.
	OnAccount func()

	wakeOnce sync.Once
	wake     chan struct{}
	// atStart makes the first report of a run go out whatever the row says, until one is answered.
	atStart bool
	// blocked is the device the api refused with 403. A new login is a new device, so it reports again.
	blocked string
}

func (r *Reporter) init() {
	r.wakeOnce.Do(func() { r.wake = make(chan struct{}, 1) })
}

func (r *Reporter) Wake() {
	r.init()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Reporter) Run(ctx context.Context) {
	r.init()
	r.atStart = true
	failures := 0
	for {
		wait := checkEvery
		if err := r.Step(ctx); err != nil {
			failures++
			wait = backoff(failures)
		} else {
			failures = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
			failures = 0
		case <-r.Clock.after(wait):
		}
	}
}

func backoff(failures int) time.Duration {
	d := backoffMin
	for i := 1; i < failures && d < backoffMax; i++ {
		d *= 2
	}
	return min(d, backoffMax)
}

// Step reports if signed in and something is due. A signed-out device and a refused machine are not errors: both
// wait for the next login. An error is a failure to retry with backoff.
func (r *Reporter) Step(ctx context.Context) error {
	row, err := r.Store.Get()
	if err != nil {
		log.Printf("cloud: reading its state: %v", err)
		return err
	}
	if !row.SignedIn() || row.DeviceID == r.blocked {
		return nil
	}
	addrs := r.Addrs()
	_, fp, err := r.Store.Identity()
	if err != nil {
		log.Printf("cloud: machine key: %v", err)
		return err
	}
	if !r.atStart && slices.Equal(addrs, row.Addresses) && fp == row.Fingerprint && r.Clock.now().Sub(row.ReportedAt) < reportEvery {
		return nil
	}
	err = r.Report(ctx, row, addrs)
	if err == nil || errors.Is(err, ErrSignedOut) || errors.Is(err, ErrForbidden) {
		r.atStart = false
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrSignedOut):
		log.Printf("cloud: signed out of Zoes Cloud")
		if err := r.Store.DropSignedOut(row.DeviceID, err, r.Clock.now()); err != nil {
			log.Printf("cloud: clearing the token: %v", err)
		}
		if r.OnSignedOut != nil {
			r.OnSignedOut()
		}
		return nil
	case errors.Is(err, ErrForbidden):
		log.Printf("cloud: %v; not reporting until the next login", err)
		r.blocked = row.DeviceID
		return nil
	}
	log.Printf("cloud: report failed: %v", err)
	return err
}

func (r *Reporter) Report(ctx context.Context, row Row, addrs []string) error {
	pub, fp, err := r.Store.Identity()
	if err != nil {
		return err
	}
	c := NewClient(row.API, r.HTTP)
	access, err := c.AccessToken(ctx, row.RefreshToken)
	if err != nil {
		return err
	}
	if sub := unverifiedSub(access); sub != "" {
		if err := r.Store.SetUser(row.DeviceID, sub); err != nil {
			log.Printf("cloud: keeping the account: %v", err)
		} else if sub != row.UserID && r.OnAccount != nil {
			r.OnAccount()
		}
	}
	var osName string
	if r.OS != nil {
		osName = cleanName(r.OS())
	}
	if err := c.PutMachine(ctx, access, r.HostID, CleanName(r.Name()), pub, addrs, osName); err != nil {
		return err
	}
	return r.Store.SetReported(row.DeviceID, addrs, fp, r.Clock.now())
}
