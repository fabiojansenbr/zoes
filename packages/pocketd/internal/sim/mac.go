package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pocketd/internal/terminal"
)

// serveSim is pinned: the page speaks its helper's wire format.
const serveSim = "serve-sim@0.1.49"

// run runs name from the login shell's PATH; launchd gives pocketd a bare one.
func (s *Service) run(ctx context.Context, limit time.Duration, name string, args ...string) ([]byte, error) {
	env := s.Env()
	bin, err := terminal.LookPath(name, env)
	if err != nil {
		return nil, fmt.Errorf("%s isn't installed", name)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n")
		if last := lines[len(lines)-1]; last != "" {
			return nil, errors.New(last)
		}
	}
	return out, err
}

// Setup is what the Simulator needs on this Mac: each is what was found, or nil when missing.
type Setup struct {
	Xcode   *string `json:"xcode"`
	Runtime *string `json:"runtime"`
	Node    *string `json:"node"`
}

func (s *Service) setup(ctx context.Context) Setup {
	found := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	var out Setup
	if b, err := s.run(ctx, 15*time.Second, "xcodebuild", "-version"); err == nil {
		out.Xcode = found(strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]))
	}
	if b, err := s.run(ctx, 15*time.Second, "xcrun", "simctl", "list", "runtimes", "-j"); err == nil {
		out.Runtime = found(latestRuntime(b))
	}
	if b, err := s.run(ctx, 15*time.Second, "node", "--version"); err == nil {
		out.Node = found(nodeVersion(strings.TrimSpace(string(b))))
	}
	return out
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

type Device struct {
	UDID   string `json:"udid"`
	Name   string `json:"name"`
	OS     string `json:"os"`
	Booted bool   `json:"booted"`
}

var iosRuntime = regexp.MustCompile(`SimRuntime\.iOS-(\d+)-(\d+)`)

func (s *Service) devices(ctx context.Context) ([]Device, error) {
	b, err := s.run(ctx, 30*time.Second, "xcrun", "simctl", "list", "devices", "available", "-j")
	if err != nil {
		return nil, err
	}
	return parseDevices(b)
}

func parseDevices(list []byte) ([]Device, error) {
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
	out := []Device{}
	for runtime, list := range v.Devices {
		m := iosRuntime.FindStringSubmatch(runtime)
		if m == nil {
			continue
		}
		for _, d := range list {
			out = append(out, Device{UDID: d.UDID, Name: d.Name, OS: "iOS " + m[1] + "." + m[2], Booted: d.State == "Booted"})
		}
	}
	slices.SortFunc(out, func(a, b Device) int {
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

func (s *Service) bin(ctx context.Context) (string, error) {
	s.install.Lock()
	defer s.install.Unlock()
	bin := filepath.Join(s.Dir, "node_modules", "serve-sim", "dist", "serve-sim.js")
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	if _, err := s.run(ctx, 5*time.Minute, "npm", "install", "--prefix", s.Dir, "--no-audit", "--no-fund", "--loglevel=error", serveSim); err != nil {
		return "", fmt.Errorf("Couldn't install serve-sim: %w", err)
	}
	return bin, nil
}

// start boots udid if it isn't, and starts its helper or finds the one running; the port is what the page's streams
// go through.
func (s *Service) start(ctx context.Context, udid string) (int, error) {
	bin, err := s.bin(ctx)
	if err != nil {
		return 0, err
	}
	devices, err := s.devices(ctx)
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(devices, func(d Device) bool { return d.UDID == udid })
	if i < 0 {
		return 0, errors.New("This simulator is gone")
	}
	if !devices[i].Booted {
		if _, err := s.run(ctx, 2*time.Minute, "xcrun", "simctl", "bootstatus", udid, "-b"); err != nil {
			return 0, err
		}
	}
	// serve-sim may first answer with a helper that has since died, and drops it from its list on the way.
	for range 2 {
		port, err := s.detach(ctx, bin, udid)
		if err != nil {
			return 0, err
		}
		if alive(ctx, port) {
			s.mu.Lock()
			s.helpers[udid] = port
			s.mu.Unlock()
			return port, nil
		}
	}
	return 0, errors.New("The stream didn't start")
}

func (s *Service) detach(ctx context.Context, bin, udid string) (int, error) {
	out, err := s.run(ctx, 90*time.Second, "node", bin, "--detach", "--quiet", udid)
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

type App struct {
	BundleID string  `json:"bundleId"`
	Name     string  `json:"name"`
	Version  *string `json:"version"`
	Icon     *string `json:"icon"`
}

func (s *Service) app(ctx context.Context, udid, bundle string) (*App, error) {
	list, err := s.run(ctx, 30*time.Second, "xcrun", "simctl", "listapps", udid)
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
	out := &App{BundleID: bundle, Name: firstOf(a.DisplayName, a.Name, bundle)}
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

type Activity struct {
	CPU   float64 `json:"cpu"`
	MemMB int     `json:"memMB"`
}

func activity(ctx context.Context, pid int) *Activity {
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
	return &Activity{CPU: cpu, MemMB: rss / 1024}
}

type Shot struct {
	Path string `json:"path"`
	URL  string `json:"url"`
}

func (s *Service) screenshot(ctx context.Context, udid string) (*Shot, error) {
	if err := os.MkdirAll(s.shots(), 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(s.shots(), fmt.Sprintf("simulator-%d.png", time.Now().UnixMilli()))
	if _, err := s.run(ctx, 30*time.Second, "xcrun", "simctl", "io", udid, "screenshot", path); err != nil {
		return nil, err
	}
	return &Shot{Path: path, URL: "api/file?path=" + path}, nil
}

// ui reads udid's appearance and accessibility settings, after setting option to value when one is given.
func (s *Service) ui(ctx context.Context, udid, option, value string) (json.RawMessage, error) {
	bin, err := s.bin(ctx)
	if err != nil {
		return nil, err
	}
	if option != "" {
		_, err := s.run(ctx, 30*time.Second, "node", bin, "ui", option, value, "-d", udid)
		return json.RawMessage("{}"), err
	}
	out, err := s.run(ctx, 30*time.Second, "node", bin, "ui", "status", "--json", "-d", udid)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}
