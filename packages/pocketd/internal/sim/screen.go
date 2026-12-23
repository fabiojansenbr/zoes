package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

// line is one thing on a screen as an agent reads it. It says something when the thing has a label or a value.
type line struct {
	text string
	says bool
}

// shows is a screen as an agent reads it: a line for each thing on it that says something, or that has an id and
// nothing told within it, with its type and where its centre is, in fractions of the screen. An id is given where
// only it can be tapped by: the thing has no label, or one that others have too. What only lays the rest out is left
// out, and most of an Android screen is that.
func shows(els []device.Element) []line {
	ids, labels := map[string]int{}, map[string]int{}
	for _, e := range els {
		ids[e.ID]++
		labels[plainly(e.Label)]++
	}
	var lines []line
	for i, e := range els {
		if !says(e) && (e.ID == "" || holds(els, i)) {
			continue
		}
		var b strings.Builder
		b.WriteString(e.Type[strings.LastIndex(e.Type, ".")+1:])
		if e.Label != "" {
			fmt.Fprintf(&b, " %q", e.Label)
		}
		if e.ID != "" && (e.Label == "" || ids[e.ID] == 1 && labels[plainly(e.Label)] > 1) {
			b.WriteString(" id=" + e.ID)
		}
		if e.Value != "" && plainly(e.Value) != plainly(e.Label) {
			fmt.Fprintf(&b, " value=%q", e.Value)
		}
		if !e.Enabled {
			b.WriteString(" disabled")
		}
		fmt.Fprintf(&b, " at %.2f,%.2f", e.Frame.X+e.Frame.W/2, e.Frame.Y+e.Frame.H/2)
		lines = append(lines, line{b.String(), says(e)})
	}
	return lines
}

func says(e device.Element) bool { return e.Label != "" || e.Value != "" }

// holds is whether els[i] has within it one that is told. What a thing holds comes after it.
func holds(els []device.Element, i int) bool {
	f := els[i].Frame
	for _, e := range els[i+1:] {
		g := e.Frame
		if (says(e) || e.ID != "") && g.X >= f.X && g.Y >= f.Y && g.X+g.W <= f.X+f.W && g.Y+g.H <= f.Y+f.H {
			return true
		}
	}
	return false
}

func whole(lines []line) string {
	if len(lines) == 0 {
		return "Nothing on the screen says what it is."
	}
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	return strings.Join(texts, "\n")
}

// apart is the lines now has that was hadn't, and those was had that now hasn't.
func apart(was, now []line) (came, went []line) {
	left := map[line]int{}
	for _, l := range was {
		left[l]++
	}
	for _, l := range now {
		if left[l] > 0 {
			left[l]--
		} else {
			came = append(came, l)
		}
	}
	for _, l := range was {
		if left[l] > 0 {
			left[l]--
			went = append(went, l)
		}
	}
	return came, went
}

// changed says how the screen now differs from how it was: the lines that came and those that went, or all of it when
// that is most of it.
func changed(was, now []line) string {
	came, went := apart(was, now)
	switch {
	case len(came)+len(went) == 0:
		return "The screen didn't change."
	case 2*len(came) > len(now) || 2*len(went) > len(was):
		return "The screen now:\n" + whole(now)
	}
	var b strings.Builder
	b.WriteString("Changed on the screen:")
	for _, l := range came {
		b.WriteString("\n+ " + l.text)
	}
	for _, l := range went {
		b.WriteString("\n- " + l.text)
	}
	return b.String()
}

// screen reads the screen of device id, opened with open, for the agent ctx carries, as a look that leaves it to
// whoever uses it. A screen that is changing can't always be read, so it is asked a few times. on is the id the
// device runs under. seen is for when the reading is told: only then is it its agent's look at what the user did.
func (s *Service) screen(ctx context.Context, id string, open func(context.Context, string) (device.Session, func(), error)) (lines []line, on string, seen func(), err error) {
	sess, release, err := open(ctx, id)
	if err != nil {
		return nil, "", nil, err
	}
	defer release()
	on = sess.Info().ID
	ctx, done, err := s.guard(ctx, on, "")
	if err != nil {
		return nil, "", nil, err
	}
	var els []device.Element
	for try := 0; ; try++ {
		if els, err = sess.UI(ctx); err == nil || try == 3 || pause(ctx, s.settle/2) != nil {
			break
		}
	}
	if err != nil {
		return nil, "", nil, err
	}
	return shows(els), on, func() { done(nil) }, nil
}

// told is the screen of device as an agent was last told it, and whether that agent was this one.
func (s *Service) told(device, agent string) (was []line, knew bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(device)
	return h.shown, h.shownTo == agent
}

// saw keeps lines as what agent was last told of device's screen.
func (s *Service) saw(device, agent string, lines []line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(device)
	h.shown, h.shownTo = lines, agent
}

// look is device_ui: the whole screen, which its agent is taken to know from then on.
func (s *Service) look(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct{ Device string }
	json.Unmarshal(args, &a)
	lines, on, seen, err := s.screen(ctx, a.Device, s.hub.Acquire)
	if err != nil {
		return nil, err
	}
	seen()
	u, _ := ctx.Value(useKey{}).(*use)
	s.saw(on, u.agent.ID, lines)
	return whole(lines), nil
}

// after is what an agent's act changed on device's screen once it had settle to change: the look the agent would
// otherwise spend a turn on. An agent that didn't get what it was last told is told the whole screen.
func (s *Service) after(ctx context.Context, a Agent, device string, untold bool) string {
	ctx = context.WithValue(ctx, useKey{}, &use{agent: a, tool: "device_ui"})
	var lines, was []line
	var on string
	var seen func()
	var knew bool
	err := pause(ctx, s.settle)
	for try := 0; err == nil; try++ {
		// Only while it runs: a device turned off since the act stays off.
		if lines, on, seen, err = s.screen(ctx, device, s.hub.Running); err != nil {
			break
		}
		was, knew = s.told(on, a.ID)
		// A screen that says nothing new may not have begun to change, or is between two screens, which can be read
		// as its frames alone: it is read twice more. With nothing told before, there is nothing to wait for.
		if try == 2 || len(was) == 0 || fresh(was, lines) {
			break
		}
		err = pause(ctx, s.settle/2)
	}
	if err != nil {
		return "The screen couldn't be read: " + err.Error()
	}
	seen()
	s.saw(on, a.ID, lines)
	if knew && !untold {
		return changed(was, lines)
	}
	return "The screen now:\n" + whole(lines)
}

// fresh is whether now has a line that says something and that was hadn't.
func fresh(was, now []line) bool {
	came, _ := apart(was, now)
	return slices.ContainsFunc(came, func(l line) bool { return l.says })
}

// meant is the device a call that names none is for: the running one its agent uses on this machine, else the only
// one running here.
func (s *Service) meant(ctx context.Context, agent string) (device.Info, error) {
	list, _ := s.hub.List(ctx)
	var running, mine []device.Info
	s.mu.Lock()
	for _, d := range list {
		if !d.Booted {
			continue
		}
		running = append(running, d)
		if s.held(d.ID).agent.ID == agent {
			mine = append(mine, d)
		}
	}
	s.mu.Unlock()
	if len(mine) == 1 {
		running = mine
	}
	switch len(running) {
	case 0:
		return device.Info{}, errors.New("No device is running. Pass one from device_list to start it")
	case 1:
		return running[0], nil
	}
	names := make([]string, len(running))
	for i, d := range running {
		names[i] = fmt.Sprintf("%s (%s)", d.Name, d.ID)
	}
	return device.Info{}, errors.New("Several devices are running. Pass device: " + strings.Join(names, ", "))
}

// naming is args with id as the device they name.
func naming(args json.RawMessage, id string) (json.RawMessage, error) {
	var all map[string]json.RawMessage
	if len(args) > 0 {
		if err := json.Unmarshal(args, &all); err != nil {
			return nil, err
		}
	}
	if all == nil {
		all = map[string]json.RawMessage{}
	}
	all["device"], _ = json.Marshal(id)
	return json.Marshal(all)
}
