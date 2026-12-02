package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const secret = "refresh-secret-123"

type call struct {
	Method, Path, Auth, Body string
}

// stubAPI is the api's contract, answering what the test sets and recording what it was asked.
type stubAPI struct {
	*httptest.Server
	mu    sync.Mutex
	calls []call
	// device is the answer of POST /device/token: each entry is a status and body, the last one repeats.
	device []stubReply
	token  stubReply
	put    stubReply
	list   stubReply
}

type stubReply struct {
	Status int
	Body   string
}

func newStub(t *testing.T) *stubAPI {
	t.Helper()
	s := &stubAPI{
		token:  stubReply{200, `{"access_token":"access-1","expires_in":900}`},
		put:    stubReply{200, `{}`},
		device: []stubReply{{200, `{"refresh_token":"` + secret + `","device_id":"dev-1"}`}},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, call{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(raw)})
		var reply stubReply
		switch r.URL.Path {
		case "/device/code":
			reply = stubReply{200, `{"device_code":"dc-1","user_code":"ABCD-EFGH","verification_uri":"` + s.URL + `/device","interval":5,"expires_in":600}`}
		case "/device/token":
			reply = s.device[0]
			if len(s.device) > 1 {
				s.device = s.device[1:]
			}
		case "/token":
			reply = s.token
		case "/machines":
			reply = s.list
		default:
			reply = s.put
		}
		s.mu.Unlock()
		w.WriteHeader(reply.Status)
		io.WriteString(w, reply.Body)
	}))
	t.Cleanup(s.Close)
	return s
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

// clock never waits: each After is recorded and fires at once, and cancel ends the loop after stop waits.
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
