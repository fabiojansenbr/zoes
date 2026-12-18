package sim

import (
	"archive/tar"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pocketd/internal/device"
)

// maxElements bounds a snapshot: past it a screen is a long list, better scrolled than read.
const maxElements = 250

// maxApp bounds an app sent to a device.
const maxApp = 4 << 30

// settle is how long a screen gets to answer a touch before the next call sees it.
var settle = 350 * time.Millisecond

// Ask is one call of an agent's on a device.
type Ask struct {
	Agent Agent  `json:"agent"`
	UDID  string `json:"udid"`
	// Act, with Ref, Into and Direction, is what device_act was asked.
	Act device.Act `json:"act"`
	Ref string     `json:"ref,omitempty"`
	// Within is where in Ref to press, in fractions of it; nil is its middle.
	Within    *[2]float64 `json:"within,omitempty"`
	Direction string      `json:"direction,omitempty"`
	Bundle    string      `json:"bundle,omitempty"`
	// Fresh launches the app from the start even when it is running.
	Fresh    bool   `json:"fresh,omitempty"`
	URL      string `json:"url,omitempty"`
	Shutdown bool   `json:"shutdown,omitempty"`
	// Option, set to Value, is one of the device's settings.
	Option string  `json:"option,omitempty"`
	Value  string  `json:"value,omitempty"`
	Log    LogWant `json:"log,omitzero"`
}

// openWait is how long an open waits for a boot: an agent's client gives a tool about a minute.
const openWait = 45 * time.Second

// Opened answers an open; Booting says to ask again.
type Opened struct {
	Booting bool `json:"booting"`
}

// Seen is an element as an agent reads it: the point is where a tap on it lands.
type Seen struct {
	Ref      string  `json:"ref"`
	Role     string  `json:"role,omitempty"`
	Label    string  `json:"label,omitempty"`
	Value    string  `json:"value,omitempty"`
	ID       string  `json:"id,omitempty"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Disabled bool    `json:"disabled,omitempty"`
}

type Snapshot struct {
	Elements []Seen `json:"elements"`
	More     int    `json:"more,omitempty"`
	// Crashed is an app that died since the agent last looked or acted.
	Crashed *device.Crash `json:"crashed,omitempty"`
}

// Acted answers an act.
type Acted struct {
	Performed string `json:"performed"`
	// On is what it was done to, for a test being recorded.
	On      *Target       `json:"on,omitempty"`
	Crashed *device.Crash `json:"crashed,omitempty"`
}

// agent answers an agent's call on one of this machine's devices, be the agent here or on another machine.
func (s *Service) agent(w http.ResponseWriter, r *http.Request, verb string) {
	if verb == "install" {
		answer(w)(s.receive(w, r))
		return
	}
	var ask Ask
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&ask); err != nil {
		reply(w, http.StatusBadRequest, errors.New("Bad request"))
		return
	}
	d := s.driver(ask.UDID)
	if d == nil {
		reply(w, http.StatusBadRequest, errNotADevice)
		return
	}
	ctx, udid := r.Context(), ask.UDID
	use := func(open, look bool) error { return s.use(udid, ask.Agent, open, look) }
	ok := map[string]bool{"ok": true}
	run := func() (any, error) {
		switch verb {
		case "open":
			if err := use(true, false); err != nil {
				return nil, err
			}
			s.did(udid, "Opened this device", nil)
			// What died before it came isn't its doing.
			s.mu.Lock()
			s.held(udid).heard = time.Now().UnixMilli()
			s.mu.Unlock()
			return s.opened(s.start(d, udid), ask)
		case "snapshot":
			if err := use(false, true); err != nil {
				return nil, err
			}
			return s.snapshot(ctx, d, udid, ask.Agent.ID)
		case "screenshot":
			if err := use(false, true); err != nil {
				return nil, err
			}
			s.did(udid, "Took a screenshot", nil)
			return s.screenshot(ctx, d, udid)
		case "act":
			if err := use(false, false); err != nil {
				return nil, err
			}
			return s.act(ctx, d, ask)
		case "settings":
			if err := use(false, false); err != nil {
				return nil, err
			}
			if k, v := ask.Option, ask.Value; k != "" {
				if !option.MatchString(k) || !option.MatchString(v) {
					return nil, errors.New("Not a setting")
				}
				s.did(udid, "Set "+strings.ReplaceAll(k, "-", " ")+" to "+v, nil)
				if err := d.Set(ctx, udid, k, v); err != nil {
					return nil, err
				}
			}
			return d.Settings(ctx, udid)
		case "launch":
			if err := use(false, false); err != nil {
				return nil, err
			}
			s.did(udid, "Opened "+ask.Bundle, nil)
			began := time.Now().UnixMilli()
			if err := d.Launch(ctx, udid, ask.Bundle, ask.Fresh); err != nil {
				return nil, err
			}
			// Only an app that opened is the one whose log and crashes are meant from here on.
			s.mu.Lock()
			if h := s.held(udid); h.agent.ID == ask.Agent.ID {
				h.app = ask.Bundle
				// An app that starts over leaves behind what it died of before.
				if ask.Fresh {
					h.heard = began
				}
			}
			s.mu.Unlock()
			return ok, nil
		case "url":
			if err := use(false, false); err != nil {
				return nil, err
			}
			u, err := url.Parse(ask.URL)
			if err != nil || u.Scheme == "" || strings.EqualFold(u.Scheme, "file") {
				return nil, errors.New("Not a link")
			}
			s.did(udid, "Opened "+ask.URL, nil)
			return ok, d.OpenURL(ctx, udid, ask.URL)
		case "logs":
			if err := use(false, true); err != nil {
				return nil, err
			}
			if ask.Log.App == "" {
				s.mu.Lock()
				ask.Log.App = s.held(udid).app
				s.mu.Unlock()
			} else if ask.Log.App == "*" {
				ask.Log.App = ""
			}
			return readLog(ctx, d, udid, ask.Log)
		case "crashes":
			if err := use(false, true); err != nil {
				return nil, err
			}
			return d.Crashes(ctx, udid)
		case "erase":
			if err := use(false, false); err != nil {
				return nil, err
			}
			// The erasing goes on past this call, and past the agent's chat: the device stays the agent's until it is
			// over, or the next to take it would have it emptied under them.
			s.busy(udid, ask.Agent.ID, true)
			st, fresh := s.begin(udid, func(ctx context.Context, udid string) error {
				defer s.busy(udid, ask.Agent.ID, false)
				return d.Erase(ctx, udid)
			})
			if !fresh {
				s.busy(udid, ask.Agent.ID, false)
				return nil, errors.New("This device is still starting. Try again when it's on")
			}
			s.did(udid, "Erasing this device", nil)
			return s.opened(st, ask)
		case "stop":
			if !ask.Shutdown {
				// Letting go does nothing to the device, so the user having it stops no one from it.
				if !s.Release(ask.Agent.ID, udid) {
					return nil, errNotHeld
				}
				return ok, nil
			}
			// Turning it off does, and it stays this agent's until it is off: let go first, another could have taken
			// a device about to go dark.
			if err := use(false, false); err != nil {
				return nil, err
			}
			s.busy(udid, ask.Agent.ID, true)
			err := s.stop(ctx, d, udid)
			s.busy(udid, ask.Agent.ID, false)
			s.Release(ask.Agent.ID, udid)
			return ok, err
		}
		return nil, errors.New("That machine's Zoes can't do that yet. Update Zoes there")
	}
	answer(w)(run())
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }

func (s *Service) snapshot(ctx context.Context, d device.Driver, udid, agent string) (Snapshot, error) {
	s.mu.Lock()
	touches := s.held(udid).touches
	s.mu.Unlock()
	els, err := d.Elements(ctx, udid)
	if err != nil {
		return Snapshot{}, err
	}
	out := Snapshot{Elements: []Seen{}}
	refs := map[string]device.Element{}
	for _, e := range els {
		x, y := e.Center()
		// What was scrolled out of the screen can't be pressed, and reading it would mislead.
		if e.X >= 1 || e.Y >= 1 || e.X+e.W <= 0 || e.Y+e.H <= 0 {
			continue
		}
		if len(out.Elements) == maxElements {
			out.More++
			continue
		}
		ref := fmt.Sprintf("e%d", len(out.Elements)+1)
		refs[ref] = e
		out.Elements = append(out.Elements, Seen{Ref: ref, Role: e.Role, Label: clip(e.Label), Value: clip(e.Value), ID: e.ID, X: round(x), Y: round(y), Disabled: !e.Enabled})
	}
	s.seen(udid, agent, refs, touches)
	out.Crashed = s.died(ctx, d, udid)
	return out, nil
}

// clip keeps one element's text from filling the answer.
func clip(v string) string {
	const most = 300
	if r := []rune(v); len(r) > most {
		return string(r[:most]) + "…"
	}
	return v
}

func (s *Service) act(ctx context.Context, d device.Driver, ask Ask) (any, error) {
	a, name, err := s.resolve(ask)
	if err != nil {
		return nil, err
	}
	var on *Target
	if ask.Ref != "" {
		s.mu.Lock()
		on = targetOf(s.held(ask.UDID).refs[ask.Ref])
		s.mu.Unlock()
	}
	text, at := describe(a, name)
	if !at {
		s.did(ask.UDID, text, nil)
	} else {
		s.did(ask.UDID, text, &a)
	}
	// Text for a field goes after the tap that puts the cursor in it.
	if a.Kind == "type" && ask.Ref != "" {
		tap := a
		tap.Kind = "tap"
		if err := d.Act(ctx, ask.UDID, tap); err != nil {
			return nil, err
		}
		wait(ctx, settle)
		// The user may have taken the device or used it meanwhile, and the text would land where they are.
		if err := s.use(ask.UDID, ask.Agent, false, false); err != nil {
			return nil, err
		}
	}
	if err := d.Act(ctx, ask.UDID, a); err != nil {
		return nil, err
	}
	wait(ctx, settle)
	return Acted{text, on, s.died(ctx, d, ask.UDID)}, nil
}

// opened waits for a device to be on, as long as an agent's client would. One that won't start is let go.
func (s *Service) opened(st *start, ask Ask) (Opened, error) {
	select {
	case <-st.done:
		if st.err != nil {
			s.Release(ask.Agent.ID, ask.UDID)
		}
		return Opened{}, st.err
	case <-time.After(openWait):
		return Opened{Booting: true}, nil
	}
}

// resolve turns an ask into points: a ref is where the last snapshot saw it, a scroll is a swipe the other way.
func (s *Service) resolve(ask Ask) (a device.Act, name string, err error) {
	a = ask.Act
	if ask.Ref != "" {
		s.mu.Lock()
		e, ok := s.held(ask.UDID).refs[ask.Ref]
		s.mu.Unlock()
		if !ok {
			return a, "", errors.New("No element " + ask.Ref + " in the last snapshot. Take a device_snapshot first")
		}
		a.X, a.Y = e.Center()
		if ask.Within != nil {
			a.X, a.Y = e.X+e.W*ask.Within[0], e.Y+e.H*ask.Within[1]
		}
		name = cmp.Or(e.Label, e.Value, e.ID, e.Role)
	}
	if a.Kind == "scroll" {
		x, y := .5, .5
		if ask.Ref != "" {
			x, y = a.X, a.Y
		}
		const reach = .22
		a.Kind = "swipe"
		a.X, a.X2, a.Y, a.Y2 = x, x, y, y
		switch ask.Direction {
		case "down":
			a.Y, a.Y2 = y+reach, y-reach
		case "up":
			a.Y, a.Y2 = y-reach, y+reach
		case "right":
			a.X, a.X2 = x+reach, x-reach
		case "left":
			a.X, a.X2 = x-reach, x+reach
		default:
			return a, "", errors.New("Scroll needs a direction: up, down, left or right")
		}
		name = ask.Direction
	}
	for _, v := range []float64{a.X, a.Y, a.X2, a.Y2} {
		if math.IsNaN(v) || v < -1 || v > 2 {
			return a, "", errors.New("Points are fractions of the screen, from 0 to 1")
		}
	}
	// A swipe from off the edge would be a system gesture, not the one asked for.
	edge := func(v float64) float64 { return min(.98, max(.02, v)) }
	if ask.Act.Kind == "scroll" {
		a.X, a.Y, a.X2, a.Y2 = edge(a.X), edge(a.Y), edge(a.X2), edge(a.Y2)
	}
	if a.Kind == "key" && !slices.Contains(device.Keys, a.Key) {
		return a, "", errors.New("Keys are " + strings.Join(device.Keys, ", "))
	}
	if a.Kind == "rotate" && a.Orient != "portrait" && a.Orient != "landscape_left" {
		return a, "", errors.New("Rotate to portrait or landscape_left")
	}
	return a, name, nil
}

// describe says an act in the words of the page's log, and whether it has a place on the screen. Typed text is left
// out: it may be a password.
func describe(a device.Act, name string) (string, bool) {
	on := name
	if on == "" {
		on = fmt.Sprintf("at %.2f, %.2f", a.X, a.Y)
	}
	if r := []rune(on); len(r) > 60 {
		on = string(r[:60]) + "…"
	}
	switch a.Kind {
	case "tap":
		return "Tapped " + on, true
	case "hold":
		return "Held " + on, true
	case "double_tap":
		return "Double-tapped " + on, true
	case "drag":
		return "Dragged " + on, true
	case "pinch":
		return "Pinched " + on, true
	case "swipe":
		if name != "" {
			return "Scrolled " + on, true
		}
		return "Swiped", true
	case "type":
		return "Typed text", false
	case "key":
		return "Pressed " + a.Key, false
	case "rotate":
		if a.Orient == "portrait" {
			return "Rotated to portrait", false
		}
		return "Rotated to landscape", false
	}
	return a.Kind, false
}

// Install sends the app at path, on this machine, to a device on host. An iOS app is a directory, which goes as a tar.
func (s *Service) Install(ctx context.Context, host, udid string, a Agent, path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", errors.New("There's no app at " + path)
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".apk" && (ext != ".app" || !st.IsDir()) {
		return "", errors.New("Give the .apk for an Android emulator, or the .app directory built for the iOS Simulator")
	}
	q := url.Values{"udid": {udid}, "agent": {a.ID}, "name": {filepath.Base(path)}}
	var body io.Reader
	if st.IsDir() {
		r, w := io.Pipe()
		go func() { w.CloseWithError(pack(w, path)) }()
		defer r.Close()
		body = r
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		body = f
	}
	var out struct{ Bundle string }
	err = s.Call(ctx, host, agentRoute+"install?"+q.Encode(), body, &out)
	return out.Bundle, err
}

func pack(w io.Writer, dir string) error {
	t := tar.NewWriter(w)
	if err := t.AddFS(os.DirFS(dir)); err != nil {
		return err
	}
	return t.Close()
}

// receive installs the app an Install sends.
func (s *Service) receive(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	udid, name := q.Get("udid"), q.Get("name")
	d := s.driver(udid)
	if d == nil {
		return nil, errNotADevice
	}
	if name != filepath.Base(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) {
		return nil, errors.New("Not an app")
	}
	s.mu.Lock()
	who := s.held(udid).agent
	s.mu.Unlock()
	if err := s.use(udid, Agent{ID: q.Get("agent"), Name: who.Name, Title: who.Title}, false, false); err != nil {
		return nil, err
	}
	s.did(udid, "Installing "+name, nil)
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(s.Dir, "install-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	at := filepath.Join(dir, name)
	body := http.MaxBytesReader(w, r.Body, maxApp)
	if strings.EqualFold(filepath.Ext(name), ".app") {
		err = unpack(body, at)
	} else {
		err = save(body, at)
	}
	if err != nil {
		return nil, fmt.Errorf("The app didn't arrive whole: %w", err)
	}
	bundle, err := d.Install(r.Context(), udid, at)
	if err != nil {
		return nil, err
	}
	s.did(udid, "Installed "+cmp.Or(bundle, name), nil)
	return map[string]string{"bundle": bundle}, nil
}

func save(r io.Reader, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}

// unpack writes a tar's files below dir, and nothing outside it.
func unpack(r io.Reader, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for t := tar.NewReader(r); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o755)
		case tar.TypeReg:
			if err = root.MkdirAll(path.Dir(name), 0o755); err != nil {
				return err
			}
			var f *os.File
			if f, err = root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, fs.FileMode(h.Mode)&0o755|0o600); err != nil {
				return err
			}
			_, err = io.Copy(f, t)
			err = errors.Join(err, f.Close())
		case tar.TypeSymlink:
			if path.IsAbs(h.Linkname) || !filepath.IsLocal(filepath.Join(filepath.Dir(name), h.Linkname)) {
				return errors.New("a link leads out of the app")
			}
			err = root.Symlink(h.Linkname, name)
		}
		if err != nil {
			return err
		}
	}
}

// Do makes one call of an agent's on host's device and reads its answer into out.
func (s *Service) Do(ctx context.Context, host, verb string, ask Ask, out any) error {
	if host != "" && verb == "open" {
		s.note(ask.Agent.ID, awayDevice{host, ask.UDID}, true)
	}
	// What it does is a step of the test being recorded as it begins, and of none begun while it was done.
	p := place{host, ask.UDID}
	s.desk.mu.Lock()
	rec := s.desk.recs[p]
	s.desk.mu.Unlock()
	if err := s.Call(ctx, host, agentRoute+verb, strings.NewReader(encode(ask)), out); err != nil {
		return err
	}
	// A host that didn't hear the stop still has the device held: it stays one to let go of when the chat ends.
	if host != "" && verb == "stop" {
		s.note(ask.Agent.ID, awayDevice{host, ask.UDID}, false)
	}
	if rec != nil {
		for _, st := range stepsOf(verb, ask, out) {
			s.recorded(p, rec, st, true)
		}
	}
	return nil
}

// stepsOf is what an agent's call was, as steps of a test.
func stepsOf(verb string, ask Ask, out any) []Step {
	switch verb {
	case "launch":
		return []Step{{Do: "open", Text: ask.Bundle}}
	case "url":
		return []Step{{Do: "url", Text: ask.URL}}
	case "act":
		acted, ok := out.(*Acted)
		if !ok {
			return nil
		}
		a := ask.Act
		st := Step{Do: a.Kind, X: a.X, Y: a.Y, X2: a.X2, Y2: a.Y2, Scale: a.Scale, Text: a.Text, Key: a.Key, Orient: a.Orient, Direction: ask.Direction}
		if a.Kind == "type" && acted.On != nil {
			return []Step{{Do: "tap", On: acted.On}, st}
		}
		// A scroll is of the screen: what it was in may be laid out another way there.
		if a.Kind != "scroll" {
			st.On = acted.On
		}
		return []Step{st}
	}
	return nil
}

// Screenshot is Do for a screenshot, which ends up on this machine.
func (s *Service) Screenshot(ctx context.Context, host string, ask Ask) (string, error) {
	var shot Shot
	if err := s.Do(ctx, host, "screenshot", ask, &shot); err != nil {
		return "", err
	}
	here, err := s.fetchShot(ctx, host, shot)
	if err != nil {
		return "", err
	}
	return here.Path, nil
}

type awayDevice struct{ host, udid string }

func (s *Service) note(agent string, d awayDevice, open bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !open {
		delete(s.away[agent], d)
		return
	}
	if s.away[agent] == nil {
		s.away[agent] = map[awayDevice]bool{}
	}
	s.away[agent][d] = true
}

// Closed lets go of every device agent had, here and on other machines. A machine that can't be told lets go by itself
// once the agent has been quiet long enough.
func (s *Service) Closed(agent string) {
	s.Release(agent, "")
	s.mu.Lock()
	away := s.away[agent]
	delete(s.away, agent)
	s.mu.Unlock()
	for d := range away {
		ctx, cancel := context.WithTimeout(context.Background(), stopWait)
		var out map[string]bool
		_ = s.Call(ctx, d.host, agentRoute+"stop", strings.NewReader(encode(Ask{Agent: Agent{ID: agent}, UDID: d.udid})), &out)
		cancel()
	}
}

func encode(v any) string { b, _ := json.Marshal(v); return string(b) }

// Listed is a machine with its devices, or why they can't be told.
type Listed struct {
	Machine
	Devices []device.Device `json:"devices,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// List asks every machine for its devices at once; one that doesn't answer in time holds nobody back.
func (s *Service) List(ctx context.Context) []Listed {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	machines := s.machines()
	out := make([]Listed, len(machines))
	done := make(chan struct{}, len(machines))
	for i, m := range machines {
		out[i].Machine = m
		go func() {
			defer func() { done <- struct{}{} }()
			if !m.Online {
				out[i].Error = "Offline"
				return
			}
			res, err := s.request(ctx, m.ID, http.MethodGet, "api/devices", nil)
			if err == nil {
				defer res.Body.Close()
				err = json.NewDecoder(res.Body).Decode(&out[i].Devices)
			}
			if err != nil {
				out[i].Error = err.Error()
			}
		}()
	}
	for range machines {
		<-done
	}
	return out
}
