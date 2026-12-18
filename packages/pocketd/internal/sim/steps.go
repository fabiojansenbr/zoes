package sim

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"pocketd/internal/device"
)

// Step is one thing a test does. A tap is on what was there and not on a place, so it works where the screen is another
// size; the point is for what has no name.
type Step struct {
	// Do is the kind of an act, or scroll, open, url, shot, which keeps the screen, or see, which only looks for On.
	Do        string  `json:"do"`
	On        *Target `json:"on,omitempty"`
	X         float64 `json:"x,omitempty"`
	Y         float64 `json:"y,omitempty"`
	X2        float64 `json:"x2,omitempty"`
	Y2        float64 `json:"y2,omitempty"`
	Scale     float64 `json:"scale,omitempty"`
	Text      string  `json:"text,omitempty"`
	Key       string  `json:"key,omitempty"`
	Orient    string  `json:"orient,omitempty"`
	Direction string  `json:"direction,omitempty"`
	// Say is the step in words.
	Say string `json:"say"`
}

func (st Step) named() string {
	if st.On != nil {
		return clip(cmp.Or(st.On.Label, st.On.Value, st.On.ID, st.On.Role))
	}
	return fmt.Sprintf("%.2f, %.2f", st.X, st.Y)
}

// words says st for the page and for agents. What is typed in a field for secrets isn't told.
func (st Step) words() string {
	switch st.Do {
	case "tap":
		return "Tap " + st.named()
	case "hold":
		return "Hold " + st.named()
	case "double_tap":
		return "Double-tap " + st.named()
	case "drag":
		return "Drag " + st.named()
	case "pinch":
		if st.Scale < 1 {
			return "Pinch " + st.named()
		}
		return "Zoom in on " + st.named()
	case "see":
		return "See " + st.named()
	case "type":
		if st.On != nil && strings.Contains(st.On.Role, "secure") {
			return "Type a secret"
		}
		return "Type “" + clip(st.Text) + "”"
	case "scroll":
		return "Scroll " + st.Direction
	case "swipe":
		dx, dy := st.X2-st.X, st.Y2-st.Y
		way := "right"
		switch {
		case math.Abs(dy) > math.Abs(dx) && dy < 0:
			way = "up"
		case math.Abs(dy) > math.Abs(dx):
			way = "down"
		case dx < 0:
			way = "left"
		}
		return "Swipe " + way
	case "key":
		return "Press " + st.Key
	case "rotate":
		if st.Orient == "portrait" {
			return "Turn to portrait"
		}
		return "Turn to landscape"
	case "shot":
		return "Take a screenshot"
	case "open", "url":
		return "Open " + clip(st.Text)
	}
	return st.Do
}

func targetOf(e device.Element) *Target {
	return &Target{ID: e.ID, Role: e.Role, Label: clip(e.Label), Value: clip(e.Value), X: round(e.X), Y: round(e.Y), W: round(e.W), H: round(e.H)}
}

// under is the thing a finger at x, y is meant for: the smallest there with a name. What fills the screen is no thing.
func under(els []device.Element, x, y float64) *Target {
	var best *device.Element
	for i, e := range els {
		if x < e.X || x > e.X+e.W || y < e.Y || y > e.Y+e.H || e.W*e.H > .5 || strings.TrimSpace(e.Label+e.Value+e.ID) == "" {
			continue
		}
		if best == nil || e.W*e.H < best.W*best.H {
			best = &els[i]
		}
	}
	if best == nil {
		return nil
	}
	return targetOf(*best)
}

// plainly is a text as two platforms, or two states of one screen, would write it alike.
func plainly(v string) string { return strings.ToLower(strings.Join(strings.Fields(v), " ")) }

// find is the element of seen that t is, however else the screen is laid out: the one that says the same, else the only
// one of its id. Of several the nearest to where t was.
func find(seen []Seen, t Target) (Seen, bool) {
	label, value := plainly(t.Label), plainly(t.Value)
	role := func(v string) string { return strings.ReplaceAll(v, " ", "") }
	var alike, same, ids []Seen
	for _, e := range seen {
		says := label != "" && plainly(e.Label) == label || label == "" && value != "" && (plainly(e.Value) == value || plainly(e.Label) == value)
		if says {
			alike = append(alike, e)
			if role(e.Role) == role(t.Role) {
				same = append(same, e)
			}
		}
		if t.ID != "" && e.ID == t.ID {
			ids = append(ids, e)
		}
	}
	from := same
	if len(from) == 0 {
		from = alike
	}
	if len(from) == 0 && len(ids) == 1 {
		from = ids
	}
	if len(from) == 0 {
		return Seen{}, false
	}
	far := func(e Seen) float64 { return math.Hypot(e.X-(t.X+t.W/2), e.Y-(t.Y+t.H/2)) }
	return slices.MinFunc(from, func(a, b Seen) int { return cmp.Compare(far(a), far(b)) }), true
}

// add puts st at the end of steps. Typing goes on in the same step, and a delete takes back a letter of it.
func add(steps []Step, st Step) []Step {
	if n := len(steps); n > 0 && steps[n-1].Do == "type" {
		last := steps[n-1]
		switch {
		case st.Do == "type":
			last.Text += st.Text
		case st.Do == "key" && st.Key == "delete" && last.Text != "":
			r := []rune(last.Text)
			if last.Text = string(r[:len(r)-1]); last.Text == "" {
				return steps[:n-1]
			}
		default:
			last.Do = ""
		}
		if last.Do != "" {
			last.Say = last.words()
			return append(slices.Clone(steps[:n-1]), last)
		}
	}
	if st.Do == "type" && st.On == nil {
		// The field is the last thing pressed.
		for _, p := range slices.Backward(steps) {
			if p.Do == "tap" {
				st.On = p.On
				break
			}
		}
	}
	st.Say = st.words()
	return append(slices.Clone(steps), st)
}
