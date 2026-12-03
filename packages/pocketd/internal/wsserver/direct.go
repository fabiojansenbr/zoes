package wsserver

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/cloud"
	"pocketd/internal/devices"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

const statusTokenExpired websocket.StatusCode = 4408

type directKey struct{}

// directConn is a cloud device on the TLS port. Its principal comes from its access token's kind and nothing the
// client sends, and the connection lives until the latest token it presented expires.
type directConn struct {
	who     peer.Principal
	device  string
	kind    cloud.Kind
	subject string

	mu      sync.Mutex
	expires time.Time
}

func newDirectConn(c cloud.Claims) *directConn {
	d := &directConn{device: c.Device, kind: c.Kind, subject: c.Subject, expires: c.Expires}
	if c.Kind == cloud.KindDesktop {
		d.who = peer.CloudDesktop("cloud:" + c.Device)
	} else {
		d.who = peer.FromDevice(devices.Device{ID: "cloud:" + c.Device, Scopes: devices.PhoneScopes})
	}
	return d
}

func (d *directConn) expiry() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.expires
}

var errNotTheSameDevice = errors.New("not this connection's device, or no later than its token")

// extend takes a fresh token for the same device, account and kind that outlasts the current one.
func (d *directConn) extend(c cloud.Claims) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c.Device != d.device || c.Kind != d.kind || c.Subject != d.subject || !c.Expires.After(d.expires) {
		return errNotTheSameDevice
	}
	d.expires = c.Expires
	return nil
}

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Values("Authorization")
	if len(h) != 1 || len(h[0]) <= len("Bearer ") || !strings.EqualFold(h[0][:len("Bearer ")], "Bearer ") {
		return "", false
	}
	return h[0][len("Bearer "):], true
}

// DirectHandler serves the TLS port: a WebSocket whose Authorization header carries an access token that passes
// Tokens. Everything else is a 401 before the upgrade, so a refused device never reaches hello.
func (s *Server) DirectHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, now := remoteIP(r), time.Now()
		if s.failures.locked(ip, now) {
			http.Error(w, "Too many attempts", http.StatusTooManyRequests)
			return
		}
		// Checking a token may wait on the api's keys, so it holds a preauth slot; ServeHTTP takes its own after.
		if s.preauth.Add(1) > maxPreauth {
			s.preauth.Add(-1)
			http.Error(w, "Busy", http.StatusServiceUnavailable)
			return
		}
		var claims cloud.Claims
		token, ok := bearer(r)
		err := cloud.ErrRefused
		if ok && s.Tokens != nil {
			claims, err = s.Tokens.Verify(r.Context(), token)
		}
		s.preauth.Add(-1)
		if errors.Is(err, cloud.ErrKeysUnavailable) {
			log.Printf("cloud: no direct connection from %s: %v", ip, err)
			http.Error(w, "Public keys unavailable", http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			s.failures.fail(ip, now)
			if ok {
				log.Printf("cloud: refused a direct connection from %s: %v", ip, err)
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		s.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), directKey{}, newDirectConn(claims))))
	})
}

func (c *conn) closeWith(status websocket.StatusCode, reason string) {
	c.closing.Store(&reason)
	c.ws.Close(status, reason)
}

// watchDirect closes c when its token expires, or when pocketd signs out or moves to another account.
func (c *conn) watchDirect() {
	for {
		var changed <-chan struct{}
		if c.s.Cloud != nil {
			changed = c.s.Cloud.Changed()
		}
		if row, err := c.s.Tokens.Store.Get(); err != nil || !row.SignedIn() || row.UserID != c.direct.subject {
			c.closeWith(statusUnpaired, "signed out")
			return
		}
		wait := c.direct.expiry().Sub(c.s.Clock.Time())
		if wait <= 0 {
			c.closeWith(statusTokenExpired, "token expired")
			return
		}
		select {
		case <-c.ctx.Done():
			return
		case <-c.s.Clock.Wait(wait):
		case <-changed:
		}
	}
}

func (c *conn) mintToken(m proto.ClientMessage) error {
	if c.direct != nil || !c.who.Has(peer.Own) {
		return &peer.Refusal{Code: proto.CodeScopeDenied, Message: "cloud.token {hostId} is for the owner on this computer"}
	}
	go func() {
		token, expires, err := c.s.Cloud.MintToken(c.ctx, m.HostID)
		c.cloud.mu.Lock()
		defer c.cloud.mu.Unlock()
		if err != nil {
			c.send(proto.NewError(m.ID, err.Error()))
			return
		}
		c.send(proto.NewCloudToken(m.ID, token, expires.UnixMilli()))
	}()
	return nil
}

func (c *conn) refreshToken(m proto.ClientMessage) error {
	if c.direct == nil {
		return errors.New("cloud.token {token} is for connections on the TLS port")
	}
	go func() {
		claims, err := c.s.Tokens.Verify(c.ctx, m.Token)
		if err == nil {
			err = c.direct.extend(claims)
		}
		c.cloud.mu.Lock()
		defer c.cloud.mu.Unlock()
		if err != nil {
			c.send(proto.NewErrorCode(m.ID, proto.CodeTokenRefused, "token refused"))
			return
		}
		c.send(proto.NewCloudTokenRefreshed(m.ID, claims.Expires.UnixMilli()))
	}()
	return nil
}
