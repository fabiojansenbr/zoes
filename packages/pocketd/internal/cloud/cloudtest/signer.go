// Package cloudtest is a stand-in for the api's token side: Ed25519 keys, their JWKS, and a /token that signs.
package cloudtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Signer serves /.well-known/jwks.json and POST /token on its own URL, which is the issuer of its tokens.
type Signer struct {
	*httptest.Server
	// Fetches counts GETs of the JWKS.
	Fetches atomic.Int64
	Now     func() time.Time
	// User, Device and Kind are the claims /token signs.
	User, Device, Kind string

	mu        sync.Mutex
	hold      chan struct{}
	keys      map[string]ed25519.PrivateKey
	published map[string]bool
	// Tokens is what /token asked for, one audience per call.
	tokens []string
}

func NewSigner(t *testing.T) *Signer {
	t.Helper()
	s := &Signer{Now: time.Now, User: "user-1", Device: "dev-1", Kind: "desktop", keys: map[string]ed25519.PrivateKey{}, published: map[string]bool{}}
	s.AddKey("k1", true)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", s.serveJWKS)
	mux.HandleFunc("POST /token", s.serveToken)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// AddKey makes a key that signs under kid, and lists it in the JWKS when publish is set.
func (s *Signer) AddKey(kid string, publish bool) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[kid] = priv
	s.published[kid] = publish
}

// Unpublish takes kid out of the JWKS, as a key the api retired.
func (s *Signer) Unpublish(kid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.published[kid] = false
}

// Hold makes the JWKS wait until the returned release is called; a second Hold waits for the first's release.
func (s *Signer) Hold() (release func()) {
	ch := make(chan struct{})
	s.mu.Lock()
	s.hold = ch
	s.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

func (s *Signer) Publish(kid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.published[kid] = true
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *Signer) serveJWKS(w http.ResponseWriter, _ *http.Request) {
	s.Fetches.Add(1)
	s.mu.Lock()
	hold := s.hold
	s.mu.Unlock()
	if hold != nil {
		<-hold
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []map[string]string
	for kid, priv := range s.keys {
		if s.published[kid] {
			keys = append(keys, map[string]string{"kty": "OKP", "crv": "Ed25519", "x": b64(priv.Public().(ed25519.PublicKey)), "kid": kid, "alg": "EdDSA", "use": "sig"})
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"keys": keys})
}

func (s *Signer) serveToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Audience string `json:"audience"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	s.mu.Lock()
	s.tokens = append(s.tokens, in.Audience)
	s.mu.Unlock()
	json.NewEncoder(w).Encode(map[string]any{"access_token": s.Access(s.User, s.Device, s.Kind, in.Audience, 15*time.Minute), "token_type": "Bearer", "expires_in": 900})
}

// Audiences lists the audience of every /token call so far.
func (s *Signer) Audiences() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.tokens...)
}

// Access signs a token as the api does, valid for ttl from Now, issued by this server.
func (s *Signer) Access(sub, dev, kind, aud string, ttl time.Duration) string {
	now := s.Now()
	return s.Sign("k1", "EdDSA", map[string]any{"iss": s.URL, "sub": sub, "dev": dev, "kind": kind, "aud": aud, "iat": now.Unix(), "exp": now.Add(ttl).Unix()})
}

// Sign signs claims with the key kid, under a header that says alg and kid. A kid with no key signs with k1.
func (s *Signer) Sign(kid, alg string, claims map[string]any) string {
	s.mu.Lock()
	priv, ok := s.keys[kid]
	if !ok {
		priv = s.keys["k1"]
	}
	s.mu.Unlock()
	head, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	body, _ := json.Marshal(claims)
	in := b64(head) + "." + b64(body)
	return in + "." + b64(ed25519.Sign(priv, []byte(in)))
}
