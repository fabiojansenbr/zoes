package cloud

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrRefused is any token Verify won't accept. Its text never holds the token or a claim.
var ErrRefused = errors.New("token refused")

// ErrKeysUnavailable is a token Verify couldn't check because the api's keys couldn't be had; it isn't the token's fault.
var ErrKeysUnavailable = fmt.Errorf("%w: the api's public keys are unavailable", ErrRefused)

const (
	maxTokenLen   = 4096
	jwksRefetch   = time.Minute
	jwksMaxAge    = 10 * time.Minute
	jwksFetchWait = 10 * time.Second
	jwksPath      = "/.well-known/jwks.json"
	algEdDSA      = "EdDSA"
)

// Kind is what the api fixed a device to at sign-in.
type Kind string

const (
	KindDesktop Kind = "desktop"
	KindPhone   Kind = "phone"
)

// Claims are the checked claims of an access token the api signed.
type Claims struct {
	Subject string
	Device  string
	Kind    Kind
	Expires time.Time
}

// Verifier checks a device's access token against the api's public keys; EdDSA only.
type Verifier struct {
	Store  *Store
	HTTP   *http.Client
	Clock  Clock
	HostID string

	mu      sync.Mutex
	keysFor string
	keys    map[string]ed25519.PublicKey
	// fetchedAt is the last fetch attempt, failed or not, so unknown kids can't make this a request per token.
	fetchedAt   time.Time
	loadedAt    time.Time
	fetchFailed bool
	inflight    *keyFetch
	fetches     int
}

// Verify accepts a token this machine's api signed for this hostId and this machine's account. A signed-out machine,
// and one that hasn't learned its account yet, refuse everything.
func (v *Verifier) Verify(ctx context.Context, token string) (Claims, error) {
	row, err := v.Store.Get()
	if err != nil {
		return Claims{}, refuse("state unreadable")
	}
	if !row.SignedIn() || row.UserID == "" || row.API == "" {
		return Claims{}, refuse("not signed in")
	}
	if len(token) == 0 || len(token) > maxTokenLen {
		return Claims{}, refuse("bad size")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, refuse("not a JWT")
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if !decode(parts[0], &head) || head.Alg != algEdDSA || head.Kid == "" {
		return Claims{}, refuse("header")
	}
	key, status := v.key(ctx, row.API, head.Kid)
	switch status {
	case keyUnavailable:
		return Claims{}, ErrKeysUnavailable
	case keyUnknown:
		return Claims{}, refuse("unknown kid")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
		return Claims{}, refuse("signature")
	}
	var c struct {
		Iss  string `json:"iss"`
		Sub  string `json:"sub"`
		Dev  string `json:"dev"`
		Kind string `json:"kind"`
		Aud  string `json:"aud"`
		Exp  *int64 `json:"exp"`
	}
	if !decode(parts[1], &c) || c.Exp == nil {
		return Claims{}, refuse("claims")
	}
	switch {
	case c.Iss != origin(row.API):
		return Claims{}, refuse("issuer")
	case c.Aud != v.HostID:
		return Claims{}, refuse("audience")
	case c.Sub != row.UserID:
		return Claims{}, refuse("account")
	case Kind(c.Kind) != KindDesktop && Kind(c.Kind) != KindPhone, c.Dev == "":
		return Claims{}, refuse("device")
	case !time.Unix(*c.Exp, 0).After(v.Clock.now()):
		return Claims{}, refuse("expired")
	}
	return Claims{Subject: c.Sub, Device: c.Dev, Kind: Kind(c.Kind), Expires: time.Unix(*c.Exp, 0)}, nil
}

func refuse(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

func decode(segment string, into any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(segment)
	return err == nil && json.Unmarshal(raw, into) == nil
}

func origin(api string) string {
	u, err := url.Parse(api)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" && !(u.Scheme == "https" && p == "443" || u.Scheme == "http" && p == "80") {
		host += ":" + p
	}
	return u.Scheme + "://" + host
}

type keyStatus int

const (
	keyFound keyStatus = iota
	keyUnknown
	keyUnavailable
)

type keyFetch struct{ done chan struct{} }

// key finds kid among the api's keys. The keys expire after jwksMaxAge, so a retired key stops verifying; an unknown
// kid refetches at most once a minute, and callers wait on one fetch that holds no lock.
func (v *Verifier) key(ctx context.Context, api, kid string) (ed25519.PublicKey, keyStatus) {
	v.mu.Lock()
	if v.keysFor != api {
		v.keysFor, v.keys, v.loadedAt, v.fetchedAt, v.fetchFailed = api, nil, time.Time{}, time.Time{}, false
	}
	now := v.Clock.now()
	if k, ok := v.keys[kid]; ok && v.freshLocked(now) {
		v.mu.Unlock()
		return k, keyFound
	}
	if f := v.inflight; f != nil {
		v.mu.Unlock()
		select {
		case <-f.done:
			return v.lookup(api, kid)
		case <-ctx.Done():
			return nil, keyUnavailable
		}
	}
	if !v.fetchedAt.IsZero() && now.Sub(v.fetchedAt) < jwksRefetch {
		v.mu.Unlock()
		return v.lookup(api, kid)
	}
	f := &keyFetch{done: make(chan struct{})}
	v.inflight, v.fetchedAt = f, now
	v.fetches++
	v.mu.Unlock()

	keys, err := fetchKeys(context.Background(), api, v.HTTP)
	v.mu.Lock()
	if v.keysFor == api {
		if v.fetchFailed = err != nil; err == nil {
			v.keys, v.loadedAt = keys, now
		} else {
			log.Printf("cloud: fetching the api's public keys: %v", err)
		}
	}
	v.inflight = nil
	v.mu.Unlock()
	close(f.done)
	return v.lookup(api, kid)
}

func (v *Verifier) freshLocked(now time.Time) bool {
	return !v.loadedAt.IsZero() && now.Sub(v.loadedAt) < jwksMaxAge
}

func (v *Verifier) lookup(api, kid string) (ed25519.PublicKey, keyStatus) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.keysFor != api {
		return nil, keyUnknown
	}
	if k, ok := v.keys[kid]; ok && v.freshLocked(v.Clock.now()) {
		return k, keyFound
	}
	if v.fetchFailed {
		return nil, keyUnavailable
	}
	return nil, keyUnknown
}

func fetchKeys(ctx context.Context, api string, hc *http.Client) (map[string]ed25519.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, jwksFetchWait)
	defer cancel()
	var out struct {
		Keys []struct {
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Kid string `json:"kid"`
		} `json:"keys"`
	}
	if err := NewClient(api, hc).do(ctx, "GET", jwksPath, "", nil, &out); err != nil {
		return nil, err
	}
	keys := map[string]ed25519.PublicKey{}
	for _, k := range out.Keys {
		x, err := base64.RawURLEncoding.DecodeString(k.X)
		if k.Kty == "OKP" && k.Crv == "Ed25519" && k.Kid != "" && err == nil && len(x) == ed25519.PublicKeySize {
			keys[k.Kid] = ed25519.PublicKey(x)
		}
	}
	return keys, nil
}

// unverifiedSub reads sub from a token the api just handed over its own connection, so nothing here is trusted from a
// device. It is "" for a token that isn't a JWT.
func unverifiedSub(token string) string {
	parts := strings.Split(token, ".")
	var c struct {
		Sub string `json:"sub"`
	}
	if len(parts) != 3 || !decode(parts[1], &c) {
		return ""
	}
	return c.Sub
}

// unverifiedExp is the exp of a token the api just handed over its own connection.
func unverifiedExp(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	var c struct {
		Exp *int64 `json:"exp"`
	}
	if len(parts) != 3 || !decode(parts[1], &c) || c.Exp == nil {
		return time.Time{}, false
	}
	return time.Unix(*c.Exp, 0), true
}
