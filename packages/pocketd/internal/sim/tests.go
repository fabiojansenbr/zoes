package sim

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"pocketd/internal/android"
	"pocketd/internal/device"
)

// Test is steps recorded on a device, to repeat there or on another. App is the one it starts by opening anew; "" starts
// from the home screen.
type Test struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	App      string `json:"app,omitempty"`
	Platform string `json:"platform"`
	Device   string `json:"device"`
	At       int64  `json:"at"`
	Steps    []Step `json:"steps"`
}

// recording is a test being made on a device.
type recording struct {
	place
	Test
	// screen is the device's elements as they settled after the last step, read ahead since some devices take seconds.
	screen *reading
}

type reading struct {
	done chan struct{}
	els  []device.Element
	err  error
}

// How a run stands.
const (
	runGoing   = "running"
	runPassed  = "passed"
	runFailed  = "failed"
	runStopped = "stopped"
)

// Run is a test repeated on a device; the last of each device is kept until pocketd ends.
type Run struct {
	place
	Test  string `json:"test"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Step is the steps done, or the one it stopped at, of Of.
	Step int    `json:"step"`
	Of   int    `json:"of"`
	Why  string `json:"why,omitempty"`
	// Picture is the last screenshot the test took, or the screen a failed run ended on.
	Picture string `json:"picture,omitempty"`
	At      int64  `json:"at"`
	MS      int64  `json:"ms,omitempty"`

	stop context.CancelFunc
	done chan struct{}
}

// waiter is an agent whose wait for a run of a test ended before the run did.
type waiter struct {
	place
	test, agent string
}

func platformOf(udid string) string {
	if strings.HasPrefix(udid, android.Prefix) {
		return device.Android
	}
	return device.IOS
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// here posts body to a route of p's machine as the page would.
func (s *Service) on(ctx context.Context, p place, route string, body map[string]any) error {
	body["udid"] = p.UDID
	var out json.RawMessage
	return s.Call(ctx, p.Host, route, strings.NewReader(encode(body)), &out)
}

func (s *Service) read(p place, after time.Duration) *reading {
	r := &reading{done: make(chan struct{})}
	go func() {
		defer close(r.done)
		time.Sleep(after)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := s.request(ctx, p.Host, http.MethodGet, "api/elements?udid="+p.UDID, nil)
		if r.err = err; err == nil {
			defer res.Body.Close()
			r.err = json.NewDecoder(res.Body).Decode(&r.els)
		}
	}()
	return r
}

var errRecording = errors.New("A test is being recorded on this device")

// Record starts a test at p. The app starts over, or the home screen comes up for none, so that a run can start where the
// recording did. by is the agent that asked, which does it as any other thing it does to the device, so not while the
// user has it; nil is the user, from the page.
func (s *Service) Record(ctx context.Context, p place, name, app string, by *Agent) error {
	d := s.desk
	d.mu.Lock()
	r := d.runs[p]
	switch {
	case d.recs[p] != nil || d.opening[p]:
		d.mu.Unlock()
		return errRecording
	case r != nil && r.State == runGoing:
		// What the run does would be recorded as the new test's steps.
		d.mu.Unlock()
		return fmt.Errorf("%q is running on this device", r.Name)
	}
	// Held from here, or two that start at once would each take the other's steps.
	d.opening[p] = true
	d.mu.Unlock()
	err := s.reopen(ctx, p, app, by)
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.opening, p)
	if err != nil {
		return err
	}
	d.recs[p] = &recording{place: p, screen: s.read(p, 2*settle), Test: Test{App: app, Platform: platformOf(p.UDID), Device: name, Steps: []Step{}}}
	d.tell()
	return nil
}

// reopen starts app over at p, or shows the home screen for none.
func (s *Service) reopen(ctx context.Context, p place, app string, by *Agent) error {
	home := device.Act{Kind: "key", Key: "home"}
	if by == nil {
		if app != "" {
			return s.on(ctx, p, "api/launch", map[string]any{"value": app})
		}
		return s.on(ctx, p, "api/act", map[string]any{"act": home})
	}
	ask, verb := Ask{Agent: *by, UDID: p.UDID, Bundle: app, Fresh: true}, "launch"
	if app == "" {
		ask.Act, verb = home, "act"
	}
	var out json.RawMessage
	return s.Do(ctx, p.Host, verb, ask, &out)
}

var errNoRecording = errors.New("No test is being recorded on this device")

// step does what the user did on the page and adds it. A tap waits for what is under it to be known,
// so that the steps stay in order; done says the device had it already.
func (s *Service) step(ctx context.Context, p place, st Step, done bool) error {
	d := s.desk
	d.mu.Lock()
	rec := d.recs[p]
	var screen *reading
	if rec != nil {
		screen = rec.screen
	}
	d.mu.Unlock()
	if rec == nil {
		return errNoRecording
	}
	if slices.Contains([]string{"tap", "double_tap", "hold", "see"}, st.Do) && st.On == nil {
		for range 2 {
			select {
			case <-screen.done:
			case <-ctx.Done():
				return ctx.Err()
			}
			if st.On = under(screen.els, st.X, st.Y); st.On != nil {
				break
			}
			// It may have come on the screen since.
			screen = s.read(p, 0)
		}
		if st.Do == "see" && st.On == nil {
			return errors.New("There's nothing there to look for. Click a text or a button")
		}
	}
	// Neither does anything to the device; the page took the screenshot itself.
	looks := st.Do == "see" || st.Do == "shot"
	if !done && !looks {
		if err := s.on(ctx, p, "api/act", map[string]any{"act": device.Act{Kind: st.Do, X: st.X, Y: st.Y, X2: st.X2, Y2: st.Y2, Scale: st.Scale, Text: st.Text, Key: st.Key, Orient: st.Orient}}); err != nil {
			return err
		}
	}
	s.recorded(p, rec, st, !looks)
	return nil
}

// recorded adds a step that was done, if a test is being recorded at p: in, or whichever is for nil. A step of a
// recording that ended is no step of the one begun since.
func (s *Service) recorded(p place, in *recording, st Step, moved bool) {
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	rec := d.recs[p]
	if rec == nil || in != nil && rec != in {
		return
	}
	rec.Steps = add(rec.Steps, st)
	if moved {
		rec.screen = s.read(p, settle)
	}
	d.tell()
}

// SaveTest ends the recording at p as a test called name.
func (s *Service) SaveTest(p place, name string) (Test, error) {
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	rec := d.recs[p]
	if rec == nil {
		return Test{}, errNoRecording
	}
	if len(rec.Steps) == 0 {
		return Test{}, errors.New("The test has no steps yet")
	}
	t := rec.Test
	t.ID, t.Name, t.At = newID(), cmp.Or(strings.TrimSpace(name), fmt.Sprintf("Test %d", len(d.tests)+1)), time.Now().UnixMilli()
	if err := d.write(`INSERT INTO device_tests (id, test) VALUES (?, ?)`, t.ID, encode(t)); err != nil {
		return Test{}, err
	}
	d.tests = append(slices.Clone(d.tests), t)
	delete(d.recs, p)
	d.tell()
	return t, nil
}

// Check waits for text to show at p, and adds that to the test being recorded.
func (s *Service) Check(ctx context.Context, p place, ask Ask, text string) error {
	s.desk.mu.Lock()
	rec := s.desk.recs[p]
	s.desk.mu.Unlock()
	if rec == nil {
		return errNoRecording
	}
	t := Target{Label: text}
	if _, err := s.Seek(ctx, p.Host, ask, t); err != nil {
		return err
	}
	s.recorded(p, rec, Step{Do: "see", On: &t}, false)
	return nil
}

// Discard ends the recording at p with no test.
func (s *Service) Discard(p place) {
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.recs, p)
	d.tell()
}

// Tests is every test kept, the oldest first.
func (s *Service) Tests() []Test {
	s.desk.mu.Lock()
	defer s.desk.mu.Unlock()
	return slices.Clone(s.desk.tests)
}

type testAsk struct {
	place
	// Do is record, step, undo, save, discard, run, stop or remove.
	Do     string `json:"do"`
	Device string `json:"device"`
	App    string `json:"app"`
	Name   string `json:"name"`
	ID     string `json:"id"`
	Step   Step   `json:"step"`
	// Done says the device had the step already.
	Done bool `json:"done"`
}

// tested is what the user does with tests from the page.
func (s *Service) tested(ctx context.Context, v testAsk) (map[string]bool, error) {
	ok := map[string]bool{"ok": true}
	d := s.desk
	switch v.Do {
	case "record":
		return ok, s.Record(ctx, v.place, v.Device, v.App, nil)
	case "step":
		return ok, s.step(ctx, v.place, v.Step, v.Done)
	case "undo":
		d.mu.Lock()
		defer d.mu.Unlock()
		if rec := d.recs[v.place]; rec != nil && len(rec.Steps) > 0 {
			rec.Steps = slices.Clone(rec.Steps[:len(rec.Steps)-1])
			d.tell()
		}
		return ok, nil
	case "save":
		_, err := s.SaveTest(v.place, v.Name)
		return ok, err
	case "discard":
		s.Discard(v.place)
		return ok, nil
	case "run":
		_, err := s.Run(v.place, v.ID, v.App, nil)
		return ok, err
	case "stop":
		d.mu.Lock()
		defer d.mu.Unlock()
		if r := d.runs[v.place]; r != nil {
			r.stop()
		}
		return ok, nil
	case "remove":
		d.mu.Lock()
		defer d.mu.Unlock()
		if err := d.write(`DELETE FROM device_tests WHERE id = ?`, v.ID); err != nil {
			return nil, err
		}
		d.tests = slices.DeleteFunc(slices.Clone(d.tests), func(t Test) bool { return t.ID == v.ID })
		d.tell()
		return ok, nil
	}
	return nil, errors.New("Not something a test does")
}
