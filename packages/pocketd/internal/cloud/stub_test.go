package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const secret = "refresh-secret-123"

type call struct {
	Method, Path, Auth, Body string
}

type stubAPI struct {
	*httptest.Server
	mu       sync.Mutex
	calls    []call
	device   []stubReply
	token    stubReply
	put      stubReply
	list     stubReply
	account  stubReply
	route    stubReply
	devices  stubReply
	complete string
	code     *stubReply
	gate     chan struct{}
	// enforce makes the stub keep devices and bind each machine to the device that first reported it, as the api
	// does: a report from another live device is a 403, and signing a device out frees its machines.
	// signOut, when set, holds the next DELETE until it is closed.
	signOut chan struct{}
	enforce bool
	issued  int
	revoked map[string]bool
	bound   map[string]string
}

type stubReply struct {
	Status int
	Body   string
}

func newStub(t *testing.T) *stubAPI {
	t.Helper()
	s := &stubAPI{
		token:   stubReply{200, `{"access_token":"access-1","expires_in":900}`},
		put:     stubReply{200, `{}`},
		device:  []stubReply{{200, `{"refresh_token":"` + secret + `","device_id":"dev-1"}`}},
		account: stubReply{200, `{"login":"mingo023","provider":"github","created_at":"2026-12-01T10:00:00.000Z"}`},
		devices: stubReply{200, `{"devices":[]}`},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, call{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(raw)})
		var reply stubReply
		gate := s.gate
		if r.URL.Path == "/device/code" && gate != nil {
			s.mu.Unlock()
			<-gate
			s.mu.Lock()
		}
		if held := s.signOut; held != nil && r.Method == "DELETE" {
			s.signOut = nil
			s.mu.Unlock()
			<-held
			s.mu.Lock()
		}
		if s.enforce {
			reply = s.enforcedLocked(r, raw)
			s.mu.Unlock()
			w.WriteHeader(reply.Status)
			io.WriteString(w, reply.Body)
			return
		}
		switch r.URL.Path {
		case "/device/code":
			if s.code != nil {
				reply = *s.code
				break
			}
			reply = stubReply{200, `{"device_code":"dc-1","user_code":"WDJ-MJH","verification_uri":"` + s.URL + `/device",` + s.completeField() + `"interval":5,"expires_in":600}`}
		case "/device/token":
			reply = s.device[0]
			if len(s.device) > 1 {
				s.device = s.device[1:]
			}
		case "/token":
			reply = s.token
		case "/machines":
			reply = s.list
		case "/account":
			reply = s.put
			if r.Method == "GET" {
				reply = s.account
			}
		case "/devices":
			reply = s.devices
		default:
			if strings.HasSuffix(r.URL.Path, "/route") {
				reply = s.route
				break
			}
			reply = s.put
		}
		s.mu.Unlock()
		w.WriteHeader(reply.Status)
		io.WriteString(w, reply.Body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *stubAPI) completeField() string {
	if s.complete == "" {
		return ""
	}
	return `"verification_uri_complete":"` + s.URL + s.complete + `",`
}

func (s *stubAPI) enforcedLocked(r *http.Request, raw []byte) stubReply {
	if s.revoked == nil {
		s.revoked, s.bound = map[string]bool{}, map[string]string{}
	}
	dev := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer access-")
	switch {
	case r.URL.Path == "/device/code":
		return stubReply{200, `{"device_code":"dc","user_code":"WDJ-MJH","verification_uri":"` + s.URL + `/device","interval":5,"expires_in":600}`}
	case r.URL.Path == "/device/token":
		s.issued++
		return stubReply{200, fmt.Sprintf(`{"refresh_token":"refresh-dev-%d","device_id":"dev-%d"}`, s.issued, s.issued)}
	case r.URL.Path == "/token":
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		json.Unmarshal(raw, &body)
		id := strings.TrimPrefix(body.RefreshToken, "refresh-")
		if s.revoked[id] {
			return stubReply{401, `{"error":"invalid_grant"}`}
		}
		return stubReply{200, `{"access_token":"access-` + id + `","expires_in":900}`}
	case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/devices/"):
		id := strings.TrimPrefix(r.URL.Path, "/devices/")
		s.revoked[id] = true
		for host, owner := range s.bound {
			if owner == id {
				delete(s.bound, host)
			}
		}
		return stubReply{204, ""}
	case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/machines/"):
		host := strings.TrimPrefix(r.URL.Path, "/machines/")
		if owner, ok := s.bound[host]; ok && owner != dev && !s.revoked[owner] {
			return stubReply{403, `{"error":"bound_to_another_device"}`}
		}
		s.bound[host] = dev
		return stubReply{204, ""}
	}
	return stubReply{404, `{"error":"not_found"}`}
}

func (s *stubAPI) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *stubAPI) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		out = append(out, c.Method+" "+c.Path)
	}
	return out
}

func (s *stubAPI) last(path string) call {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.calls) - 1; i >= 0; i-- {
		if s.calls[i].Path == path {
			return s.calls[i]
		}
	}
	return call{}
}

func (s *stubAPI) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c.Path == path {
			n++
		}
	}
	return n
}

type clock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
	stop  int
	end   context.CancelFunc
}

func newClock() *clock { return &clock{now: time.Unix(1_800_000_000, 0)} }

func (c *clock) Clock() Clock {
	return Clock{
		Now: func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now },
		After: func(d time.Duration) <-chan time.Time {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.waits = append(c.waits, d)
			c.now = c.now.Add(d)
			if c.stop > 0 && len(c.waits) >= c.stop {
				c.end()
			}
			ch := make(chan time.Time, 1)
			ch <- c.now
			return ch
		},
	}
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *clock) durations() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.waits...)
}

func jsonBody(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.NewDecoder(bytes.NewReader([]byte(raw))).Decode(&m); err != nil {
		t.Fatalf("body %q: %v", raw, err)
	}
	return m
}
