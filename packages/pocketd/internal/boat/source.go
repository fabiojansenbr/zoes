package boat

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// ErrSignedOut is no account to act for: nobody signed in, or Boat no longer honours the saved login.
var ErrSignedOut = errors.New("Sign in with Boat first")

// TokenSource gives the bearer token for each call to Boat.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// Static is a token that never changes.
type Static string

func (s Static) Token(context.Context) (string, error) { return string(s), nil }

// refreshAhead is how long before an access token ends it is replaced.
const refreshAhead = 5 * time.Minute

// Source gives the saved account's access token, refreshing it ahead of its end. One Source serves every caller:
// Boat disconnects an app that reuses a refresh token a minute after it rotated, so a refresh never runs twice at once.
type Source struct {
	Store *Store
	OAuth OAuth
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu sync.Mutex
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Source) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.Store.Load()
	if cur.Refresh == "" {
		return "", ErrSignedOut
	}
	if cur.Access != "" && s.now().Add(refreshAhead).Before(cur.Expires) {
		return cur.Access, nil
	}
	// Boat rotates the refresh token on this call, so it runs on even when the caller gives up: the new one must be saved.
	got, err := s.OAuth.Refresh(context.WithoutCancel(ctx), cur.Refresh)
	if err != nil {
		if te, ok := errors.AsType[*TokenError](err); ok && te.Dead() {
			s.Store.Clear()
			return "", ErrSignedOut
		}
		return "", err
	}
	next := Session{Refresh: got.Refresh, Access: got.Access, Expires: s.now().Add(got.Lifetime), Scope: cmp.Or(got.Scope, cur.Scope), Account: cur.Account}
	// Saved before the access token is used: the old refresh token is no good now.
	if err := s.Store.Save(next); err != nil {
		return "", err
	}
	return next.Access, nil
}

// SignIn saves a new login, replacing any other.
func (s *Source) SignIn(t Tokens) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Store.Save(Session{Refresh: t.Refresh, Access: t.Access, Expires: s.now().Add(t.Lifetime), Scope: cmp.Or(t.Scope, strings.Join(Scopes, " "))})
}

// SetAccount names the account the saved login is for.
func (s *Source) SetAccount(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.Store.Load()
	if cur.Refresh == "" {
		return ErrSignedOut
	}
	cur.Account = name
	return s.Store.Save(cur)
}

// SignOut tells Boat the login is over, as best it can, and forgets it.
func (s *Source) SignOut(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur := s.Store.Load(); cur.Refresh != "" {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		s.OAuth.Revoke(ctx, cur.Refresh)
		cancel()
	}
	return s.Store.Clear()
}
