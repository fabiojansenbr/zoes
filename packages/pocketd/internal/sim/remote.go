package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Machine is a place devices run. ID is "" for this one, else its host's id.
type Machine struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

type Machines interface {
	List() []Machine
	// Dial opens a conn to the devices of the pocketd on host id, whose Tunnel serves it.
	Dial(ctx context.Context, id string) (net.Conn, error)
}

// machines is this machine, then its hosts.
func (s *Service) machines() []Machine {
	out := []Machine{{Name: "This machine", Online: true}}
	if s.Machines != nil {
		out = append(out, s.Machines.List()...)
	}
	return out
}

// Tunnel serves this machine's devices on c, a conn another pocketd of its owner's opened, until it closes. It serves
// no page and reaches no third machine.
func (s *Service) Tunnel(c net.Conn) {
	l := &oneConn{done: make(chan struct{})}
	// Not the server's word for it: a socket taken over for input outlives the server's interest in it.
	l.conn = &endingConn{c, l}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.route(w, r, strings.TrimPrefix(r.URL.Path, "/"))
		}),
		ReadHeaderTimeout: time.Minute,
	}
	srv.Serve(l)
}

// endingConn ends its listener as it closes.
type endingConn struct {
	net.Conn
	l *oneConn
}

func (c *endingConn) Close() error {
	defer c.l.Close()
	return c.Conn.Close()
}

// oneConn is a listener for the conn already at hand; its second Accept waits for the end.
type oneConn struct {
	mu    sync.Mutex
	conn  net.Conn
	done  chan struct{}
	close sync.Once
}

func (l *oneConn) Accept() (net.Conn, error) {
	l.mu.Lock()
	c := l.conn
	l.conn = nil
	l.mu.Unlock()
	if c != nil {
		return c, nil
	}
	<-l.done
	return nil, net.ErrClosed
}

func (l *oneConn) Close() error {
	l.close.Do(func() { close(l.done) })
	return nil
}

func (l *oneConn) Addr() net.Addr { return &net.TCPAddr{} }

var errNoHost = errors.New("That machine isn't linked")

func (s *Service) transport(host string) (*http.Transport, error) {
	if s.Machines == nil {
		return nil, errNoHost
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.dials[host]; t != nil {
		return t, nil
	}
	t := &http.Transport{
		DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return s.Machines.Dial(ctx, host) },
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
	}
	s.dials[host] = t
	return t, nil
}

// remote passes the page's request to host's own devices.
func (s *Service) remote(w http.ResponseWriter, r *http.Request, host, route string) {
	if route == "api/screenshot" && r.Method == http.MethodPost {
		s.remoteShot(w, r, host, route)
		return
	}
	t, err := s.transport(host)
	if err != nil {
		reply(w, http.StatusNotFound, err)
		return
	}
	p := &httputil.ReverseProxy{
		Transport: t,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "http", Host: "devices", Path: "/" + route, RawQuery: r.URL.RawQuery}
			pr.Out.Host = ""
			// It names this machine's page, which the other end would take for a stranger's.
			pr.Out.Header.Del("Origin")
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			reply(w, http.StatusBadGateway, dialError(err))
		},
	}
	p.ServeHTTP(w, r)
}

// dialError is the reason without the address the transport puts before it, which is made up.
func dialError(err error) error {
	var op *url.Error
	if errors.As(err, &op) {
		return op.Err
	}
	return err
}

// remoteShot takes the screenshot there and keeps it here, where the chat it goes to can read it.
func (s *Service) remoteShot(w http.ResponseWriter, r *http.Request, host, route string) {
	var shot Shot
	if err := s.Call(r.Context(), host, route, http.MaxBytesReader(w, r.Body, maxBody), &shot); err != nil {
		reply(w, http.StatusBadGateway, err)
		return
	}
	answer(w)(s.fetchShot(r.Context(), host, shot))
}

// fetchShot copies a host's screenshot here; this machine's own is already.
func (s *Service) fetchShot(ctx context.Context, host string, shot Shot) (*Shot, error) {
	if host == "" {
		return &shot, nil
	}
	res, err := s.request(ctx, host, http.MethodGet, "api/file?path="+url.QueryEscape(shot.Path), nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	path, err := s.newShot()
	if err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, 64<<20))
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(path)
		return nil, err
	}
	return &Shot{Path: path, URL: "api/file?path=" + path}, nil
}

// request sends one to host's devices, and turns a refusal into an error. "" is this machine, reached in memory.
func (s *Service) request(ctx context.Context, host, method, route string, body io.Reader) (*http.Response, error) {
	var t http.RoundTripper = local{s}
	if host != "" {
		remote, err := s.transport(host)
		if err != nil {
			return nil, err
		}
		t = remote
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://devices/"+route, body)
	if err != nil {
		return nil, err
	}
	res, err := t.RoundTrip(req)
	if err != nil {
		return nil, dialError(err)
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		var v struct{ Error string }
		json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&v)
		if v.Error == "" {
			// An answer of no shape of ours is one to a call it doesn't know.
			v.Error = "That machine's Zoes can't do that yet. Update Zoes there"
		}
		return nil, errors.New(v.Error)
	}
	return res, nil
}

// Call posts body to a route on host and reads the JSON it answers into out.
func (s *Service) Call(ctx context.Context, host, route string, body io.Reader, out any) error {
	res, err := s.request(ctx, host, http.MethodPost, route, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

// local answers a request with this machine's own routes.
type local struct{ s *Service }

func (l local) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body == nil {
		r.Body = http.NoBody
	}
	w := &recorder{header: http.Header{}, code: http.StatusOK}
	l.s.route(w, r, strings.TrimPrefix(r.URL.Path, "/"))
	return &http.Response{StatusCode: w.code, Header: w.header, Body: io.NopCloser(&w.body)}, r.Context().Err()
}

type recorder struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(code int)        { r.code = code }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
