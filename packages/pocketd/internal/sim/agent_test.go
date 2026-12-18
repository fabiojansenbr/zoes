package sim

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pocketd/internal/device"
)

var claude = Agent{ID: "a1", Name: "Claude", Title: "Fix login"}

func do(t *testing.T, s *Service, host, verb string, ask Ask) error {
	t.Helper()
	var out json.RawMessage
	return s.Do(t.Context(), host, verb, ask, &out)
}

func TestAnAgentUsesADeviceTheSameWayHereAndOnAnotherMachine(t *testing.T) {
	here, android, iphone := two(t)
	for _, c := range []struct {
		host string
		on   *phone
	}{{"", android}, {"mac", iphone}} {
		ask := Ask{Agent: claude, UDID: c.on.udid}
		if err := do(t, here, c.host, "open", ask); err != nil {
			t.Fatalf("open on %q: %v", c.host, err)
		}
		var snap Snapshot
		if err := here.Do(t.Context(), c.host, "snapshot", ask, &snap); err != nil {
			t.Fatal(err)
		}
		if len(snap.Elements) != 2 || snap.Elements[0] != (Seen{Ref: "e1", Role: "button", Label: "Sign in", X: .5, Y: .55}) {
			t.Fatalf("saw %+v", snap)
		}
		tap, fill := ask, ask
		tap.Ref, tap.Act = "e1", device.Act{Kind: "tap"}
		fill.Ref, fill.Act = "e2", device.Act{Kind: "type", Text: "me"}
		for _, a := range []Ask{tap, fill} {
			if err := do(t, here, c.host, "act", a); err != nil {
				t.Fatal(err)
			}
		}
		if got := c.on.done(); got != "start | tap [0.5,0.55] | tap [0.5,0.25] me | type [0.5,0.25] me" {
			t.Errorf("on %q: %s", c.host, got)
		}
	}
}

func TestARemoteScreenshotIsKeptHereWhereTheChatCanReadIt(t *testing.T) {
	here, _, iphone := two(t)
	ask := Ask{Agent: claude, UDID: iphone.udid}
	if err := do(t, here, "mac", "open", ask); err != nil {
		t.Fatal(err)
	}
	path, err := here.Screenshot(t.Context(), "mac", ask)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "picture of "+iphone.udid || filepath.Dir(path) != here.shots() {
		t.Fatalf("%s holds %q", path, b)
	}
	// The page's own button does the same.
	w := get(here, "POST", here.Path()+"at/mac/api/screenshot", `{"udid":"`+iphone.udid+`"}`)
	var shot Shot
	json.Unmarshal(w.Body.Bytes(), &shot)
	if w.Code != 200 || filepath.Dir(shot.Path) != here.shots() {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestTheUserSteppingInStopsTheAgentUntilItLooksAgain(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid, Act: device.Act{Kind: "tap", X: .5, Y: .5}}
	step := func(what string) {
		if w := get(s, "POST", s.Path()+"api/hold", `{"udid":"avd:pixel","value":"`+what+`"}`); w.Code != 200 {
			t.Fatalf("%s: %d", what, w.Code)
		}
	}
	want := func(verb string, err error) {
		t.Helper()
		if got := do(t, s, "", verb, ask); (got == nil) != (err == nil) || err != nil && got.Error() != err.Error() {
			t.Errorf("%s: %v, want %v", verb, got, err)
		}
	}
	want("act", errNotHeld)
	want("open", nil)
	want("act", nil)
	step("touch")
	want("act", errStepped)
	want("snapshot", nil)
	want("act", nil)
	step("take")
	want("act", errTaken)
	want("snapshot", errTaken)
	step("give")
	want("act", errStepped)
	want("snapshot", nil)
	want("act", nil)
	want("stop", nil)
	want("act", errNotHeld)
	if got := android.done(); strings.Count(got, "tap") != 3 {
		t.Errorf("ran %s", got)
	}
}

func TestOnlyAScreenReadAnewLetsAnAgentActAfterTheUserSteppedIn(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid}
	touch := func() { get(s, "POST", s.Path()+"api/hold", `{"udid":"avd:pixel","value":"touch"}`) }
	tap := func() error {
		v := ask
		v.Ref, v.Act = "e1", device.Act{Kind: "tap"}
		return do(t, s, "", "act", v)
	}
	do(t, s, "", "open", ask)
	if err := do(t, s, "", "snapshot", ask); err != nil || tap() != nil {
		t.Fatal(err)
	}
	touch()
	// It may look and read, but what it knows of the screen is as old as before.
	for _, verb := range []string{"screenshot", "logs", "crashes"} {
		if err := do(t, s, "", verb, ask); err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		if err := tap(); err == nil || err.Error() != errStepped.Error() {
			t.Fatalf("after %s: %v", verb, err)
		}
	}
	android.mu.Lock()
	android.blind = errors.New("The screen can't be read")
	android.mu.Unlock()
	if err := do(t, s, "", "snapshot", ask); err == nil {
		t.Fatal("read a screen that can't be")
	}
	if err := tap(); err == nil || err.Error() != errStepped.Error() {
		t.Fatalf("after a snapshot that failed: %v", err)
	}
	// One the user touched while it was read is old already.
	android.mu.Lock()
	android.blind = nil
	android.screen = func([]string) []device.Element {
		touch()
		return []device.Element{el("button", "Sign in", .25, .5, .5, .1)}
	}
	android.mu.Unlock()
	if err := do(t, s, "", "snapshot", ask); err != nil {
		t.Fatal(err)
	}
	if err := tap(); err == nil || err.Error() != errStepped.Error() {
		t.Fatalf("after a snapshot the user touched during: %v", err)
	}
	android.mu.Lock()
	android.screen = nil
	android.mu.Unlock()
	if err := do(t, s, "", "snapshot", ask); err != nil || tap() != nil {
		t.Fatalf("after looking again: %v", err)
	}
}

func TestThePagesAddressOpensNoneOfAnAgentsCalls(t *testing.T) {
	here, android, iphone := two(t)
	for _, c := range []struct {
		at string
		on *phone
	}{{"", android}, {"at/mac/", iphone}} {
		for _, verb := range []string{"open", "erase", "act", "install"} {
			w := get(here, "POST", here.Path()+c.at+"api/agent/"+verb, `{"agent":{"id":"made-up","name":"x"},"udid":"`+c.on.udid+`"}`)
			if w.Code != 404 {
				t.Errorf("%s%s: %d %s", c.at, verb, w.Code, w.Body)
			}
		}
		if got := c.on.done(); got != "" {
			t.Errorf("%sdid %s", c.at, got)
		}
	}
	// pocketd's own calls for an agent still go through, here and there.
	for _, host := range []string{"", "mac"} {
		on := map[string]*phone{"": android, "mac": iphone}[host]
		if err := do(t, here, host, "open", Ask{Agent: claude, UDID: on.udid}); err != nil {
			t.Errorf("%q: %v", host, err)
		}
	}
}

func TestOneAgentAtATimeUsesADevice(t *testing.T) {
	s, android, iphone := two(t)
	other := Agent{ID: "a2", Name: "Codex"}
	open := func(a Agent, host, udid string) error { return do(t, s, host, "open", Ask{Agent: a, UDID: udid}) }
	if err := open(claude, "", android.udid); err != nil {
		t.Fatal(err)
	}
	if err := open(claude, "mac", iphone.udid); err != nil {
		t.Fatal(err)
	}
	if err := open(other, "", android.udid); err == nil || !strings.Contains(err.Error(), `Claude is using this device in "Fix login"`) {
		t.Fatalf("got %v", err)
	}
	s.Closed(claude.ID)
	for host, udid := range map[string]string{"": android.udid, "mac": iphone.udid} {
		if err := open(other, host, udid); err != nil {
			t.Errorf("after the first closed, on %q: %v", host, err)
		}
	}
}

func TestAnIosAppArrivesOnTheOtherMachineWhole(t *testing.T) {
	here, _, iphone := two(t)
	app := filepath.Join(t.TempDir(), "Demo.app")
	os.MkdirAll(filepath.Join(app, "Base.lproj"), 0o755)
	os.WriteFile(filepath.Join(app, "Info.plist"), []byte("plist"), 0o644)
	os.WriteFile(filepath.Join(app, "Base.lproj", "Main"), []byte("nib"), 0o644)
	if _, err := here.Install(t.Context(), "mac", iphone.udid, claude, app); err == nil || err.Error() != errNotHeld.Error() {
		t.Fatalf("installed on a device nobody opened: %v", err)
	}
	if err := do(t, here, "mac", "open", Ask{Agent: claude, UDID: iphone.udid}); err != nil {
		t.Fatal(err)
	}
	bundle, err := here.Install(t.Context(), "mac", iphone.udid, claude, app)
	if err != nil || bundle != "dev.zoes.demo" {
		t.Fatal(bundle, err)
	}
	if len(iphone.apps) != 2 || iphone.apps["Demo.app/Info.plist"] != "plist" || iphone.apps["Demo.app/Base.lproj/Main"] != "nib" {
		t.Fatalf("arrived %v", iphone.apps)
	}
	if left, _ := filepath.Glob(filepath.Join(here.Machines.(linked)["mac"].Dir, "install-*")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
	if _, err := here.Install(t.Context(), "mac", iphone.udid, claude, filepath.Join(app, "Info.plist")); err == nil {
		t.Fatal("took a file that is no app")
	}
}

func TestAnAppsFilesStayInsideIt(t *testing.T) {
	for name, h := range map[string]tar.Header{
		"a file above it":  {Name: "../evil", Typeflag: tar.TypeReg},
		"an absolute file": {Name: "/evil", Typeflag: tar.TypeReg},
		"a link above it":  {Name: "a/link", Linkname: "../../evil", Typeflag: tar.TypeSymlink},
		"a link to a root": {Name: "link", Linkname: "/etc", Typeflag: tar.TypeSymlink},
	} {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		w.WriteHeader(&h)
		w.Close()
		dir := t.TempDir()
		err := unpack(&b, filepath.Join(dir, "Demo.app"))
		if _, e := os.Stat(filepath.Join(dir, "evil")); e == nil || err == nil {
			t.Errorf("%s was taken (%v)", name, err)
		}
	}
}

func TestAScrollShowsWhatLiesThatWay(t *testing.T) {
	s, _, _ := two(t)
	a, name, err := s.resolve(Ask{Act: device.Act{Kind: "scroll"}, Direction: "down"})
	if err != nil || a.Kind != "swipe" || a.Y <= a.Y2 || a.X != a.X2 || name != "down" {
		t.Fatalf("%+v %q %v", a, name, err)
	}
	for _, bad := range []Ask{
		{Act: device.Act{Kind: "scroll"}, Direction: "sideways"},
		{Act: device.Act{Kind: "key", Key: "power"}},
		{Act: device.Act{Kind: "rotate", Orient: "upside"}},
		{Act: device.Act{Kind: "tap", X: 500, Y: 900}},
		{Act: device.Act{Kind: "tap"}, Ref: "e99"},
	} {
		if _, _, err := s.resolve(bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestTypedTextStaysOutOfTheLog(t *testing.T) {
	if text, at := describe(device.Act{Kind: "type", Text: "hunter2"}, "Password"); at || strings.Contains(text, "hunter2") {
		t.Fatal(text)
	}
}

func TestThePageHearsWhoUsesTheDeviceAndWhatTheyDo(t *testing.T) {
	s, android, _ := two(t)
	until := watchFeed[watching](t, s, "api/watch?udid="+android.udid)
	until(func(v watching) bool { return v.Agent == nil })
	ask := Ask{Agent: claude, UDID: android.udid, Act: device.Act{Kind: "tap", X: .25, Y: .75}}
	do(t, s, "", "open", ask)
	until(func(v watching) bool { return v.Agent != nil && *v.Agent == claude })
	do(t, s, "", "act", ask)
	until(func(v watching) bool {
		return v.Doing.X != nil && *v.Doing.X == .25 && v.Doing.Text == "Tapped at 0.25, 0.75"
	})
	get(s, "POST", s.Path()+"api/hold", `{"udid":"avd:pixel","value":"take"}`)
	until(func(v watching) bool { return v.Taken })
}

func TestEveryMachineIsListedEvenOneThatIsOff(t *testing.T) {
	here, android, iphone := two(t)
	got := here.List(t.Context())
	if len(got) != 3 || got[0].ID != "" || got[0].Devices[0].UDID != android.udid || got[1].Devices[0].UDID != iphone.udid || got[2].Error != "Offline" {
		t.Fatalf("%+v", got)
	}
}

func TestWhatTheUserTypesThatAKeyboardLacksIsEnteredAsText(t *testing.T) {
	here, _, iphone := two(t)
	w := get(here, "POST", here.Path()+"at/mac/api/type", `{"udid":"`+iphone.udid+`","value":"ação"}`)
	if w.Code != 200 || !strings.Contains(iphone.done(), "ação") {
		t.Fatalf("%d %s, did %s", w.Code, w.Body, iphone.done())
	}
}

func TestADeviceTurnedOffWhileItComesOnIsOffOnceItIsOn(t *testing.T) {
	s, android, _ := two(t)
	on, stops := make(chan struct{}), make(chan struct{}, 2)
	android.hears(func(what string) error {
		switch what {
		case "start":
			<-on
		case "stop":
			stops <- struct{}{}
		}
		return nil
	})
	st := s.start(android, android.udid)
	off := make(chan error, 1)
	go func() { off <- s.stop(t.Context(), android, android.udid) }()
	// It is told to stop as far as it came, and the stop isn't over while it still comes on.
	<-stops
	select {
	case err := <-off:
		t.Fatalf("off before it was on: %v", err)
	default:
	}
	close(on)
	if err := <-off; err != nil {
		t.Fatal(err)
	}
	<-st.done
	if got := android.done(); got != "stop | start | stop" {
		t.Errorf("did %s", got)
	}
}

func TestAnAgentLetsGoOfADeviceTheUserHasButTurnsOffOnlyOneItMayUse(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid}
	off := ask
	off.Shutdown = true
	hold := func(what string) {
		t.Helper()
		if w := get(s, "POST", s.Path()+"api/hold", `{"udid":"avd:pixel","value":"`+what+`"}`); w.Code != 200 {
			t.Fatalf("%s: %d", what, w.Code)
		}
	}
	if err := do(t, s, "", "stop", ask); err != errNotHeld && (err == nil || err.Error() != errNotHeld.Error()) {
		t.Errorf("let go of a device it never had: %v", err)
	}
	do(t, s, "", "open", ask)
	hold("touch")
	if err := do(t, s, "", "stop", off); err == nil || err.Error() != errStepped.Error() {
		t.Errorf("turned off what the user was using: %v", err)
	}
	hold("take")
	if err := do(t, s, "", "stop", off); err == nil || err.Error() != errTaken.Error() {
		t.Errorf("turned off what the user had taken: %v", err)
	}
	if got := android.done(); strings.Contains(got, "stop") {
		t.Fatalf("did %s", got)
	}
	// Letting go is nothing done to the device, and leaves it to the next agent.
	if err := do(t, s, "", "stop", ask); err != nil {
		t.Fatal(err)
	}
	if err := do(t, s, "", "open", Ask{Agent: Agent{ID: "a2", Name: "Codex"}, UDID: android.udid}); err != nil {
		t.Error(err)
	}
}

func TestADeviceOnAMachineThatRefusedTheStopIsStillLetGoOfWhenTheChatEnds(t *testing.T) {
	here, _, iphone := two(t)
	mac := here.Machines.(linked)["mac"]
	ask := Ask{Agent: claude, UDID: iphone.udid, Shutdown: true}
	do(t, here, "mac", "open", ask)
	if w := get(mac, "POST", mac.Path()+"api/hold", `{"udid":"`+iphone.udid+`","value":"take"}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if err := do(t, here, "mac", "stop", ask); err == nil {
		t.Fatal("turned off a device the user had taken")
	}
	here.Closed(claude.ID)
	if err := mac.use(iphone.udid, Agent{ID: "a2", Name: "Codex"}, true, false); err != nil {
		t.Errorf("the Mac still holds it: %v", err)
	}
}

func TestAnAppThatDidntOpenIsNotTheOneWhoseLogIsRead(t *testing.T) {
	s, android, _ := two(t)
	android.said = []device.Line{{Text: "noise", Level: "info", App: "com.other"}}
	ask := Ask{Agent: claude, UDID: android.udid, Bundle: "dev.zoes.demo"}
	do(t, s, "", "open", ask)
	android.hears(func(what string) error {
		if strings.HasPrefix(what, "launch") {
			return errors.New("No such app")
		}
		return nil
	})
	if err := do(t, s, "", "launch", ask); err == nil {
		t.Fatal("opened an app that isn't there")
	}
	var out Logged
	if err := s.Do(t.Context(), "", "logs", Ask{Agent: claude, UDID: android.udid}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(out.Lines, " "), "noise") {
		t.Errorf("the log is of an app that never opened: %+v", out)
	}
}

func TestTextIsNotTypedIntoADeviceTheUserTookWhileItsFieldWasTapped(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid}
	do(t, s, "", "open", ask)
	var snap Snapshot
	if err := s.Do(t.Context(), "", "snapshot", ask, &snap); err != nil {
		t.Fatal(err)
	}
	android.hears(func(what string) error {
		if strings.HasPrefix(what, "tap") {
			s.mu.Lock()
			s.held(android.udid).taken = true
			s.mu.Unlock()
		}
		return nil
	})
	ask.Ref, ask.Act = "e2", device.Act{Kind: "type", Text: "ana"}
	if err := s.Do(t.Context(), "", "act", ask, &Acted{}); err == nil || err.Error() != errTaken.Error() {
		t.Errorf("typed anyway: %v", err)
	}
	if got := android.done(); strings.Contains(got, "type") {
		t.Errorf("did %s", got)
	}
}

func TestADeviceBeingTurnedOffIsNoOnesToTakeEvenWhenItsChatEnds(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid, Shutdown: true}
	other := Ask{Agent: Agent{ID: "a2", Name: "Codex"}, UDID: android.udid}
	do(t, s, "", "open", ask)
	stopping, stop := make(chan struct{}), make(chan struct{})
	android.hears(func(what string) error {
		if what == "stop" {
			close(stopping)
			<-stop
		}
		return nil
	})
	off := make(chan error, 1)
	go func() { off <- do(t, s, "", "stop", ask) }()
	<-stopping
	s.Closed(claude.ID)
	if err := do(t, s, "", "open", other); err == nil {
		t.Error("took a device that was about to go dark")
	}
	close(stop)
	if err := <-off; err != nil {
		t.Fatal(err)
	}
	if err := do(t, s, "", "open", other); err != nil {
		t.Errorf("off, it is still held: %v", err)
	}
}

func TestADeviceBeingErasedIsNoOnesToTakeEvenWhenItsChatEnds(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid, Act: device.Act{Kind: "tap", X: .5, Y: .5}}
	other := Ask{Agent: Agent{ID: "a2", Name: "Codex"}, UDID: android.udid}
	do(t, s, "", "open", ask)
	// Erased, it is still the agent's to use.
	if err := do(t, s, "", "erase", ask); err != nil {
		t.Fatal(err)
	}
	if err := do(t, s, "", "act", ask); err != nil {
		t.Fatal(err)
	}
	erasing, erase := make(chan struct{}), make(chan struct{})
	android.hears(func(what string) error {
		if what == "erase" {
			close(erasing)
			<-erase
		}
		return nil
	})
	erased := make(chan error, 1)
	go func() { erased <- do(t, s, "", "erase", ask) }()
	<-erasing
	// A second erase asked meanwhile is refused, and takes nothing from the first.
	if err := do(t, s, "", "erase", ask); err == nil {
		t.Error("erased a device that was being erased")
	}
	s.Closed(claude.ID)
	if err := do(t, s, "", "open", other); err == nil {
		t.Error("took a device that was about to be emptied")
	}
	close(erase)
	if err := <-erased; err != nil {
		t.Fatal(err)
	}
	if err := do(t, s, "", "open", other); err != nil {
		t.Errorf("erased, it is still held: %v", err)
	}
}

func TestWhatThePageDoesToADeviceMakesItsAgentLookAgain(t *testing.T) {
	s, android, _ := two(t)
	ask := Ask{Agent: claude, UDID: android.udid, Act: device.Act{Kind: "tap", X: .5, Y: .5}}
	do(t, s, "", "open", ask)
	for _, call := range []string{
		`api/act|{"udid":"avd:pixel","act":{"kind":"key","key":"home"}}`,
		`api/type|{"udid":"avd:pixel","value":"ana"}`,
		`api/launch|{"udid":"avd:pixel","value":"dev.zoes.demo"}`,
	} {
		route, body, _ := strings.Cut(call, "|")
		if err := do(t, s, "", "snapshot", ask); err != nil {
			t.Fatal(err)
		}
		// The page said nothing of it beforehand, as when the device is no longer the one it shows.
		if w := get(s, "POST", s.Path()+route, body); w.Code != 200 {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}
		if err := do(t, s, "", "act", ask); err == nil || err.Error() != errStepped.Error() {
			t.Errorf("after %s the agent acted on what it knew from before: %v", route, err)
		}
	}
}
