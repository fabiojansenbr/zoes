package sim

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"

	"pocketd/internal/mcp"
	"pocketd/internal/proto"
)

func does(t *testing.T, s *Service, agent, tool, args string) string {
	t.Helper()
	i := slices.IndexFunc(s.Tools(), func(m mcp.Tool) bool { return m.Name == tool })
	out, err := s.Tools()[i].Run(t.Context(), &mcp.Call{Host: &agentHost{}, Args: json.RawMessage(args), Caller: proto.AgentSummary{ID: agent, Title: "Chat " + agent}})
	if err != nil {
		t.Fatalf("%s %s: %v", tool, args, err)
	}
	return out.(string)
}

// onSettings is a machine whose one device is at the home of Android's Settings.
func onSettings(t *testing.T) (*Service, *settings) {
	t.Helper()
	p := settingsApp(t)
	s := serve(t.TempDir(), hub.New(p))
	s.settle = 0
	t.Cleanup(func() { s.Close() })
	return s, p
}

func TestAScreenIsReadAsWhatSaysSomethingOnItOrHasAnIdOfItsOwn(t *testing.T) {
	at := func(x, y, w, h float64) device.Rect { return device.Rect{X: x, Y: y, W: w, H: h} }
	got := whole(shows([]device.Element{
		{Type: "android.widget.FrameLayout", ID: "app:id/content", Enabled: true, Frame: at(0, 0, 1, 1)},
		{Type: "android.widget.LinearLayout", ID: "app:id/row", Enabled: true, Frame: at(0, .1, 1, .1)},
		{Type: "android.widget.ImageView", Enabled: true, Frame: at(0, .1, .1, .1)},
		{Type: "android.widget.TextView", Label: "Wi-Fi", ID: "android:id/title", Enabled: true, Frame: at(.2, .1, .4, .1)},
		{Type: "android.widget.ImageButton", ID: "app:id/delete", Enabled: true, Frame: at(.8, .1, .2, .1)},
		{Type: "android.widget.LinearLayout", ID: "app:id/row", Enabled: true, Frame: at(0, .2, 1, .1)},
		{Type: "android.widget.TextView", Label: "Edit", ID: "android:id/title", Value: "edit", Enabled: true, Frame: at(.2, .2, .4, .1)},
		{Type: "android.widget.ImageButton", ID: "app:id/delete", Enabled: true, Frame: at(.8, .2, .2, .1)},
		{Type: "android.widget.Button", Label: "Edit", ID: "app:id/edit_name", Frame: at(.6, .3, .2, .1)},
		{Type: "android.widget.FrameLayout", ID: "app:id/banner", Enabled: true, Frame: at(0, .7, 1, .1)},
		{Type: "android.widget.ImageView", Enabled: true, Frame: at(0, .7, 1, .1)},
		{Type: "TextField", Value: "ada@example.com", Enabled: true, Frame: at(0, .5, 1, .1)},
	}))
	want := `TextView "Wi-Fi" at 0.40,0.15
ImageButton id=app:id/delete at 0.90,0.15
TextView "Edit" at 0.40,0.25
ImageButton id=app:id/delete at 0.90,0.25
Button "Edit" id=app:id/edit_name disabled at 0.70,0.35
FrameLayout id=app:id/banner at 0.50,0.75
TextField value="ada@example.com" at 0.50,0.55`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := whole(shows([]device.Element{{Type: "TextField", ID: "email", Value: "ada@example.com", Enabled: true}})); got != `TextField id=email value="ada@example.com" at 0.00,0.00` {
		t.Errorf("a field with no label and an id reads %s", got)
	}
}

func TestAScreenOfSettingsReadsAsAFractionOfItsElements(t *testing.T) {
	_, p := onSettings(t)
	for i, most := range []int{29, 5, 22, 21, 21} {
		if got := shows(p.screens[i]); len(got) > most || len(got) < 3 {
			t.Errorf("screen %d of %d elements reads as %d lines, want at most %d:\n%s", i, len(p.screens[i]), len(got), most, whole(got))
		}
	}
}

func TestAnAgentIsToldWhatItDidChangedOnTheScreen(t *testing.T) {
	s, _ := onSettings(t)
	if got := does(t, s, "a", "device_ui", `{}`); !strings.HasPrefix(got, "ImageView id=com.android.settings:id/imageView at 0.13,0.11\nTextView \"Search Settings\" at 0.37,0.11\n") {
		t.Fatal(got)
	}
	if got := does(t, s, "a", "device_tap", `{"label":"Search Settings"}`); !strings.HasPrefix(got, "Tapped at x=0.375 y=0.106\nThe screen now:\n") || !strings.Contains(got, `EditText "Search settings"`) {
		t.Fatal(got)
	}
	does(t, s, "a", "device_type", `{"text":"dark theme"}`)
	does(t, s, "a", "device_tap", `{"x":0.32,"y":0.177}`)
	want := "Tapped at x=0.892 y=0.625\nChanged on the screen:\n+ TextView \"Will never turn off automatically\" at 0.31,0.64\n- TextView \"Will turn on when Bedtime starts\" at 0.32,0.64"
	if got := does(t, s, "a", "device_tap", `{"id":"com.android.settings:id/switchWidget"}`); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := does(t, s, "a", "device_tap", `{"x":0.5,"y":0.02}`); got != "Tapped at x=0.500 y=0.020\nThe screen didn't change." {
		t.Fatal(got)
	}
}

func TestAnAgentIsToldAllOfAScreenItWasntToldBefore(t *testing.T) {
	s, _ := onSettings(t)
	if got := does(t, s, "a", "device_press", home); !strings.HasPrefix(got, "Pressed home\nThe screen now:\nImageView id=com.android.settings:id/imageView") {
		t.Fatal(got)
	}
	if got := does(t, s, "a", "device_press", home); got != "Pressed home\nThe screen didn't change." {
		t.Fatal(got)
	}
	does(t, s, "b", "device_ui", `{}`)
	if got := does(t, s, "a", "device_press", home); !strings.HasPrefix(got, "Pressed home\nThe screen now:\n") {
		t.Fatalf("after another chat read the screen: %s", got)
	}
	does(t, s, "a", "device_release", `{}`)
	if got := does(t, s, "a", "device_press", home); !strings.HasPrefix(got, "Pressed home\nThe screen now:\n") {
		t.Fatalf("after letting the device go: %s", got)
	}
}

func TestAScreenThatCantBeReadYetIsAskedAgain(t *testing.T) {
	s, p := onSettings(t)
	p.unread = 3
	if got := does(t, s, "a", "device_ui", `{}`); !strings.Contains(got, `"Search Settings"`) {
		t.Fatal(got)
	}
	p.unread = 9
	if got := does(t, s, "a", "device_press", home); got != "Pressed home\nThe screen couldn't be read: can't read the uiautomator dump: EOF" {
		t.Fatal(got)
	}
	p.unread = 0
	does(t, s, "a", "device_ui", `{}`)
	p.midway, p.unread = [][]device.Element{p.screens[0]}, 4
	if got := does(t, s, "a", "device_press", home); got != "Pressed home\nThe screen couldn't be read: can't read the uiautomator dump: EOF" {
		t.Fatalf("with the screen read once and then not again: %s", got)
	}
}

func TestOnlyAScreenItIsToldIsAnAgentsLookAtWhatTheUserDid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := settingsApp(t)
		s := serve(t.TempDir(), hub.New(p))
		defer s.Close()
		does(t, s, "a", "device_ui", `{}`)
		userUsesItSoon := func() {
			time.Sleep(s.settle / 2)
			s.touched(pixel.ID)
		}
		p.midway, p.unread = [][]device.Element{p.screens[0]}, 4
		go userUsesItSoon()
		if got := does(t, s, "a", "device_press", home); !strings.Contains(got, "The screen couldn't be read") {
			t.Fatal(got)
		}
		refused(t, ask(s, "a", "device_press", home), "since you last looked")
		does(t, s, "a", "device_ui", `{}`)
		go userUsesItSoon()
		does(t, s, "a", "device_press", home)
		ok(t, ask(s, "a", "device_press", home))
	})
}

func TestAScreenBetweenTwoIsAskedAgainForWhatAnActChanged(t *testing.T) {
	s, p := onSettings(t)
	p.midway = make([][]device.Element, 3)
	if got := does(t, s, "a", "device_press", home); got != "Pressed home\nThe screen now:\nNothing on the screen says what it is." || len(p.midway) != 2 {
		t.Fatalf("a screen that never said anything, with %d reads of it left: %s", len(p.midway), got)
	}
	p.midway = nil
	does(t, s, "a", "device_ui", `{}`)
	frames := slices.Clone(p.screens[0])
	for i := range frames {
		frames[i].Label, frames[i].Value = "", ""
	}
	p.midway = [][]device.Element{nil, frames}
	if got := does(t, s, "a", "device_tap", `{"x":0.375,"y":0.106}`); !strings.Contains(got, `EditText "Search settings"`) {
		t.Fatal(got)
	}
	ok(t, ask(s, "a", "device_screenshot", `{}`))
	p.midway = [][]device.Element{p.screens[1]}
	if got := does(t, s, "a", "device_type", `{"text":"dark theme"}`); !strings.Contains(got, "The screen now:\n") || !strings.Contains(got, `"Choose theme"`) {
		t.Fatal(got)
	}
}

func TestWhatZoesDoesToADeviceItselfIsntAnsweredWithTheScreen(t *testing.T) {
	s, _ := onSettings(t)
	out, err := s.act(t.Context(), Agent{ID: "test-1", Test: true}, "", "device_tap", pixel.ID, map[string]any{"x": .5, "y": .5})
	if err != nil || out != "Tapped at x=0.500 y=0.500" {
		t.Fatalf("%v %v", out, err)
	}
}

func TestACallThatNamesNoDeviceIsForTheOneItsAgentUses(t *testing.T) {
	p := &phones{list: []device.Info{{ID: "U1", Name: "Pixel", Platform: device.Android, Booted: true}, {ID: "U2", Name: "Fold", Platform: device.Android, Booted: true}}, pressed: make(chan string, 8)}
	s := serve(t.TempDir(), hub.New(p))
	s.settle = 0
	t.Cleanup(func() { s.Close() })
	refused(t, ask(s, "a", "device_press", home), "Several devices are running. Pass device: Pixel (U1), Fold (U2)")
	ok(t, ask(s, "a", "device_press", `{"device":"U2","button":"home"}`))
	ok(t, ask(s, "a", "device_press", home))
	if first, second := <-p.pressed, <-p.pressed; first != "U2 home" || second != "U2 home" {
		t.Fatalf("pressed %q then %q", first, second)
	}
	refused(t, ask(s, "b", "device_ui", `{}`), "Several devices are running")
	s.idleAfter = time.Nanosecond
	refused(t, ask(s, "a", "device_press", home), "Several devices are running")
	s.idleAfter = idleAfter
	p.list = p.list[:1]
	ok(t, ask(s, "a", "device_press", home))
	if got := <-p.pressed; got != "U1 home" {
		t.Fatalf("with the device its agent used gone, pressed %q", got)
	}
	p.list = nil
	refused(t, ask(s, "b", "device_ui", `{}`), "No device is running")
}

func TestAnActThatNamesNoDeviceGoesIntoTheRecordingOfTheDeviceItIsOn(t *testing.T) {
	p := &phones{list: []device.Info{{ID: "U1", Name: "Pixel", Platform: device.Android, Booted: true}, {ID: "U2", Name: "Fold", Platform: device.Android, Booted: true}}, pressed: make(chan string, 8)}
	s := serve(t.TempDir(), hub.New(p))
	s.settle = 0
	t.Cleanup(func() {
		for _, r := range s.tests.recs {
			r.stop()
		}
		s.Close()
	})
	ok(t, testDo(t, s, "record", onPixel()))
	ok(t, ask(s, "a", "device_press", `{"device":"U2","button":"home"}`))
	ok(t, ask(s, "a", "device_press", home))
	if got := steps(s, "U1"); len(got) != 0 {
		t.Fatalf("the Pixel's recording took what was done to the Fold: %q", got)
	}
	ok(t, ask(s, "b", "device_press", `{"device":"U1","button":"home"}`))
	ok(t, ask(s, "b", "device_press", home))
	if got := steps(s, "U1"); len(got) != 2 {
		t.Fatalf("the Pixel's recording took %q of the two presses on it", got)
	}
}

// avd is an emulator, which lists as avd:Pixel while off and by the port it got once it runs.
type avd struct {
	*phones
	on atomic.Bool
}

func (a *avd) List(context.Context) ([]device.Info, error) {
	d := device.Info{ID: "avd:Pixel", Name: "Pixel", Platform: device.Android, Kind: device.Emulator}
	if a.on.Load() {
		d.ID, d.Booted = "emulator-5554", true
	}
	return []device.Info{d}, nil
}

func (a *avd) Open(ctx context.Context, _ string) (device.Session, error) {
	a.on.Store(true)
	return a.phones.Open(ctx, "emulator-5554")
}

func TestAnActThatNamesNoDeviceGoesIntoARecordingBegunWhileItsDeviceWasOff(t *testing.T) {
	s := serve(t.TempDir(), hub.New(&avd{phones: &phones{pressed: make(chan string, 8)}}))
	s.settle = 0
	t.Cleanup(func() {
		for _, r := range s.tests.recs {
			r.stop()
		}
		s.Close()
	})
	ok(t, ask(s, "a", "device_test_record", `{"device":"avd:Pixel","action":"start"}`))
	ok(t, ask(s, "a", "device_press", home))
	if got := steps(s, "avd:Pixel"); len(got) != 1 {
		t.Fatalf("the recording has %q, want the one press", got)
	}
}

// simulator is one that any use turns on and Shutdown turns off.
type simulator struct {
	*phones
	on atomic.Bool
}

func (p *simulator) Platform() device.Platform { return device.IOS }

func (p *simulator) List(context.Context) ([]device.Info, error) {
	return []device.Info{{ID: "U1", Name: "iPhone", Platform: device.IOS, Kind: device.Simulator, Booted: p.on.Load()}}, nil
}

func (p *simulator) Open(ctx context.Context, id string) (device.Session, error) {
	p.on.Store(true)
	return p.phones.Open(ctx, id)
}

func (p *simulator) Shutdown(context.Context, string) error {
	p.on.Store(false)
	return nil
}

func TestAnActsAnswerLeavesOffADeviceTurnedOffSinceTheAct(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &simulator{phones: &phones{pressed: make(chan string, 8)}}
		s := serve(t.TempDir(), hub.New(p))
		defer s.Close()
		go func() {
			time.Sleep(s.settle / 2)
			s.hub.Shutdown(context.Background(), "U1")
		}()
		if got := does(t, s, "a", "device_press", `{"device":"U1","button":"home"}`); !strings.HasPrefix(got, "Pressed home\nThe screen couldn't be read: ") || p.on.Load() {
			t.Fatalf("on again: %v, told %s", p.on.Load(), got)
		}
	})
}

func TestAnAgentsStepIsRecordedBeforeItIsToldTheScreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, _ := shops(t)
		s.settle = settle
		ok(t, testDo(t, s, "record", onPixel()))
		time.Sleep(10 * time.Second)
		told := make(chan error, 1)
		go func() { told <- ask(s, "a", "device_tap", `{"device":"U1","x":0.5,"y":0.13}`) }()
		time.Sleep(settle / 2)
		if got := steps(s, "U1"); len(got) != 1 || len(told) != 0 {
			t.Fatalf("while its agent waits for the screen, the recording has %q", got)
		}
		ok(t, <-told)
	})
}

func TestAnAgentThatTookAPictureIsToldTheWholeScreenNext(t *testing.T) {
	s, _ := desk(t)
	const all = "Pressed home\nThe screen now:\nbutton \"Save\" at 0.00,0.00"
	if got := does(t, s, "a", "device_press", home); got != all {
		t.Fatal(got)
	}
	if got := does(t, s, "a", "device_press", home); got != "Pressed home\nThe screen didn't change." {
		t.Fatal(got)
	}
	ok(t, ask(s, "a", "device_screenshot", `{}`))
	if got := does(t, s, "a", "device_press", home); got != all {
		t.Fatal(got)
	}
}

func TestAnActOnALinkedMachinesDeviceIsToldWhatItChangedThere(t *testing.T) {
	s, _, _ := here(t)
	if got := does(t, s, "a", "device_press", `{"device":"mac~U1","button":"home"}`); got != "Pressed home\nThe screen now:\nbutton \"Save\" at 0.00,0.00" {
		t.Fatal(got)
	}
	if got := does(t, s, "a", "device_press", `{"device":"mac~U1","button":"home"}`); got != "Pressed home\nThe screen didn't change." {
		t.Fatal(got)
	}
}

func TestAnAgentThatMissedALinkedMachinesAnswerIsToldTheWholeScreenNext(t *testing.T) {
	s, l, _ := here(t)
	const press, all = `{"device":"mac~U1","button":"home"}`, "Pressed home\nThe screen now:\nbutton \"Save\" at 0.00,0.00"
	if got := does(t, s, "a", "device_press", press); got != all {
		t.Fatal(got)
	}
	s.linkedTo("mac").http.CloseIdleConnections()
	l.dial = func(string) (net.Conn, error) { return nil, errors.New("gone") }
	if got := s.changes(t.Context(), Agent{ID: "a"}, "mac~U1", "Pressed home"); got != "Pressed home" {
		t.Fatal(got)
	}
	l.to["mac"].after(t.Context(), Agent{ID: "a"}, "U1", false)
	l.dial = nil
	if got := does(t, s, "a", "device_press", press); got != all {
		t.Fatalf("after an answer that didn't arrive: %s", got)
	}
	if got := does(t, s, "a", "device_press", press); got != "Pressed home\nThe screen didn't change." {
		t.Fatal(got)
	}
	s.linkedTo("mac").http.CloseIdleConnections()
	l.dial = func(string) (net.Conn, error) { return nil, errors.New("gone") }
	refused(t, ask(s, "a", "device_ui", `{"device":"mac~U1"}`), "")
	l.dial = nil
	if got := does(t, s, "a", "device_press", press); got != all {
		t.Fatalf("after a look whose answer didn't arrive: %s", got)
	}
}

func TestWhatACallThatEndedWasToldIsntKeptAsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := settingsApp(t)
		s := serve(t.TempDir(), hub.New(p))
		defer s.Close()
		does(t, s, "a", "device_ui", `{}`)
		frames := slices.Clone(p.screens[0])
		for i := range frames {
			frames[i].Label, frames[i].Value = "", ""
		}
		p.midway = [][]device.Element{frames}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			time.Sleep(s.settle + s.settle/4)
			cancel()
		}()
		i := slices.IndexFunc(s.Tools(), func(m mcp.Tool) bool { return m.Name == "device_press" })
		s.Tools()[i].Run(ctx, &mcp.Call{Host: &agentHost{}, Args: json.RawMessage(home), Caller: proto.AgentSummary{ID: "a", Title: "Chat a"}})
		if got := does(t, s, "a", "device_press", home); got != "Pressed home\nThe screen didn't change." {
			t.Fatal(got)
		}
	})
}

func TestDevicesAreListedForAnAgentALineEach(t *testing.T) {
	got := roster([]placed{
		{Info: device.Info{ID: "emulator-5554", Name: "Pixel 9", Platform: device.Android, Kind: device.Emulator, OS: "16", Booted: true}, UsedBy: &Agent{ID: "b"}},
		{Info: device.Info{ID: "avd:Tablet", Name: "Tablet", Platform: device.Android, Kind: device.Emulator}},
		{Info: device.Info{ID: "mac~U1", Name: "iPhone 17", Platform: device.IOS, Kind: device.Simulator, OS: "iOS 27.0", Booted: true}, Machine: "mac", UsedBy: &Agent{ID: "a", Title: "Fix login"}},
		{Info: device.Info{ID: "mac~U2", Name: "iPad", Platform: device.IOS, Kind: device.Simulator}, Machine: "mac"},
	}, []hub.Problem{{Platform: device.IOS, Message: "idb_companion isn't installed"}}, []Machine{{ID: "mac", Name: "Mac mini"}, {ID: "pc", Name: "Tower", Error: "That machine didn't answer in time"}})
	want := `Running:
emulator-5554: Pixel 9, Android 16 emulator, used by the chat "New chat"
mac~U1: iPhone 17, iOS 27.0 simulator, on Mac mini, used by the chat "Fix login"
Off, started by using one:
avd:Tablet: Tablet, Android emulator
mac~U2: iPad, simulator, on Mac mini
No ios devices: idb_companion isn't installed
Tower: That machine didn't answer in time`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := roster(nil, nil, nil); got != "No devices." {
		t.Fatal(got)
	}
}

func TestOneSearchForADeviceListsTheToolsThatDriveOne(t *testing.T) {
	s, _ := onSettings(t)
	found := func(query string) (found []string) {
		k := mcp.NewToolkit(chat{})
		k.Add(s.Tools()...)
		k.Call(context.Background(), mcp.Grant{Terminal: "t1"}, "tool_search", json.RawMessage(`{"query":"`+query+`"}`))
		names, _ := toolsOf(t, k, "t1")
		for _, name := range names {
			if strings.HasPrefix(name, "device_") {
				found = append(found, name)
			}
		}
		return found
	}
	for _, query := range []string{"simulator", "ios simulators", "android emulator", "device", "phone"} {
		if got := found(query); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(everyday))) {
			t.Errorf("a search for %q lists %v", query, got)
		}
	}
	for query, tool := range map[string]string{
		"shutdown ios simulator device":     "device_shutdown",
		"rotate the iphone simulator":       "device_rotate",
		"ios simulator logs":                "device_logs",
		"turn an emulator off":              "device_shutdown",
		"change the text size on an iphone": "device_settings",
		"read what an app logged":           "device_logs",
	} {
		if !slices.Contains(found(query), tool) {
			t.Errorf("a search for %q doesn't list %s", query, tool)
		}
	}
}
