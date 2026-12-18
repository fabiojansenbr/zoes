package sim

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"pocketd/internal/device"
)

// seekWait is how long a step waits for its thing to show, as while a screen loads. After seekStill without it the
// screen is scrolled for it: a smaller one shows less at once.
var seekWait, seekStill = 20 * time.Second, 4 * time.Second

// Run repeats test id at p. by is the agent that asked, who has the device already, or nil for the user, for whom Zoes
// takes it like an agent would: the page shows it, and Take over stops it. app is for a device where the app's id is
// another.
func (s *Service) Run(p place, id, app string, by *Agent) (*Run, error) {
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	maps.DeleteFunc(d.left, func(_ waiter, r *Run) bool {
		return r.State != runGoing && time.Since(time.UnixMilli(r.At+r.MS)) >= owedFor
	})
	if by != nil {
		// The run ended after its agent stopped waiting: this ask is for how it went.
		w := waiter{p, id, by.ID}
		if r := d.left[w]; r != nil && r.State != runGoing {
			delete(d.left, w)
			return r, nil
		}
	}
	i := slices.IndexFunc(d.tests, func(t Test) bool { return t.ID == id })
	if i < 0 {
		return nil, errors.New("There is no such test")
	}
	if d.recs[p] != nil || d.opening[p] {
		return nil, errRecording
	}
	if r := d.runs[p]; r != nil && r.State == runGoing {
		if r.Test == id {
			return r, nil
		}
		return nil, fmt.Errorf("%q is running on this device", r.Name)
	}
	t := d.tests[i]
	t.App = cmp.Or(app, t.App)
	who := Agent{ID: "test-" + newID(), Name: "Zoes", Title: "Running “" + t.Name + "”"}
	if by != nil {
		who = *by
	}
	ctx, stop := context.WithCancel(context.Background())
	r := &Run{place: p, Test: t.ID, Name: t.Name, State: runGoing, Of: len(t.Steps), At: time.Now().UnixMilli(), stop: stop, done: make(chan struct{})}
	d.runs[p] = r
	d.tell()
	go func() {
		defer close(r.done)
		defer stop()
		err := s.play(ctx, r, t, who, by == nil)
		d.mu.Lock()
		defer d.mu.Unlock()
		r.MS = time.Now().UnixMilli() - r.At
		switch {
		case err == nil:
			r.State, r.Step = runPassed, r.Of
		case ctx.Err() != nil:
			r.State = runStopped
		case err.Error() == errTaken.Error(), err.Error() == errStepped.Error(), err.Error() == errNotHeld.Error():
			r.State, r.Why = runStopped, "The device was used while the test ran"
		default:
			r.State, r.Why = runFailed, err.Error()
		}
		d.tell()
	}()
	return r, nil
}

// owedFor is how long a run that ended keeps for the agent that asked for it and wasn't told. Past it, an ask is for
// another go.
const owedFor = 10 * time.Minute

// stopWait is how long a machine gets to hear that a device is let go. One gone silent keeps nothing else waiting.
var stopWait = 10 * time.Second

// Wait waits for r to end, as long as ctx does, and says how it stands. An agent it leaves with a run still going is
// told how it went by its next Run of that test, rather than given another.
func (s *Service) Wait(ctx context.Context, r *Run, agent string) Run {
	select {
	case <-r.done:
	case <-ctx.Done():
	}
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	if w := (waiter{r.place, r.Test, agent}); agent != "" && r.State == runGoing {
		d.left[w] = r
	} else if d.left[w] == r {
		delete(d.left, w)
	}
	return *r
}

func (s *Service) play(ctx context.Context, r *Run, t Test, who Agent, take bool) error {
	ask := Ask{Agent: who, UDID: r.UDID}
	if take {
		// Set up before the device is taken: an open cut short may have taken it already.
		defer func() {
			// Past the run's own end, which may be why it ends.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWait)
			defer cancel()
			var out map[string]bool
			_ = s.Do(ctx, r.Host, "stop", ask, &out)
		}()
		for {
			var out Opened
			if err := s.Do(ctx, r.Host, "open", ask, &out); err != nil {
				return err
			}
			if !out.Booting {
				break
			}
		}
	}
	if err := s.begins(ctx, r, t, ask); err != nil {
		return err
	}
	for i, st := range t.Steps {
		s.desk.mu.Lock()
		r.Step = i + 1
		s.desk.tell()
		s.desk.mu.Unlock()
		if err := s.replay(ctx, r, ask, st); err != nil {
			if ctx.Err() == nil && err.Error() != errTaken.Error() {
				shot, stop := context.WithTimeout(ctx, 20*time.Second)
				path, _ := s.Screenshot(shot, r.Host, ask)
				stop()
				s.desk.mu.Lock()
				r.Picture = path
				s.desk.mu.Unlock()
			}
			return err
		}
	}
	// The app may still die of the last step.
	wait(ctx, 2*settle)
	var last Snapshot
	if err := s.Do(ctx, r.Host, "snapshot", ask, &last); err != nil {
		return err
	}
	return s.survived(ctx, r.Host, ask, last.Crashed)
}

// begins puts the device where the recording started.
func (s *Service) begins(ctx context.Context, r *Run, t Test, ask Ask) error {
	if t.App == "" {
		ask.Act = device.Act{Kind: "key", Key: "home"}
		return s.acts(ctx, r.Host, ask)
	}
	ask.Bundle, ask.Fresh = t.App, true
	var ok map[string]bool
	if err := s.Do(ctx, r.Host, "launch", ask, &ok); err != nil {
		if err.Error() == errTaken.Error() {
			return err
		}
		return fmt.Errorf("Couldn't open %s there: %w", t.App, err)
	}
	wait(ctx, 2*settle)
	return nil
}

// acts does ask, and fails if the app died of it.
func (s *Service) acts(ctx context.Context, host string, ask Ask) error {
	var out Acted
	if err := s.Do(ctx, host, "act", ask, &out); err != nil {
		return err
	}
	return s.survived(ctx, host, ask, out.Crashed)
}

// reportWait is how long a run waits for the report of an app that died.
const reportWait = 45 * time.Second

// survived fails if there was a crash, with why, which may take a while to come.
func (s *Service) survived(ctx context.Context, host string, ask Ask, c *device.Crash) error {
	if c == nil {
		return ctx.Err()
	}
	// The report's time is when the app died, a little before it was seen to be gone.
	since := c.At - 10_000
	for began := time.Now(); c.Soon; wait(ctx, 2*settle) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(began) > reportWait {
			return fmt.Errorf("%s closed", c.App)
		}
		var all []device.Crash
		if err := s.Do(ctx, host, "crashes", ask, &all); err != nil {
			return err
		}
		if i := slices.IndexFunc(all, func(o device.Crash) bool { return o.App == c.App && o.At >= since }); i >= 0 {
			c = &all[i]
		}
	}
	return fmt.Errorf("%s crashed: %s", c.App, strings.TrimSpace(c.What+"\n"+c.Where))
}

func (s *Service) replay(ctx context.Context, r *Run, ask Ask, st Step) error {
	host := r.Host
	if st.Do == "shot" {
		// What the step before opened has to come up.
		wait(ctx, 2*settle)
		path, err := s.Screenshot(ctx, host, ask)
		if err != nil {
			return err
		}
		s.desk.mu.Lock()
		r.Picture = path
		s.desk.mu.Unlock()
		return nil
	}
	if st.Do == "open" || st.Do == "url" {
		verb := "launch"
		if ask.Bundle, ask.URL = st.Text, st.Text; st.Do == "url" {
			verb = "url"
		}
		var ok map[string]bool
		return s.Do(ctx, host, verb, ask, &ok)
	}
	if st.On != nil && st.Do != "type" {
		seen, err := s.Seek(ctx, host, ask, *st.On)
		if err != nil || st.Do == "see" {
			return err
		}
		ask.Ref = seen.Ref
		// A row may do one thing on its left and another on its right.
		if o := st.On; (st.X != 0 || st.Y != 0) && o.W > 0 && o.H > 0 {
			ask.Within = &[2]float64{clamp((st.X - o.X) / o.W), clamp((st.Y - o.Y) / o.H)}
		}
	}
	ask.Act = device.Act{Kind: st.Do, X: st.X, Y: st.Y, X2: st.X2, Y2: st.Y2, Scale: st.Scale, Text: st.Text, Key: st.Key, Orient: st.Orient}
	ask.Direction = st.Direction
	if st.Do == "key" && st.Key == "back" && platformOf(ask.UDID) == device.IOS {
		// An iPhone goes back with a finger drawn in from the left edge.
		ask.Act = device.Act{Kind: "swipe", X: .003, Y: .5, X2: .8, Y2: .5}
	}
	return s.acts(ctx, host, ask)
}

func clamp(v float64) float64 { return min(.95, max(.05, v)) }

// Seek finds t on the screen, waiting for it and then scrolling down to it.
func (s *Service) Seek(ctx context.Context, host string, ask Ask, t Target) (Seen, error) {
	begun, was := time.Now(), ""
	for {
		var out Snapshot
		if err := s.Do(ctx, host, "snapshot", ask, &out); err != nil {
			return Seen{}, err
		}
		if c := out.Crashed; c != nil {
			return Seen{}, fmt.Errorf("%s crashed: %s", c.App, strings.TrimSpace(c.What+"\n"+c.Where))
		}
		if e, ok := find(out.Elements, t); ok {
			return e, nil
		}
		if time.Since(begun) > seekWait {
			return Seen{}, fmt.Errorf("%s isn't on the screen", t.named())
		}
		// Scrolled to its end, a screen stays the same: then it is only waited for.
		now := encode(out.Elements)
		if time.Since(begun) < seekStill || now == was {
			wait(ctx, settle)
		} else {
			was = now
			down := ask
			down.Act, down.Direction = device.Act{Kind: "scroll"}, "down"
			if err := s.acts(ctx, host, down); err != nil {
				return Seen{}, err
			}
		}
		if ctx.Err() != nil {
			return Seen{}, ctx.Err()
		}
	}
}
