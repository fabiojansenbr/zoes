package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/device"
)

// The helper's input socket takes a tag and a JSON body in one binary message.
const (
	tagTouch  = 0x03
	tagButton = 0x04
	// tagTouches is two fingers at once.
	tagTouches = 0x05
	tagKey     = 0x06
	tagTurn    = 0x07
)

const (
	usageShift   = 225
	usageOption  = 226
	usageCommand = 227
)

// actWait is how long an act may take, keyWait how long a key stays down and how long the next one waits.
const actWait, keyWait = 30 * time.Second, 12 * time.Millisecond

type hid struct{ ws *websocket.Conn }

func (h hid) send(ctx context.Context, tag byte, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return h.ws.Write(ctx, websocket.MessageBinary, append([]byte{tag}, body...))
}

func (h hid) touch(ctx context.Context, p device.Phase, at ...device.Point) error {
	if len(at) == 2 {
		return h.send(ctx, tagTouches, map[string]any{"type": p, "x1": at[0].X, "y1": at[0].Y, "x2": at[1].X, "y2": at[1].Y})
	}
	return h.send(ctx, tagTouch, map[string]any{"type": p, "x": at[0].X, "y": at[0].Y})
}

func (h hid) key(ctx context.Context, usage int, with ...int) error {
	var err error
	for _, u := range with {
		err = errors.Join(err, h.send(ctx, tagKey, map[string]any{"type": "down", "usage": u}))
	}
	err = errors.Join(err, h.send(ctx, tagKey, map[string]any{"type": "down", "usage": usage}))
	wait(ctx, keyWait)
	err = errors.Join(err, h.send(ctx, tagKey, map[string]any{"type": "up", "usage": usage}))
	for _, u := range with {
		err = errors.Join(err, h.send(ctx, tagKey, map[string]any{"type": "up", "usage": u}))
	}
	wait(ctx, keyWait)
	return err
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

var usages = map[string]int{"enter": 40, "escape": 41, "delete": 42, "tab": 43, "right": 79, "left": 80, "down": 81, "up": 82}

func (m *mac) Act(ctx context.Context, udid string, a device.Act) error {
	port, ok := m.port(udid)
	if !ok {
		return errors.New("This simulator isn't started")
	}
	ctx, cancel := context.WithTimeout(ctx, actWait)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, fmt.Sprintf("ws://127.0.0.1:%d/helper/%s/ws", port, udid), nil)
	if err != nil {
		return err
	}
	ws.SetReadLimit(1 << 20)
	h := hid{ws}
	err = m.act(ctx, h, held(ctx, port, udid), udid, a)
	// The close waits for the helper to have read what came before it; how it answers changes nothing.
	_ = ws.Close(websocket.StatusNormalClosure, "")
	return err
}

func (m *mac) act(ctx context.Context, h hid, turn turn, udid string, a device.Act) error {
	if slices.Contains(device.Touches, a.Kind) {
		return device.Gesture(ctx, a, func(ctx context.Context, p device.Phase, at ...device.Point) error {
			if turn != upright {
				for i := range at {
					at[i].X, at[i].Y = turn.toPanel(at[i].X, at[i].Y)
				}
			}
			return h.touch(ctx, p, at...)
		})
	}
	switch a.Kind {
	case "type":
		return m.enter(ctx, h, udid, a.Text)
	case "key":
		if usage, ok := usages[a.Key]; ok {
			return h.key(ctx, usage)
		}
		if a.Key == "home" {
			return h.send(ctx, tagButton, map[string]any{"button": "home"})
		}
		return fmt.Errorf("An iOS Simulator has no %s key", a.Key)
	case "rotate":
		return h.send(ctx, tagTurn, map[string]any{"orientation": a.Orient})
	}
	return device.ErrUnsupported
}

// enter types text where the cursor is, or pastes it when a US keyboard lacks one of its characters or it is too long
// to type in an act's time.
func (m *mac) enter(ctx context.Context, h hid, udid, text string) error {
	strokes, ok := typable(text)
	if !ok {
		if err := m.copy(ctx, udid, text); err != nil {
			return err
		}
		return h.key(ctx, 25, usageCommand) // ⌘V
	}
	for _, k := range strokes {
		var with []int
		if k.shift {
			with = append(with, usageShift)
		}
		if k.option {
			with = append(with, usageOption)
		}
		if err := h.key(ctx, k.usage, with...); err != nil {
			return err
		}
	}
	return nil
}

func (m *mac) copy(ctx context.Context, udid, text string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/xcrun", "simctl", "pbcopy", udid)
	// simctl takes what it is given for MacRoman where no locale says otherwise, as in a launchd job.
	cmd.Env = append(m.env(), "LC_ALL=en_US.UTF-8")
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		// It crashes outside the Mac's graphical session, as under a pocketd started over SSH.
		return errors.New("This Mac's simctl couldn't paste. Text that is long or outside a US keyboard needs Zoes to run in the Mac's graphical session")
	}
	return nil
}

type stroke struct {
	usage         int
	shift, option bool
}

// accents are the marks a US keyboard types with Option and a key, before the letter that takes them. Pasted instead, a
// letter comes with spaces around it, which iOS adds to a word.
var accents = []struct {
	usage        int
	plain, typed string
}{
	{8, "aeiouAEIOU", "áéíóúÁÉÍÓÚ"},
	{53, "aeiouAEIOU", "àèìòùÀÈÌÒÙ"},
	{12, "aeiouAEIOU", "âêîôûÂÊÎÔÛ"},
	{17, "anoANO", "ãñõÃÑÕ"},
	{24, "aeiouAEIOU", "äëïöüÄËÏÖÜ"},
}

func accented(r rune) (strokes []stroke, ok bool) {
	if r == 'ç' || r == 'Ç' {
		return []stroke{{6, r == 'Ç', true}}, true
	}
	for _, a := range accents {
		if i := slices.Index([]rune(a.typed), r); i >= 0 {
			letter, _ := typed(a.plain[i : i+1])
			return append([]stroke{{a.usage, false, true}}, letter...), true
		}
	}
	return nil, false
}

// typable is typed for text an act has the time to type. Each key takes its two waits at the least, so typing more
// than fit would stop at the act's end with part of the text in the field.
func typable(text string) ([]stroke, bool) {
	strokes, ok := typed(text)
	if !ok || time.Duration(len(strokes))*2*keyWait >= actWait {
		return nil, false
	}
	return strokes, true
}

// typed is text as presses of a US keyboard; false when a character isn't on it.
func typed(text string) ([]stroke, bool) {
	const plain, shifted = "1234567890\n\x00\x00\t -=[]\\\x00;'`,./", "!@#$%^&*()\x00\x00\x00\x00\x00_+{}|\x00:\"~<>?"
	out := make([]stroke, 0, len(text))
	for _, r := range text {
		switch {
		case r > '~':
			strokes, ok := accented(r)
			if !ok {
				return nil, false
			}
			out = append(out, strokes...)
		case r == 0:
			return nil, false
		case r >= 'a' && r <= 'z':
			out = append(out, stroke{usage: 4 + int(r-'a')})
		case r >= 'A' && r <= 'Z':
			out = append(out, stroke{usage: 4 + int(r-'A'), shift: true})
		case strings.ContainsRune(plain, r):
			out = append(out, stroke{usage: 30 + strings.IndexRune(plain, r)})
		case strings.ContainsRune(shifted, r):
			out = append(out, stroke{usage: 30 + strings.IndexRune(shifted, r), shift: true})
		default:
			return nil, false
		}
	}
	return out, true
}
