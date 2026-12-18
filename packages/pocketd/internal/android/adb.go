package android

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pocketd/internal/device"
)

// quote makes v one word of a device's shell. Every value that isn't Zoes's own goes through it.
func quote(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }

func (m *Manager) Serve(w http.ResponseWriter, r *http.Request, udid, what string) {
	s, err := m.screen(udid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	switch what {
	case "stream.mjpeg":
		s.serveMJPEG(w, r)
	case "ws":
		s.serveInput(w, r)
	case "appstate":
		s.serveApp(w, r)
	default:
		http.NotFound(w, r)
	}
}

var resumed = regexp.MustCompile(`ResumedActivity[:=]\s*ActivityRecord\{\S+ \S+ ([\w.]+)/`)

// front is the app on screen and its process, "" while there is none.
func (s *screen) front(ctx context.Context) (string, int) {
	out, err := s.shell(ctx, 5*time.Second, "dumpsys activity activities | grep -E 'ResumedActivity'")
	if err != nil {
		return "", 0
	}
	m := resumed.FindStringSubmatch(out)
	if m == nil {
		return "", 0
	}
	out, _ = s.shell(ctx, 5*time.Second, "pidof "+quote(m[1]))
	pid := 0
	if f := strings.Fields(out); len(f) > 0 {
		pid, _ = strconv.Atoi(f[0])
	}
	return m[1], pid
}

// serveApp is serve-sim's app feed: an event for the app on screen each time it changes.
func (s *screen) serveApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	out.Flush()
	tick := time.NewTicker(1500 * time.Millisecond)
	defer tick.Stop()
	was := ""
	home := ""
	for {
		if home == "" {
			home = s.launcher(r.Context())
		}
		if bundle, pid := s.front(r.Context()); bundle != "" {
			body := string(jsonBytes(map[string]any{"bundleId": bundle, "pid": pid, "home": bundle == home}))
			if body != was {
				was = body
				if _, err := fmt.Fprintf(w, "data: %s\n\n", body); err != nil || out.Flush() != nil {
					return
				}
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

// launcher is the app that is the home screen.
func (s *screen) launcher(ctx context.Context) string {
	out, _ := s.shell(ctx, 5*time.Second, "cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.HOME")
	bundle, _, _ := strings.Cut(device.LastLine(out), "/")
	return bundle
}

var (
	versionName = regexp.MustCompile(`versionName=(\S+)`)
	// BundlePattern is what an app's id may be.
	bundlePattern = regexp.MustCompile(`^[A-Za-z][\w.-]{0,254}$`)
)

func (m *Manager) App(ctx context.Context, udid, bundle string) (*device.App, error) {
	if !bundlePattern.MatchString(bundle) {
		return nil, nil
	}
	s, err := m.screen(udid)
	if err != nil {
		return nil, err
	}
	// grep fails where an app has no version, which is no reason to say nothing of it.
	out, err := s.shell(ctx, 10*time.Second, "dumpsys package "+quote(bundle)+" | grep -m1 versionName")
	if err != nil && out != "" {
		return nil, err
	}
	// The name an app shows is inside its .apk, which only a build tool reads; its id says enough.
	app := &device.App{BundleID: bundle, Name: bundle}
	if v := versionName.FindStringSubmatch(out); v != nil && v[1] != "null" {
		app.Version = &v[1]
	}
	return app, nil
}

func (m *Manager) Activity(ctx context.Context, udid string, pid int) *device.Activity {
	if pid <= 0 {
		return nil
	}
	out, err := m.sh(ctx, udid, 5*time.Second, fmt.Sprintf("top -b -n 1 -q -o %%CPU,RSS -p %d", pid))
	f := strings.Fields(device.LastLine(out))
	if err != nil || len(f) != 2 {
		return nil
	}
	cpu, _ := strconv.ParseFloat(f[0], 64)
	return &device.Activity{CPU: cpu, MemMB: kilobytes(f[1]) / 1024}
}

// kilobytes reads a size as top prints it: in kB, or with the unit it was rounded to.
func kilobytes(v string) int {
	unit := 1.0
	switch {
	case strings.HasSuffix(v, "M"):
		unit = 1024
	case strings.HasSuffix(v, "G"):
		unit = 1024 * 1024
	}
	n, _ := strconv.ParseFloat(strings.TrimRight(v, "KMG"), 64)
	return int(n * unit)
}

func (m *Manager) Screenshot(ctx context.Context, udid, path string) error {
	s, err := m.screen(udid)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, s.sdk.adb(), "-s", s.serial, "exec-out", "screencap", "-p")
	cmd.Stdout = out
	err = errors.Join(cmd.Run(), out.Close())
	if st, e := os.Stat(path); err == nil && (e != nil || st.Size() == 0) {
		err = errors.New("The emulator gave no picture")
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// textSizes is the page's sizes as Android's font scale.
var textSizes = []struct {
	name  string
	scale float64
}{{"extra-small", .85}, {"small", .9}, {"medium", .95}, {"large", 1}, {"extra-large", 1.15}, {"extra-extra-large", 1.3}, {"extra-extra-extra-large", 1.5},
	{"accessibility-medium", 1.6}, {"accessibility-large", 1.7}, {"accessibility-extra-large", 1.8}, {"accessibility-extra-extra-large", 1.9}, {"accessibility-extra-extra-extra-large", 2}}

func sizeOf(scale float64) string {
	at := slices.MinFunc(textSizes, func(a, b struct {
		name  string
		scale float64
	}) int {
		return cmp.Compare(math.Abs(a.scale-scale), math.Abs(b.scale-scale))
	})
	return at.name
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (m *Manager) Settings(ctx context.Context, udid string) (map[string]any, error) {
	out, err := m.sh(ctx, udid, 10*time.Second, "cmd uimode night; settings get system font_scale; settings get global animator_duration_scale; settings get secure high_text_contrast_enabled; getprop debug.layout")
	if err != nil {
		return nil, err
	}
	return parseSettings(out), nil
}

func parseSettings(out string) map[string]any {
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	for len(lines) < 5 {
		lines = append(lines, "")
	}
	look := "light"
	if strings.HasSuffix(lines[0], "yes") {
		look = "dark"
	}
	scale, err := strconv.ParseFloat(lines[1], 64)
	if err != nil {
		scale = 1
	}
	motion, err := strconv.ParseFloat(lines[2], 64)
	return map[string]any{
		"appearance": look, "text-size": sizeOf(scale),
		"reduce-motion":     onOff(err == nil && motion == 0),
		"increase-contrast": onOff(lines[3] == "1"),
		"show-borders":      onOff(lines[4] == "true"),
	}
}

func (m *Manager) Set(ctx context.Context, udid, option, value string) error {
	command, err := settingCommand(option, value)
	if err != nil {
		return err
	}
	_, err = m.sh(ctx, udid, 10*time.Second, command)
	return err
}

func settingCommand(option, value string) (string, error) {
	on := value == "on"
	if !on && value != "off" && option != "appearance" && option != "text-size" {
		return "", device.ErrUnsupported
	}
	switch option {
	case "appearance":
		return "cmd uimode night " + map[bool]string{true: "yes", false: "no"}[value == "dark"], nil
	case "text-size":
		for _, t := range textSizes {
			if t.name == value {
				return fmt.Sprintf("settings put system font_scale %g", t.scale), nil
			}
		}
	case "reduce-motion":
		scale := map[bool]string{true: "0", false: "1"}[on]
		return fmt.Sprintf("settings put global animator_duration_scale %[1]s; settings put global transition_animation_scale %[1]s; settings put global window_animation_scale %[1]s", scale), nil
	case "increase-contrast":
		return "settings put secure high_text_contrast_enabled " + map[bool]string{true: "1", false: "0"}[on], nil
	case "show-borders":
		// The call tells running apps to read the property again.
		return fmt.Sprintf("setprop debug.layout %t; service call activity 1599295570 >/dev/null", on), nil
	}
	return "", device.ErrUnsupported
}

// node is one element of what uiautomator dumps.
type node struct {
	Text    string `xml:"text,attr"`
	Desc    string `xml:"content-desc,attr"`
	Hint    string `xml:"hint,attr"`
	ID      string `xml:"resource-id,attr"`
	Class   string `xml:"class,attr"`
	Bounds  string `xml:"bounds,attr"`
	Enabled string `xml:"enabled,attr"`
	Click   string `xml:"clickable,attr"`
	Check   string `xml:"checkable,attr"`
	Checked string `xml:"checked,attr"`
	Scroll  string `xml:"scrollable,attr"`
	Secret  string `xml:"password,attr"`
	Nodes   []node `xml:"node"`
}

func (m *Manager) Elements(ctx context.Context, udid string) ([]device.Element, error) {
	const file = "/data/local/tmp/zoes-screen.xml"
	// Android kills one uiautomator when another starts, so two that read a screen at once take turns.
	lock, _ := m.reading.LoadOrStore(udid, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	var out string
	var err error
	// It refuses while the screen is still moving, so one refusal is asked again.
	for range 2 {
		out, err = m.sh(ctx, udid, 20*time.Second, "uiautomator dump "+file+" >/dev/null && cat "+file)
		if err == nil && strings.Contains(out, "<hierarchy") {
			return parseScreen(out)
		}
	}
	if err == nil {
		err = errors.New("The screen kept moving, so it couldn't be read. Take a screenshot instead")
	}
	return nil, err
}

var boundsPattern = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

func (n node) box() (x, y, x2, y2 float64, ok bool) {
	m := boundsPattern.FindStringSubmatch(n.Bounds)
	if m == nil {
		return 0, 0, 0, 0, false
	}
	var v [4]float64
	for i := range v {
		v[i], _ = strconv.ParseFloat(m[i+1], 64)
	}
	return v[0], v[1], v[2], v[3], true
}

func parseScreen(dump string) ([]device.Element, error) {
	var tree struct {
		Nodes []node `xml:"node"`
	}
	if i := strings.Index(dump, "<hierarchy"); i > 0 {
		dump = dump[i:]
	}
	if err := xml.Unmarshal([]byte(dump), &tree); err != nil {
		return nil, fmt.Errorf("Couldn't read the screen: %w", err)
	}
	var w, h float64
	for _, n := range tree.Nodes {
		if _, _, x, y, ok := n.box(); ok {
			w, h = max(w, x), max(h, y)
		}
	}
	out := []device.Element{}
	if w == 0 || h == 0 {
		return out, nil
	}
	var visit func(n node)
	visit = func(n node) {
		x, y, x2, y2, ok := n.box()
		label := cmp.Or(n.Desc, n.Text)
		actable := n.Click == "true" || n.Check == "true" || strings.HasSuffix(n.Class, "EditText")
		// A row is pressed as a whole while its words sit in its children.
		if actable && label == "" {
			label = inner(n)
		}
		if ok && x2 > x && y2 > y && (label != "" || actable || n.Scroll == "true") {
			e := device.Element{ID: shortID(n.ID), Role: role(n), Label: label, Enabled: n.Enabled != "false", X: x / w, Y: y / h, W: (x2 - x) / w, H: (y2 - y) / h}
			switch {
			case n.Check == "true":
				e.Value = onOff(n.Checked == "true")
			case e.Role == "textfield":
				e.Label, e.Value = cmp.Or(n.Desc, n.Hint), n.Text
				if n.Text == n.Hint || n.Secret == "true" {
					e.Value = ""
				}
			}
			if n.Secret == "true" {
				e.Role = "secure " + e.Role
			}
			out = append(out, e)
		}
		for _, c := range n.Nodes {
			visit(c)
		}
	}
	for _, n := range tree.Nodes {
		visit(n)
	}
	return out, nil
}

// inner is the words inside n that can't be pressed on their own.
func inner(n node) string {
	var words []string
	for _, c := range n.Nodes {
		if c.Click == "true" {
			continue
		}
		if t := cmp.Or(c.Desc, c.Text, inner(c)); t != "" {
			words = append(words, t)
		}
	}
	return strings.Join(words, ", ")
}

func shortID(id string) string {
	if _, rest, ok := strings.Cut(id, ":id/"); ok {
		return rest
	}
	return id
}

func role(n node) string {
	class := n.Class[strings.LastIndex(n.Class, ".")+1:]
	switch {
	case strings.Contains(class, "EditText"):
		return "textfield"
	case strings.Contains(class, "Switch"), strings.Contains(class, "Toggle"):
		return "switch"
	case strings.Contains(class, "CheckBox"):
		return "checkbox"
	case strings.Contains(class, "RadioButton"):
		return "radio"
	case strings.Contains(class, "Button"):
		return "button"
	case strings.Contains(class, "Image") && n.Click != "true":
		return "image"
	case n.Scroll == "true":
		return "list"
	case n.Click == "true":
		return "button"
	}
	return "text"
}

// usages is the keys an Act names that a keyboard has, by USB usage.
var usages = map[string]int{"enter": 40, "escape": 41, "delete": 42, "tab": 43, "right": 79, "left": 80, "down": 81, "up": 82}

func (m *Manager) Act(ctx context.Context, udid string, a device.Act) error {
	s, err := m.screen(udid)
	if err != nil {
		return err
	}
	// The picture says which way up the device is, and a touch has to know.
	defer s.watch()()
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if f, _ := s.now(); f.seq > 0 || time.Now().After(end) {
			break
		}
	}
	if slices.Contains(device.Touches, a.Kind) {
		return device.Gesture(ctx, a, func(ctx context.Context, p device.Phase, at ...device.Point) error {
			return s.touch(ctx, p != device.End, at...)
		})
	}
	switch a.Kind {
	case "type":
		return s.enter(ctx, a.Text)
	case "key":
		if usage, ok := usages[a.Key]; ok {
			return errors.Join(s.key(ctx, usage, false), s.key(ctx, usage, true))
		}
		return s.press(ctx, a.Key)
	case "rotate":
		return s.rotate(ctx, a.Orient)
	}
	return device.ErrUnsupported
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// enter types text where the cursor is. Android's shell types only what a US keyboard has, so the rest is pasted.
func (s *screen) enter(ctx context.Context, text string) error {
	if plain(text) {
		_, err := s.shell(ctx, 20*time.Second, "input text "+quote(strings.ReplaceAll(text, " ", "%s")))
		return err
	}
	if _, err := s.client.call(ctx, "setClipboard", msg{}.string(1, text)); err != nil {
		return err
	}
	wait(ctx, 200*time.Millisecond)
	_, err := s.shell(ctx, 10*time.Second, "input keyevent KEYCODE_PASTE")
	return err
}

func plain(text string) bool {
	// `input text` reads %s as a space, so a real one has to be pasted.
	return !strings.Contains(text, "%s") && !strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' })
}

var (
	packageLine = regexp.MustCompile(`Package \[([\w.-]+)\]`)
	updateLine  = regexp.MustCompile(`lastUpdateTime=(.+)`)
)

// newest is the package a `dumpsys package packages` says was installed last.
func newest(dump string) string {
	best, at, current := "", "", ""
	for line := range strings.Lines(dump) {
		if m := packageLine.FindStringSubmatch(line); m != nil {
			current = m[1]
		} else if m := updateLine.FindStringSubmatch(line); m != nil && strings.TrimSpace(m[1]) > at {
			best, at = current, strings.TrimSpace(m[1])
		}
	}
	return best
}

func (m *Manager) Install(ctx context.Context, udid, path string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".apk") {
		return "", errors.New("An Android emulator installs .apk files")
	}
	s, err := m.screen(udid)
	if err != nil {
		return "", err
	}
	out, err := s.sdk.run(ctx, 5*time.Minute, s.sdk.adb(), "-s", s.serial, "install", "-r", "-t", "-d", "-g", path)
	if err != nil {
		return "", fmt.Errorf("Couldn't install it: %w", err)
	}
	if !strings.Contains(out, "Success") {
		return "", fmt.Errorf("Couldn't install it: %s", device.LastLine(out))
	}
	out, err = s.shell(ctx, 15*time.Second, "dumpsys package packages | grep -E '^  Package |lastUpdateTime='")
	if err != nil {
		return "", err
	}
	return newest(out), nil
}

func (m *Manager) Launch(ctx context.Context, udid, bundle string, fresh bool) error {
	if !bundlePattern.MatchString(bundle) {
		return errors.New("Not an app's id")
	}
	out, err := m.sh(ctx, udid, 10*time.Second, "cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER "+quote(bundle))
	if err != nil {
		return err
	}
	activity := device.LastLine(out)
	if !strings.HasPrefix(activity, bundle+"/") {
		return fmt.Errorf("%s isn't installed, or has no screen to open", bundle)
	}
	again := ""
	if fresh {
		again = "-S "
	}
	return m.start(ctx, udid, again+"-n "+quote(activity))
}

func (m *Manager) OpenURL(ctx context.Context, udid, url string) error {
	return m.start(ctx, udid, "-a android.intent.action.VIEW -d "+quote(url))
}

func (m *Manager) start(ctx context.Context, udid, what string) error {
	out, err := m.sh(ctx, udid, 30*time.Second, "am start -W "+what+" 2>&1")
	if err != nil {
		return err
	}
	for line := range strings.Lines(out) {
		if text, ok := strings.CutPrefix(strings.TrimSpace(line), "Error: "); ok {
			return errors.New(text)
		}
	}
	return nil
}
