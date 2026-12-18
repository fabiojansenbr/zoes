package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"pocketd/internal/device"
	"pocketd/internal/terminal"
)

// serveSim is pinned: the page speaks its helper's wire format.
const serveSim = "serve-sim@0.1.49"

// run runs name from the login shell's PATH; launchd gives pocketd a bare one.
func (m *mac) run(ctx context.Context, limit time.Duration, name string, args ...string) ([]byte, error) {
	env := m.env()
	bin, err := terminal.LookPath(name, env)
	if err != nil {
		return nil, fmt.Errorf("%s isn't installed", name)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("The Mac didn't finish in %s: it may be busy. Try again in a moment", spell(limit))
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n")
		if last := lines[len(lines)-1]; last != "" {
			return nil, errors.New(last)
		}
	}
	return out, err
}

func spell(d time.Duration) string {
	if d < 2*time.Minute {
		return fmt.Sprintf("%.0f seconds", d.Seconds())
	}
	return fmt.Sprintf("%.0f minutes", d.Minutes())
}

// mac is the device.Driver of this Mac's iOS Simulators.
type mac struct {
	// env is the login shell's environment, read on each call so a tool installed since is found.
	env func() []string
	dir string

	// install keeps two first opens from running npm at once.
	install sync.Mutex
	mu      sync.Mutex
	helpers map[string]int
	// reports is the crash reports already read, by path.
	reports map[string]report
	// opened is the app last launched on each simulator, until it is gone.
	opened map[string]opened
}

type opened struct {
	app string
	pid int
}

func newMac(env func() []string, dir string) *mac {
	return &mac{env: env, dir: dir, helpers: map[string]int{}, reports: map[string]report{}, opened: map[string]opened{}}
}

var udidPattern = regexp.MustCompile(`^[0-9A-Fa-f-]{36}$`)

func (m *mac) Owns(udid string) bool { return udidPattern.MatchString(udid) }

func (m *mac) Setup(ctx context.Context) device.Setup {
	xcode := device.Need{Key: "xcode", Name: "Xcode", Why: "Install it from the App Store on this Mac", Act: "appstore"}
	runtime := device.Need{Key: "runtime", Name: "iOS Simulator", Why: "The iOS platform for Xcode", Cmd: "xcodebuild -downloadPlatform iOS", After: "xcode"}
	node := device.Need{Key: "node", Name: "Node.js", Why: "Streams the simulator to Zoes", Cmd: "brew install node"}
	if b, err := m.run(ctx, 15*time.Second, "xcodebuild", "-version"); err == nil {
		xcode.Found = device.Found(strings.SplitN(string(b), "\n", 2)[0])
	}
	if b, err := m.run(ctx, 15*time.Second, "xcrun", "simctl", "list", "runtimes", "-j"); err == nil {
		runtime.Found = device.Found(latestRuntime(b))
	}
	if b, err := m.run(ctx, 15*time.Second, "node", "--version"); err == nil {
		node.Found = device.Found(nodeVersion(strings.TrimSpace(string(b))))
	}
	return device.Setup{Platform: device.IOS, Needs: []device.Need{xcode, runtime, node}}
}

func latestRuntime(list []byte) string {
	var v struct {
		Runtimes []struct {
			Platform    string `json:"platform"`
			Version     string `json:"version"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"runtimes"`
	}
	json.Unmarshal(list, &v)
	last := ""
	for _, r := range v.Runtimes {
		if r.Platform == "iOS" && r.IsAvailable {
			last = "iOS " + r.Version
		}
	}
	return last
}

// nodeVersion names a Node new enough for serve-sim, which needs 20 or later; "" for an older one.
func nodeVersion(v string) string {
	major, _ := strconv.Atoi(strings.SplitN(strings.TrimPrefix(v, "v"), ".", 2)[0])
	if major < 20 {
		return ""
	}
	return "Node.js " + v
}

var iosRuntime = regexp.MustCompile(`SimRuntime\.iOS-(\d+)-(\d+)`)

func (m *mac) Devices(ctx context.Context) ([]device.Device, error) {
	b, err := m.run(ctx, 30*time.Second, "xcrun", "simctl", "list", "devices", "available", "-j")
	if err != nil {
		return nil, err
	}
	return parseDevices(b)
}

func parseDevices(list []byte) ([]device.Device, error) {
	var v struct {
		Devices map[string][]struct {
			UDID  string `json:"udid"`
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(list, &v); err != nil {
		return nil, err
	}
	out := []device.Device{}
	for runtime, list := range v.Devices {
		m := iosRuntime.FindStringSubmatch(runtime)
		if m == nil {
			continue
		}
		for _, d := range list {
			out = append(out, device.Device{UDID: d.UDID, Name: d.Name, Platform: device.IOS, OS: "iOS " + m[1] + "." + m[2], Booted: d.State == "Booted"})
		}
	}
	slices.SortFunc(out, func(a, b device.Device) int {
		if a.Booted != b.Booted {
			if a.Booted {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (m *mac) bin(ctx context.Context) (string, error) {
	m.install.Lock()
	defer m.install.Unlock()
	bin := filepath.Join(m.dir, "node_modules", "serve-sim", "dist", "serve-sim.js")
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return "", err
	}
	if _, err := m.run(ctx, 5*time.Minute, "npm", "install", "--prefix", m.dir, "--no-audit", "--no-fund", "--loglevel=error", serveSim); err != nil {
		return "", fmt.Errorf("Couldn't install serve-sim: %w", err)
	}
	return bin, nil
}

// Create is refused: Xcode makes Simulators, with a choice of kinds that is its own.
func (m *mac) Create(context.Context) (device.Device, error) {
	return device.Device{}, errors.New("Add one in Xcode › Window › Devices and Simulators")
}

// Start boots udid if it isn't, and starts its helper or finds the one running; the page's streams go through its port.
// A simulator's first start indexes and compiles for minutes, at full load, and slows down all that starts beside it.
const bootWait, streamWait = 10 * time.Minute, 5 * time.Minute

func (m *mac) Start(ctx context.Context, udid string) error {
	bin, err := m.bin(ctx)
	if err != nil {
		return err
	}
	devices, err := m.Devices(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(devices, func(d device.Device) bool { return d.UDID == udid })
	if i < 0 {
		return errors.New("This simulator is gone")
	}
	// One already booted may still be starting up, as when the Simulator app was opened a moment ago.
	if _, err := m.run(ctx, bootWait, "xcrun", "simctl", "bootstatus", udid, "-b"); err != nil {
		return err
	}
	// serve-sim may first answer with a helper that has since died, and drops it from its list on the way.
	for range 2 {
		port, err := m.detach(ctx, bin, udid)
		if err != nil {
			return err
		}
		if alive(ctx, port) {
			m.mu.Lock()
			m.helpers[udid] = port
			m.mu.Unlock()
			return nil
		}
	}
	return errors.New("The stream didn't start")
}

func (m *mac) detach(ctx context.Context, bin, udid string) (int, error) {
	out, err := m.run(ctx, streamWait, "node", bin, "--detach", "--quiet", udid)
	if err != nil {
		return 0, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var started struct{ Port int }
	if json.Unmarshal([]byte(lines[len(lines)-1]), &started) != nil || started.Port == 0 {
		return 0, errors.New("The stream didn't start")
	}
	return started.Port, nil
}

func alive(ctx context.Context, port int) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api", port), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

func (m *mac) App(ctx context.Context, udid, bundle string) (*device.App, error) {
	list, err := m.run(ctx, 30*time.Second, "xcrun", "simctl", "listapps", udid)
	if err != nil {
		return nil, err
	}
	b, err := plistJSON(ctx, list)
	if err != nil {
		return nil, err
	}
	var apps map[string]struct {
		Path        string `json:"Path"`
		DisplayName string `json:"CFBundleDisplayName"`
		Name        string `json:"CFBundleName"`
		Version     string `json:"CFBundleShortVersionString"`
	}
	if err := json.Unmarshal(b, &apps); err != nil {
		return nil, err
	}
	a, ok := apps[bundle]
	if !ok {
		return nil, nil
	}
	out := &device.App{BundleID: bundle, Name: firstOf(a.DisplayName, a.Name, bundle)}
	if a.Version != "" {
		out.Version = &a.Version
	}
	if icon := appIcon(a.Path); icon != "" {
		url := "api/file?path=" + icon
		out.Icon = &url
	}
	return out, nil
}

func plistJSON(ctx context.Context, plist []byte) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", "-")
	cmd.Stdin = strings.NewReader(string(plist))
	return cmd.Output()
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func appIcon(bundle string) string {
	names, _ := filepath.Glob(filepath.Join(bundle, "AppIcon*.png"))
	names = slices.DeleteFunc(names, func(n string) bool { return strings.Contains(n, "~ipad") })
	scale := func(n string) int {
		if m := regexp.MustCompile(`@(\d)x`).FindStringSubmatch(n); m != nil {
			v, _ := strconv.Atoi(m[1])
			return v
		}
		return 1
	}
	slices.SortFunc(names, func(a, b string) int { return scale(b) - scale(a) })
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// Activity reads the process itself: a Simulator's apps are the Mac's own.
func (m *mac) Activity(ctx context.Context, _ string, pid int) *device.Activity {
	if pid <= 0 {
		return nil
	}
	out, err := exec.CommandContext(ctx, "/bin/ps", "-o", "%cpu=,rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		return nil
	}
	cpu, _ := strconv.ParseFloat(f[0], 64)
	rss, _ := strconv.Atoi(f[1])
	return &device.Activity{CPU: cpu, MemMB: rss / 1024}
}

func (m *mac) Screenshot(ctx context.Context, udid, path string) error {
	if _, err := m.run(ctx, 30*time.Second, "xcrun", "simctl", "io", udid, "screenshot", path); err != nil {
		return err
	}
	turn := upright
	if port, ok := m.port(udid); ok {
		turn = heldWithin(ctx, heldWait, port, udid)
	}
	if turn == upright {
		return nil
	}
	by := "90"
	if turn == landscapeRight {
		by = "270"
	}
	_, err := m.run(ctx, 30*time.Second, "sips", "-r", by, path)
	return err
}

// turn is how a simulator is held. On its side it still streams, is captured and takes touches as if upright; everything
// Zoes says of its screen is as it is seen.
type turn int

const (
	upright turn = iota
	landscapeLeft
	landscapeRight
)

// held asks the helper how a simulator is held; one that doesn't say is upright.
func held(ctx context.Context, port int, udid string) turn {
	b, err := fetch(ctx, fmt.Sprintf("http://127.0.0.1:%d/helper/%s/config", port, udid))
	var v struct{ Orientation string }
	if err != nil || json.Unmarshal(b, &v) != nil {
		return upright
	}
	switch v.Orientation {
	case "landscape_left":
		return landscapeLeft
	case "landscape_right":
		return landscapeRight
	}
	return upright
}

// heldWait is how long a picture already taken waits to hear how its simulator is held.
const heldWait = 10 * time.Second

// heldWithin is held for a caller with no limit of its own: a helper that took the question and never answers would
// keep it for good.
func heldWithin(ctx context.Context, limit time.Duration, port int, udid string) turn {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return held(ctx, port, udid)
}

// toPanel takes a point of the screen as seen to the same point of the upright panel.
func (t turn) toPanel(x, y float64) (float64, float64) {
	switch t {
	case landscapeLeft:
		return y, 1 - x
	case landscapeRight:
		return 1 - y, x
	}
	return x, y
}

// fromPanel is toPanel's way back.
func (t turn) fromPanel(x, y float64) (float64, float64) {
	switch t {
	case landscapeLeft:
		return 1 - y, x
	case landscapeRight:
		return y, 1 - x
	}
	return x, y
}

func (m *mac) Settings(ctx context.Context, udid string) (map[string]any, error) {
	bin, err := m.bin(ctx)
	if err != nil {
		return nil, err
	}
	b, err := m.run(ctx, 30*time.Second, "node", bin, "ui", "status", "--json", "-d", udid)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	return out, json.Unmarshal(b, &out)
}

func (m *mac) Set(ctx context.Context, udid, option, value string) error {
	bin, err := m.bin(ctx)
	if err != nil {
		return err
	}
	_, err = m.run(ctx, 30*time.Second, "node", bin, "ui", option, value, "-d", udid)
	return err
}

func (m *mac) Stop(ctx context.Context, udid string) error {
	m.mu.Lock()
	_, helped := m.helpers[udid]
	delete(m.helpers, udid)
	m.mu.Unlock()
	if helped {
		if bin, err := m.bin(ctx); err == nil {
			m.run(ctx, 15*time.Second, "node", bin, "--kill", udid)
		}
	}
	_, err := m.run(ctx, time.Minute, "xcrun", "simctl", "shutdown", udid)
	if err != nil && strings.Contains(err.Error(), "current state: Shutdown") {
		return nil
	}
	return err
}

func (m *mac) Erase(ctx context.Context, udid string) error {
	if err := m.Stop(ctx, udid); err != nil {
		return err
	}
	if _, err := m.run(ctx, time.Minute, "xcrun", "simctl", "erase", udid); err != nil {
		return err
	}
	return m.Start(ctx, udid)
}

func (m *mac) Install(ctx context.Context, udid, path string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".app") {
		return "", errors.New("A Simulator installs a .app built for the Simulator")
	}
	plist, err := os.ReadFile(filepath.Join(path, "Info.plist"))
	if err != nil {
		return "", errors.New("That .app has no Info.plist")
	}
	b, err := plistJSON(ctx, plist)
	if err != nil {
		return "", errors.New("Couldn't read the app's Info.plist")
	}
	var info struct {
		ID string `json:"CFBundleIdentifier"`
	}
	json.Unmarshal(b, &info)
	if _, err := m.run(ctx, 3*time.Minute, "xcrun", "simctl", "install", udid, path); err != nil {
		return "", fmt.Errorf("Couldn't install it: %w", err)
	}
	return info.ID, nil
}

var bundlePattern = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,254}$`)

func (m *mac) Launch(ctx context.Context, udid, bundle string, fresh bool) error {
	if !bundlePattern.MatchString(bundle) {
		return errors.New("Not an app's id")
	}
	args := []string{"simctl", "launch"}
	if fresh {
		args = append(args, "--terminate-running-process")
	}
	out, err := m.run(ctx, time.Minute, "xcrun", append(args, udid, bundle)...)
	if err != nil {
		return err
	}
	// It answers with the app's id and its process, which runs on the Mac like any other.
	if _, v, ok := strings.Cut(string(out), ": "); ok {
		if pid, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			m.mu.Lock()
			m.opened[udid] = opened{bundle, pid}
			m.mu.Unlock()
		}
	}
	return nil
}

// Quit is the app last launched on udid if it isn't running any more, told once.
func (m *mac) Quit(udid string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.opened[udid]
	if !ok {
		return ""
	}
	if p, err := os.FindProcess(o.pid); err == nil && p.Signal(syscall.Signal(0)) == nil {
		return ""
	}
	delete(m.opened, udid)
	return o.app
}

func (m *mac) OpenURL(ctx context.Context, udid, url string) error {
	_, err := m.run(ctx, time.Minute, "xcrun", "simctl", "openurl", udid, url)
	return err
}

func (m *mac) port(udid string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	port, ok := m.helpers[udid]
	return port, ok
}

// Serve hands a stream, the input socket or the app feed to udid's helper. The helper refuses a socket whose Origin
// isn't its own host, so the request goes as if made to it directly.
func (m *mac) Serve(w http.ResponseWriter, r *http.Request, udid, what string) {
	port, ok := m.port(udid)
	if !ok {
		reply(w, http.StatusNotFound, errors.New("This simulator isn't started"))
		return
	}
	to := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(to)
			pr.Out.URL.RawPath = ""
			if what == "appstate" {
				pr.Out.URL.Path, pr.Out.URL.RawQuery = "/appstate", url.Values{"device": {udid}}.Encode()
			} else {
				pr.Out.URL.Path = "/helper/" + udid + "/" + what
			}
			pr.Out.Header.Del("Origin")
		},
		// A stream is written as frames come; buffering would hold them.
		FlushInterval: -1,
	}
	p.ServeHTTP(w, r)
}

// axWait is how long a simulator that can't say what is on its screen, as one still settling can't, is asked again.
const axWait = 8 * time.Second

// drawWait is how long a screen with nothing on it is asked again: then it is taken to have nothing.
const drawWait = 2500 * time.Millisecond

// Elements asks the helper for the screen as it is now. Its /ax feed starts with the last screen it read, which may be gone.
func (m *mac) Elements(ctx context.Context, udid string) ([]device.Element, error) {
	port, ok := m.port(udid)
	if !ok {
		return nil, errors.New("This simulator isn't started")
	}
	ctx, cancel := context.WithTimeout(ctx, axWait)
	defer cancel()
	for began := time.Now(); ; {
		if b, err := fetch(ctx, fmt.Sprintf("http://127.0.0.1:%d/helper/%s/ax", port, udid)); err == nil {
			els, err := parseAX(b, held(ctx, port, udid))
			// An app that just started shows nothing until it draws.
			if err != nil || len(els) > 0 || time.Since(began) > drawWait {
				return els, err
			}
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("The simulator's screen can't be read now. Take a screenshot instead")
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func fetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 8<<20))
}

// axNode is one thing on the screen, as the helper's accessibility bridge names it. The root is the app itself.
type axNode struct {
	ID       string `json:"AXUniqueId"`
	Label    string `json:"AXLabel"`
	Value    string `json:"AXValue"`
	Role     string `json:"role_description"`
	Enabled  bool
	Frame    struct{ X, Y, Width, Height float64 }
	Children []axNode
}

// parseAX places each element on the screen as seen. An app names its frames the way it is turned, which isn't how the
// device is held where the app only runs one way.
func parseAX(b []byte, seen turn) ([]device.Element, error) {
	var roots []axNode
	if err := json.Unmarshal(b, &roots); err != nil {
		return nil, err
	}
	out := []device.Element{}
	if len(roots) == 0 || roots[0].Frame.Width <= 0 || roots[0].Frame.Height <= 0 {
		return out, nil
	}
	screen := roots[0].Frame
	app := upright
	if screen.Width > screen.Height {
		app = landscapeLeft
		if seen != upright {
			app = seen
		}
	}
	place := func(x, y float64) (float64, float64) { return seen.fromPanel(app.toPanel(x, y)) }
	if app == seen {
		place = func(x, y float64) (float64, float64) { return x, y }
	}
	// The app itself is told apart by where it is in the tree: a button may fill the screen as it does.
	var visit func(n axNode, root bool)
	visit = func(n axNode, root bool) {
		f, label := n.Frame, strings.TrimSpace(n.Label)
		if (label != "" || n.Value != "" || n.ID != "") && f.Width > 0 && f.Height > 0 && !(root && f == screen) {
			left, top := (f.X-screen.X)/screen.Width, (f.Y-screen.Y)/screen.Height
			w, h := f.Width/screen.Width, f.Height/screen.Height
			x, y := place(left, top)
			x2, y2 := place(left+w, top+h)
			if (app == upright) != (seen == upright) {
				w, h = h, w
			}
			out = append(out, device.Element{ID: n.ID, Role: strings.ToLower(n.Role), Label: label, Value: n.Value, Enabled: n.Enabled,
				X: min(x, x2), Y: min(y, y2), W: w, H: h})
		}
		for _, c := range n.Children {
			visit(c, false)
		}
	}
	for _, n := range roots {
		visit(n, true)
	}
	return out, nil
}
