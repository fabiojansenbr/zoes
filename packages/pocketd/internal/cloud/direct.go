package cloud

import (
	"crypto/tls"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const directRecheck = 30 * time.Second

// Direct serves Handler over TLS 1.3 on Addrs while signed in, or always with WithoutSignIn.
type Direct struct {
	Store   *Store
	Handler http.Handler
	// Port and Enabled are read at every Refresh; a nil Enabled is always on.
	Addrs         func() []netip.Addr
	Port          func() int
	Enabled       func() bool
	WithoutSignIn bool

	// refresh runs one Refresh at a time, so one that read the settings earlier can't reopen what a later one closed.
	refresh sync.Mutex
	mu      sync.Mutex
	listen  func(network, addr string) (net.Listener, error)
	port    int
	lns     map[netip.Addr]*trackedListener
	conf    *tls.Config
	cert    func() (tls.Certificate, error)
	closed  bool
}

func (d *Direct) config() *tls.Config {
	if d.conf == nil {
		var mu sync.Mutex
		var cached *tls.Certificate
		d.conf = &tls.Config{
			MinVersion: tls.VersionTLS13,
			// A WebSocket upgrade needs the HTTP/1.1 conn, so h2 stays off.
			NextProtos: []string{"http/1.1"},
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				mu.Lock()
				defer mu.Unlock()
				if cached == nil {
					load := d.cert
					if load == nil {
						load = d.Store.Certificate
					}
					cert, err := load()
					if err != nil {
						return nil, err
					}
					cached = &cert
				}
				return cached, nil
			},
		}
	}
	return d.conf
}

func (d *Direct) Run(stop <-chan struct{}) {
	t := time.NewTicker(directRecheck)
	defer t.Stop()
	d.Refresh()
	for {
		select {
		case <-stop:
			d.Close()
			return
		case <-t.C:
			d.Refresh()
		}
	}
}

// Refresh binds the addresses that appeared and closes the listeners that no longer apply. Connections already
// accepted live until they drop.
func (d *Direct) Refresh() {
	d.refresh.Lock()
	defer d.refresh.Unlock()
	var want []netip.Addr
	port := d.Port()
	row, err := d.Store.Get()
	if err == nil && (d.WithoutSignIn || row.SignedIn()) && port > 0 && (d.Enabled == nil || d.Enabled()) {
		want = d.Addrs()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	for a, ln := range d.lns {
		if port != d.port || !slices.Contains(want, a) {
			ln.Close()
			delete(d.lns, a)
		}
	}
	d.port = port
	if d.lns == nil {
		d.lns = map[netip.Addr]*trackedListener{}
	}
	listen := d.listen
	if listen == nil {
		listen = net.Listen
	}
	for _, a := range want {
		if d.lns[a] != nil {
			continue
		}
		ln, err := listen("tcp", netip.AddrPortFrom(a, uint16(port)).String())
		if err != nil {
			log.Printf("cloud: TLS port %s: %v", netip.AddrPortFrom(a, uint16(port)), err)
			continue
		}
		tracked := &trackedListener{Listener: ln, conns: map[net.Conn]struct{}{}}
		d.lns[a] = tracked
		srv := &http.Server{Handler: d.Handler, ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(discard{}, "", 0)}
		go srv.Serve(tls.NewListener(tracked, d.config()))
	}
}

// trackedListener remembers its connections, since an upgraded WebSocket leaves the http.Server's own accounting and
// would outlive a closed listener.
type trackedListener struct {
	net.Listener
	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

func (l *trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		c.Close()
		return nil, net.ErrClosed
	}
	l.conns[c] = struct{}{}
	return &trackedConn{Conn: c, l: l}, nil
}

// Close stops accepting and ends every connection accepted.
func (l *trackedListener) Close() error {
	err := l.Listener.Close()
	l.mu.Lock()
	l.closed = true
	conns := l.conns
	l.conns = map[net.Conn]struct{}{}
	l.mu.Unlock()
	for c := range conns {
		c.Close()
	}
	return err
}

type trackedConn struct {
	net.Conn
	l *trackedListener
}

func (c *trackedConn) Close() error {
	c.l.mu.Lock()
	delete(c.l.conns, c.Conn)
	c.l.mu.Unlock()
	return c.Conn.Close()
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func (d *Direct) Bound() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	addrs := make([]netip.AddrPort, 0, len(d.lns))
	for a := range d.lns {
		addrs = append(addrs, netip.AddrPortFrom(a, uint16(d.port)))
	}
	slices.SortFunc(addrs, netip.AddrPort.Compare)
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = a.String()
	}
	return out
}

func (d *Direct) ReportAddrs() []string {
	d.Refresh()
	return d.Bound()
}

func (d *Direct) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for a, ln := range d.lns {
		ln.Close()
		delete(d.lns, a)
	}
}
