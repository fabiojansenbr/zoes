// Package sim shows phones to a page pocketd serves: this Mac's iOS Simulators, this machine's Android emulators, and
// those of every linked host. serve-sim (Expo, Apache-2.0) runs a helper per Simulator that captures its screen and
// takes input; internal/android speaks the same to the page for an emulator. The page reaches both through this handler,
// so a viewer needs only pocketd's port.
package sim

import (
	"cmp"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pocketd/internal/android"
	"pocketd/internal/device"
)

//go:embed page.html
var page []byte

// parts is the page's scripts and styles past the live screen itself, a pair for each of the inspector's panes.
//
//go:embed page
var parts embed.FS

const Prefix = "/sim/"

type Service struct {
	Dir string
	// Machines, set before serving, is the linked hosts whose devices the page shows too; nil shows only this machine's.
	Machines Machines

	token   string
	drivers []device.Driver

	mu    sync.Mutex
	holds map[string]*hold
	// away is the devices each agent here opened on other machines, to let go of when it closes.
	away map[string]map[awayDevice]bool
	// starts is the boots under way, so a second viewer waits for the first one's.
	starts map[string]*start
	// dials is the way to each host's devices, kept so a page's many requests share conns.
	dials map[string]*http.Transport

	desk *desk
}

func New(env func() []string, dir string) *Service {
	var drivers []device.Driver
	if runtime.GOOS == "darwin" {
		drivers = append(drivers, newMac(env, dir))
	}
	return With(dir, append(drivers, android.New(env, filepath.Join(dir, "android")))...)
}

func With(dir string, drivers ...device.Driver) *Service {
	b := make([]byte, 16)
	rand.Read(b)
	return &Service{Dir: dir, drivers: drivers, token: hex.EncodeToString(b), holds: map[string]*hold{}, away: map[string]map[awayDevice]bool{}, starts: map[string]*start{}, dials: map[string]*http.Transport{}, desk: newDesk()}
}

// Path is the page's path on pocketd's listener. The token in it is what lets a request through, since a WebView
// can't send hello.
func (s *Service) Path() string { return Prefix + s.token + "/" }

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, s.Path())
	if !ok {
		http.NotFound(w, r)
		return
	}
	if rest == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(page)
		return
	}
	if strings.HasPrefix(rest, "page/") && r.Method == http.MethodGet {
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, parts, rest)
		return
	}
	at, there := strings.CutPrefix(rest, "at/")
	host, route, _ := strings.Cut(at, "/")
	if !there {
		route = rest
	}
	// An agent's calls come from pocketd, which asks the user before one that can't be undone. The page's address
	// opens none of them, here or on a host.
	if strings.HasPrefix(route, agentRoute) {
		http.NotFound(w, r)
		return
	}
	if there {
		s.remote(w, r, host, route)
		return
	}
	if rest == "api/machines" && r.Method == http.MethodGet {
		reply(w, http.StatusOK, s.machines())
		return
	}
	if s.deskRoute(w, r, rest) {
		return
	}
	s.route(w, r, rest)
}

// agentRoute is where an agent's calls come in: from this pocketd, or from another of its owner's through Tunnel.
const agentRoute = "api/agent/"

// route answers for this machine's own devices.
func (s *Service) route(w http.ResponseWriter, r *http.Request, route string) {
	if helper, ok := strings.CutPrefix(route, "helper/"); ok {
		udid, what, _ := strings.Cut(helper, "/")
		s.stream(w, r, udid, what)
		return
	}
	if route == "appstate" {
		s.stream(w, r, r.URL.Query().Get("device"), "appstate")
		return
	}
	if verb, ok := strings.CutPrefix(route, agentRoute); ok && r.Method == http.MethodPost {
		s.agent(w, r, verb)
		return
	}
	s.api(w, r, route)
}

func (s *Service) driver(udid string) device.Driver {
	for _, d := range s.drivers {
		if d.Owns(udid) {
			return d
		}
	}
	return nil
}

func (s *Service) stream(w http.ResponseWriter, r *http.Request, udid, what string) {
	d := s.driver(udid)
	if d == nil {
		reply(w, http.StatusNotFound, errNotADevice)
		return
	}
	if what == "frames" {
		s.frames(w, r, d, udid)
		return
	}
	d.Serve(w, r, udid, what)
}

var errNotADevice = errors.New("Not a device")

// maxBody bounds a request that isn't an app to install.
const maxBody = 64 << 10

func (s *Service) api(w http.ResponseWriter, r *http.Request, route string) {
	q := r.URL.Query()
	var body struct {
		UDID, Option, Value, Platform string
		Act                           device.Act
	}
	if r.Method == http.MethodPost {
		json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body)
	}
	ctx := r.Context()
	switch r.Method + " " + route {
	case "GET api/setup":
		reply(w, http.StatusOK, s.setup(ctx))
		return
	case "GET api/devices":
		answer(w)(s.devices(ctx))
		return
	case "POST api/create":
		answer(w)(s.create(ctx, body.Platform))
		return
	case "GET api/file":
		s.file(w, r, q.Get("path"))
		return
	}
	udid := cmp.Or(body.UDID, q.Get("udid"))
	d := s.driver(udid)
	if d == nil {
		if !slices.Contains(deviceRoutes, r.Method+" "+route) {
			http.NotFound(w, r)
			return
		}
		reply(w, http.StatusBadRequest, errNotADevice)
		return
	}
	ok := map[string]bool{"ok": true}
	// What the page does to the device is the user's doing. Its agent is told once it is done, not only when the page
	// says so beforehand: a screen the agent read while it was on its way is old by then.
	switch r.Method + " " + route {
	case "POST api/start":
		st := s.start(d, udid)
		select {
		case <-st.done:
			answer(w)(ok, st.err)
		case <-ctx.Done():
		}
	case "POST api/stop":
		answer(w)(ok, s.stop(ctx, d, udid))
	case "GET api/app":
		answer(w)(d.App(ctx, udid, q.Get("bundle")))
	case "GET api/activity":
		pid, _ := strconv.Atoi(q.Get("pid"))
		reply(w, http.StatusOK, d.Activity(ctx, udid, pid))
	case "POST api/screenshot":
		answer(w)(s.screenshot(ctx, d, udid))
	case "GET api/elements":
		answer(w)(d.Elements(ctx, udid))
	case "GET api/logs":
		s.logs(w, r, d, udid, q.Get("app"))
	case "GET api/crashes":
		feed(w, r, crashEvery, func() ([]device.Crash, <-chan struct{}) {
			all, _ := d.Crashes(ctx, udid)
			return all[:min(len(all), 20)], nil
		})
	case "GET api/ui":
		answer(w)(d.Settings(ctx, udid))
	case "POST api/ui":
		if !option.MatchString(body.Option) || !option.MatchString(body.Value) {
			reply(w, http.StatusBadRequest, errors.New("Not a setting"))
			return
		}
		answer(w)(ok, d.Set(ctx, udid, body.Option, body.Value))
	case "POST api/type":
		if body.Value == "" {
			reply(w, http.StatusBadRequest, errors.New("Nothing to type"))
			return
		}
		err := d.Act(ctx, udid, device.Act{Kind: "type", Text: body.Value})
		s.stepIn(udid, "touch")
		answer(w)(ok, err)
	case "POST api/act":
		err := d.Act(ctx, udid, body.Act)
		s.stepIn(udid, "touch")
		answer(w)(ok, err)
	case "POST api/launch":
		err := d.Launch(ctx, udid, body.Value, true)
		s.stepIn(udid, "touch")
		answer(w)(ok, err)
	case "GET api/watch":
		s.watch(w, r, udid)
	case "POST api/hold":
		s.stepIn(udid, body.Value)
		reply(w, http.StatusOK, ok)
	default:
		http.NotFound(w, r)
	}
}

// deviceRoutes are the routes that are about one device.
var deviceRoutes = []string{"POST api/start", "POST api/stop", "GET api/app", "GET api/activity", "POST api/screenshot", "GET api/elements", "GET api/logs", "GET api/crashes", "GET api/ui", "POST api/ui", "POST api/type", "POST api/act", "POST api/launch", "GET api/watch", "POST api/hold"}

// A word, never a flag: it goes on serve-sim's command line.
var option = regexp.MustCompile(`^[a-z][a-z-]{0,39}$`)

func reply(w http.ResponseWriter, code int, v any) {
	if err, ok := v.(error); ok {
		v = map[string]string{"error": err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// answer replies with a call's result, or why it failed.
func answer(w http.ResponseWriter) func(v any, err error) {
	return func(v any, err error) {
		if err != nil {
			reply(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusOK, v)
	}
}

type start struct {
	done chan struct{}
	err  error
}

// start boots udid for whoever waits, and goes on when they leave: a boot cut short is only slower the next time.
func (s *Service) start(d device.Driver, udid string) *start {
	st, _ := s.begin(udid, d.Start)
	return st
}

// stop turns udid off. One that is coming on is stopped as far as it came, which ends its start, and again once the
// start is over: a start that had nothing to stop yet would bring the device on after.
func (s *Service) stop(ctx context.Context, d device.Driver, udid string) error {
	s.mu.Lock()
	st := s.starts[udid]
	s.mu.Unlock()
	if st == nil {
		return d.Stop(ctx, udid)
	}
	_ = d.Stop(ctx, udid)
	select {
	case <-st.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	return d.Stop(ctx, udid)
}

// begin runs boot on udid, or finds the one already running, which fresh says.
func (s *Service) begin(udid string, boot func(context.Context, string) error) (st *start, fresh bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.starts[udid]; st != nil {
		return st, false
	}
	st = &start{done: make(chan struct{})}
	s.starts[udid] = st
	go func() {
		st.err = boot(context.Background(), udid)
		s.mu.Lock()
		delete(s.starts, udid)
		s.mu.Unlock()
		close(st.done)
	}()
	return st, true
}

// setup is each platform's.
func (s *Service) setup(ctx context.Context) []device.Setup {
	out := make([]device.Setup, len(s.drivers))
	var wg sync.WaitGroup
	for i, d := range s.drivers {
		wg.Go(func() { out[i] = d.Setup(ctx) })
	}
	wg.Wait()
	return out
}

// devices is every platform's, the running ones first. A platform that isn't set up has none, which setup explains.
func (s *Service) devices(ctx context.Context) ([]device.Device, error) {
	lists := make([][]device.Device, len(s.drivers))
	errs := make([]error, len(s.drivers))
	var wg sync.WaitGroup
	for i, d := range s.drivers {
		wg.Go(func() { lists[i], errs[i] = d.Devices(ctx) })
	}
	wg.Wait()
	out := slices.Concat(lists...)
	if out == nil {
		out = []device.Device{}
	}
	slices.SortStableFunc(out, func(a, b device.Device) int {
		if a.Booted == b.Booted {
			return 0
		}
		if a.Booted {
			return -1
		}
		return 1
	})
	if len(out) == 0 && len(s.drivers) == 1 {
		return out, errs[0]
	}
	return out, nil
}

func (s *Service) create(ctx context.Context, platform string) (device.Device, error) {
	for _, d := range s.drivers {
		if st := d.Setup(ctx); st.Platform == platform && st.Creates {
			return d.Create(ctx)
		}
	}
	return device.Device{}, device.ErrUnsupported
}

type Shot struct {
	Path string `json:"path"`
	URL  string `json:"url"`
}

func (s *Service) screenshot(ctx context.Context, d device.Driver, udid string) (*Shot, error) {
	path, err := s.newShot()
	if err != nil {
		return nil, err
	}
	if err := d.Screenshot(ctx, udid, path); err != nil {
		os.Remove(path)
		return nil, err
	}
	return shotAt(path), nil
}

// shotAt is the picture at path as the page asks for it. A path may hold what means something else in a URL.
func shotAt(path string) *Shot {
	return &Shot{Path: path, URL: "api/file?path=" + url.QueryEscape(path)}
}

// newShot makes the file of a new picture, empty, so that two taken at once aren't one.
func (s *Service) newShot() (string, error) {
	if err := os.MkdirAll(s.shots(), 0o755); err != nil {
		return "", err
	}
	for {
		path := filepath.Join(s.shots(), fmt.Sprintf("device-%d.png", time.Now().UnixNano()/1e5))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return path, f.Close()
	}
}

// file serves the PNGs the page shows: an app's icon in a simulator, or a screenshot.
func (s *Service) file(w http.ResponseWriter, r *http.Request, path string) {
	path = filepath.Clean(path)
	home, _ := os.UserHomeDir()
	within := func(dir string) bool { return strings.HasPrefix(path, dir+string(filepath.Separator)) }
	if filepath.Ext(path) != ".png" || !within(s.shots()) && !within(filepath.Join(home, "Library/Developer/CoreSimulator/Devices")) && !within("/Library/Developer/CoreSimulator/Volumes") {
		reply(w, http.StatusForbidden, errors.New("Not a simulator image"))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, path)
}

func (s *Service) shots() string { return filepath.Join(s.Dir, "shots") }
