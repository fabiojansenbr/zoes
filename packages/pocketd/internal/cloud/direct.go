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

// Direct serves Handler over TLS 1.3 on Port, on each of Addrs, while this machine is signed in to Zoes Cloud. The
// certificate is self-signed with the machine key, so a device that pins the key the api lists knows it reached
// this machine. Handler checks who may come in.
type Direct struct {
	Store   *Store
	Handler http.Handler
	// Addrs are the tailnet and LAN addresses to bind. Port and Enabled are read at every Refresh, so a setting
	// takes hold within directRecheck. A nil Enabled is always on.
	Addrs   func() []netip.Addr
	Port    func() int
	Enabled func() bool

	mu     sync.Mutex
	listen func(network, addr string) (net.Listener, error)
	port   int
	lns    map[netip.Addr]net.Listener
	conf   *tls.Config
	closed bool
}

func (d *Direct) config() *tls.Config {
	if d.conf == nil {
		var once sync.Once
		var cert tls.Certificate
		var err error
		d.conf = &tls.Config{
			MinVersion: tls.VersionTLS13,
			// A WebSocket upgrade needs the HTTP/1.1 conn, so h2 stays off.
			NextProtos: []string{"http/1.1"},
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				once.Do(func() { cert, err = d.Store.Certificate() })
				return &cert, err
			},
		}
	}
	return d.conf
}

// Run keeps the listeners in step with the machine's addresses and sign-in until stop closes.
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
	var want []netip.Addr
	port := d.Port()
	row, err := d.Store.Get()
	if err == nil && row.SignedIn() && port > 0 && (d.Enabled == nil || d.Enabled()) {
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
		d.lns = map[netip.Addr]net.Listener{}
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
		d.lns[a] = ln
		srv := &http.Server{Handler: d.Handler, ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(discard{}, "", 0)}
		go srv.Serve(tls.NewListener(ln, d.config()))
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// Bound is the address and port of every listener that is up, sorted: what to tell the api.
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

// ReportAddrs binds what is due, then names what is bound.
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
