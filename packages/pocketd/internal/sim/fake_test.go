package sim

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"pocketd/internal/device"
)

// phone is a driver whose one device is in memory: it keeps what was done to it.
type phone struct {
	udid, platform string

	mu   sync.Mutex
	did  []string
	apps map[string]string
	// said is its log, and dead its crashes.
	said []device.Line
	// screen, when set, is what is on it, told what was done to it.
	screen func(did []string) []device.Element
	dead   []device.Crash
	// quit is an app that closed, whose crash report may be yet to come.
	quit string
	// blind is why its screen can't be read.
	blind error
	// before, when set, hears of each thing about to be done to it, and may hold it back or refuse it.
	before func(what string) error
}

func (p *phone) hears(before func(what string) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.before = before
}

func (p *phone) Quit(string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := p.quit
	p.quit = ""
	return v
}

func (p *phone) note(v string) error {
	p.mu.Lock()
	before := p.before
	p.mu.Unlock()
	if before != nil {
		if err := before(v); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did = append(p.did, v)
	return nil
}

func (p *phone) done() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.did, " | ")
}

func (p *phone) Owns(udid string) bool { return udid == p.udid }
func (p *phone) Setup(context.Context) device.Setup {
	return device.Setup{Platform: p.platform, Needs: []device.Need{{Key: "sdk", Found: device.Found("here")}}}
}
func (p *phone) Devices(context.Context) ([]device.Device, error) {
	return []device.Device{{UDID: p.udid, Name: "Phone " + p.udid, Platform: p.platform, Booted: true}}, nil
}
func (p *phone) Create(context.Context) (device.Device, error) {
	return device.Device{}, device.ErrUnsupported
}
func (p *phone) Start(context.Context, string) error { return p.note("start") }
func (p *phone) Stop(context.Context, string) error  { return p.note("stop") }
func (p *phone) Serve(w http.ResponseWriter, r *http.Request, _, what string) {
	w.Write([]byte(what + " of " + p.udid))
}
func (p *phone) App(context.Context, string, string) (*device.App, error) { return nil, nil }
func (p *phone) Activity(context.Context, string, int) *device.Activity   { return nil }
func (p *phone) Screenshot(_ context.Context, _, path string) error {
	return os.WriteFile(path, []byte("picture of "+p.udid), 0o644)
}
func (p *phone) Settings(context.Context, string) (map[string]any, error) {
	return map[string]any{"appearance": "light"}, nil
}
func (p *phone) Set(_ context.Context, _, k, v string) error { return p.note(k + "=" + v) }
func (p *phone) Elements(context.Context, string) ([]device.Element, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.blind != nil {
		return nil, p.blind
	}
	if p.screen != nil {
		return p.screen(slices.Clone(p.did)), nil
	}
	return []device.Element{
		{Role: "button", Label: "Sign in", Enabled: true, X: .25, Y: .5, W: .5, H: .1},
		{Role: "textfield", Label: "Email", Enabled: true, X: 0, Y: .2, W: 1, H: .1},
		{Role: "text", Label: "Below the screen", Enabled: true, X: 0, Y: 1.2, W: 1, H: .1},
	}, nil
}
func (p *phone) Act(_ context.Context, _ string, a device.Act) error {
	return p.note(strings.TrimSpace(strings.Join([]string{a.Kind, fmtPoint(a.X, a.Y), a.Text, a.Key}, " ")))
}
func (p *phone) Install(_ context.Context, _, path string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.apps = map[string]string{}
	err := filepath.WalkDir(path, func(at string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(at)
		rel, _ := filepath.Rel(filepath.Dir(path), at)
		p.apps[filepath.ToSlash(rel)] = string(b)
		return err
	})
	return "dev.zoes.demo", err
}
func (p *phone) Launch(_ context.Context, _, b string, fresh bool) error {
	if fresh {
		return p.note("restart " + b)
	}
	return p.note("launch " + b)
}
func (p *phone) OpenURL(_ context.Context, _, u string) error { return p.note("url " + u) }
func (p *phone) Erase(context.Context, string) error          { return p.note("erase") }

func (p *phone) Logs(ctx context.Context, _ string, q device.LogAsk, on func(device.Line)) error {
	p.mu.Lock()
	said := slices.Clone(p.said)
	p.mu.Unlock()
	for _, l := range said {
		if q.App == "" || l.App == q.App {
			on(l)
		}
	}
	if q.Follow {
		<-ctx.Done()
	}
	return nil
}
func (p *phone) Crashes(context.Context, string) ([]device.Crash, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.dead), nil
}
func (p *phone) dies(c device.Crash) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dead = slices.Insert(p.dead, 0, c)
}

// shows puts screen on it, which may be read already.
func (p *phone) shows(screen func(did []string) []device.Element) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.screen = screen
}

func fmtPoint(x, y float64) string {
	if x == 0 && y == 0 {
		return ""
	}
	return encode([]float64{round(x), round(y)})
}

// linked is a machine whose hosts are other Services, reached as a real one is: through Tunnel, on a conn.
type linked map[string]*Service

func (l linked) List() []Machine {
	var out []Machine
	for id := range l {
		out = append(out, Machine{ID: id, Name: "host " + id, Online: l[id] != nil})
	}
	slices.SortFunc(out, func(a, b Machine) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (l linked) Dial(_ context.Context, id string) (net.Conn, error) {
	far := l[id]
	if far == nil {
		return nil, errors.New("That machine is offline")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go func() {
		defer ln.Close()
		if c, err := ln.Accept(); err == nil {
			far.Tunnel(c)
		}
	}()
	return net.Dial("tcp", ln.Addr().String())
}

// two is a machine with an Android phone, linked to a Mac with an iPhone.
func two(t *testing.T) (here *Service, android, iphone *phone) {
	t.Helper()
	android, iphone = &phone{udid: "avd:pixel", platform: device.Android}, &phone{udid: udid, platform: device.IOS}
	here = With(t.TempDir(), android)
	here.Machines = linked{"mac": With(t.TempDir(), iphone), "off": nil}
	return here, android, iphone
}
