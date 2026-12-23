package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"

	"pocketd/internal/mcp"
	"pocketd/internal/proto"
)

// settings is a Pixel showing what Android's Settings showed an emulator on the way from its home to Dark theme by
// search (testdata/settings, read off Android 16), the next screen each time it is tapped or typed into.
type settings struct {
	mu      sync.Mutex
	screens [][]device.Element
	at      int
	// midway are the screens read before the one it is at, as between two screens.
	midway [][]device.Element
	// unread is how many times the screen can't be read after those, as while it changes.
	unread int
}

var pixel = device.Info{ID: "emulator-5554", Name: "Pixel 9", Platform: device.Android, Kind: device.Emulator, OS: "16", Booted: true}

func settingsApp(t *testing.T) *settings {
	t.Helper()
	p := &settings{}
	for _, name := range []string{"home", "search", "results", "display", "dark"} {
		b, err := os.ReadFile(filepath.Join("testdata", "settings", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var els []device.Element
		if err := json.Unmarshal(b, &els); err != nil {
			t.Fatal(err)
		}
		p.screens = append(p.screens, els)
	}
	return p
}

func (p *settings) Platform() device.Platform                            { return device.Android }
func (p *settings) Available(context.Context) error                      { return nil }
func (p *settings) List(context.Context) ([]device.Info, error)          { return []device.Info{pixel}, nil }
func (p *settings) Open(context.Context, string) (device.Session, error) { return p, nil }
func (p *settings) Info() device.Info                                    { return pixel }
func (p *settings) Screen() device.Screen                                { return device.Screen{Width: 1170, Height: 2532} }
func (p *settings) Press(context.Context, device.Button) error           { return nil }
func (p *settings) Screenshot(ctx context.Context) ([]byte, error)       { return (&phone{}).Screenshot(ctx) }
func (p *settings) Close() error                                         { return nil }
func (p *settings) OpenStream(context.Context, device.StreamOptions) (device.Stream, error) {
	return nil, device.ErrUnsupported
}

func (p *settings) Touch(_ context.Context, t device.Touch) error {
	if t.Phase == device.Up {
		p.next()
	}
	return nil
}

func (p *settings) Type(context.Context, string) error {
	p.next()
	return nil
}

func (p *settings) next() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at = min(p.at+1, len(p.screens)-1)
}

func (p *settings) UI(context.Context) ([]device.Element, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.midway) > 0 {
		els := p.midway[0]
		p.midway = p.midway[1:]
		return els, nil
	}
	if p.unread > 0 {
		p.unread--
		return nil, errors.New("can't read the uiautomator dump: EOF")
	}
	return p.screens[p.at], nil
}

// shelf is the simulators a Mac has once Xcode is installed, none of them running.
type shelf struct{}

func (shelf) Platform() device.Platform       { return device.IOS }
func (shelf) Available(context.Context) error { return nil }
func (shelf) Open(context.Context, string) (device.Session, error) {
	return nil, device.ErrNotFound
}

func (shelf) List(context.Context) ([]device.Info, error) {
	var list []device.Info
	for i, name := range []string{"iPhone 17", "iPhone 17e", "iPhone 18 Pro", "iPhone 18 Pro Max", "iPhone Air", "iPad (A16)", "iPad Air 11-inch (M4)",
		"iPad Air 13-inch (M4)", "iPad mini (A17 Pro)", "iPad Pro 11-inch (M5)", "iPad Pro 13-inch (M5)", "iPhone 16e"} {
		id := fmt.Sprintf("%08X-4C1D-4E8B-9A6F-%012X", 0x5A0E0000+i*7919, 0xB1C2D3E4F5+i*104729)
		list = append(list, device.Info{ID: id, Name: name, Platform: device.IOS, Kind: device.Simulator, OS: "iOS 27.0"})
	}
	return list, nil
}

// chat is the one chat whose agent calls the tools.
type chat struct{ mcp.Host }

func (chat) SessionIn(string) (proto.AgentSummary, bool) {
	return proto.AgentSummary{ID: "a1", Title: "Dark theme"}, true
}

// agent is a chat's agent as its bill sees it: each call of a tool is a turn of the model, and the model reads what
// the tools answered, and the tools listed for it, on every turn after.
type agent struct {
	t       *testing.T
	k       *mcp.Toolkit
	turns   int
	answers map[string]int
}

func (a *agent) call(tool, args string) string {
	a.t.Helper()
	out, _ := a.k.Call(a.t.Context(), mcp.Grant{Terminal: "t1"}, tool, json.RawMessage(args))
	text := out["content"].([]map[string]any)[0]["text"].(string)
	if out["isError"] == true {
		a.t.Fatalf("%s %s: %s", tool, args, text)
	}
	a.turns++
	a.answers[tool] += len(text)
	return text
}

// toolsOf is the tools the session of terminal has, as tools/list sends them.
func toolsOf(t *testing.T, k *mcp.Toolkit, terminal string) (names []string, bytes int) {
	t.Helper()
	b, err := json.Marshal(k.List(terminal, false))
	if err != nil {
		t.Fatal(err)
	}
	var tools []struct{ Name string }
	if err := json.Unmarshal(b, &tools); err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names, len(b)
}

// darkTheme turns Dark theme on from Settings' search, with the fewest tool searches any agent makes. A careful agent
// makes sure of the screen after each thing it does, a lean one only where its next step depends on it.
func (a *agent) darkTheme(careful bool) {
	a.t.Helper()
	a.call("tool_search", `{"query":"simulator"}`)
	for _, tool := range []string{"device_list", "device_ui", "device_tap", "device_type", "device_release"} {
		if names, _ := toolsOf(a.t, a.k, "t1"); !slices.Contains(names, tool) {
			a.call("tool_search", `{"query":"`+tool+`"}`)
		}
	}
	const on = `"device":"emulator-5554"`
	a.call("device_list", `{}`)
	a.call("device_ui", `{`+on+`}`)
	for _, step := range []struct {
		tool, args, shows string
		nextNeedsIt       bool
	}{
		{"device_tap", `{` + on + `,"label":"Search Settings"}`, "Search settings", false},
		{"device_type", `{` + on + `,"text":"dark theme"}`, "Enable dark mode", true},
		{"device_tap", `{` + on + `,"x":0.32,"y":0.177}`, "Screen saver", true},
		{"device_tap", `{` + on + `,"id":"com.android.settings:id/switchWidget"}`, "Will never turn off automatically", true},
	} {
		out := a.call(step.tool, step.args)
		if !careful && !step.nextNeedsIt {
			continue
		}
		if !strings.Contains(out, step.shows) {
			out = a.call("device_ui", `{`+on+`}`)
		}
		if !strings.Contains(out, step.shows) {
			a.t.Fatalf("after %s %s the agent doesn't see %q in:\n%s", step.tool, step.args, step.shows, out)
		}
	}
	a.call("device_release", `{`+on+`}`)
}

func TestWhatTurningDarkThemeOnCostsAnAgent(t *testing.T) {
	for _, agentIs := range []string{"careful", "lean"} {
		t.Run(agentIs, func(t *testing.T) {
			s := serve(t.TempDir(), hub.New(shelf{}, settingsApp(t)))
			s.settle = 0
			t.Cleanup(func() { s.Close() })
			k := mcp.NewToolkit(chat{})
			k.Add(s.Tools()...)
			a := &agent{t: t, k: k, answers: map[string]int{}}
			a.darkTheme(agentIs == "careful")

			_, before := toolsOf(t, k, "another chat")
			_, after := toolsOf(t, k, "t1")
			tools, answered := after-before, 0
			var parts []string
			for tool, n := range a.answers {
				answered += n
				parts = append(parts, fmt.Sprintf("%s %d", tool, n))
			}
			sort.Strings(parts)
			t.Logf("%d turns, %d bytes answered, %d bytes of tools listed, about %d tokens read once", a.turns, answered, tools, (answered+tools)/4)
			t.Logf("bytes answered by tool: %s", strings.Join(parts, ", "))
			if a.turns > 8 || answered > 7000 || tools > 5000 {
				t.Errorf("an agent pays more than 8 turns, 7000 bytes of answers and 5000 of tools")
			}
		})
	}
}
