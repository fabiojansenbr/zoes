package sim

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pocketd/internal/device"
)

// What waits for a real screen to settle has none to wait for here.
func TestMain(m *testing.M) {
	settle, seekWait, seekStill = 5*time.Millisecond, time.Second, 0
	os.Exit(m.Run())
}

func el(role, label string, x, y, w, h float64) device.Element {
	return device.Element{Role: role, Label: label, Enabled: true, X: x, Y: y, W: w, H: h}
}

// shop is an app of two screens: signing in leads to one whose Checkout is below the fold, as far as below scrolls.
func shop(email, signIn device.Element, below int) func(did []string) []device.Element {
	return func(did []string) []device.Element {
		in, scrolled := false, 0
		// It starts over as it is opened anew.
		for i, v := range slices.Backward(did) {
			if strings.HasPrefix(v, "restart") {
				did = did[i:]
				break
			}
		}
		for _, v := range did {
			var at [2]float64
			if point, ok := strings.CutPrefix(v, "tap "); ok && json.Unmarshal([]byte(point), &at) == nil {
				in = in || at[0] > signIn.X && at[0] < signIn.X+signIn.W && at[1] > signIn.Y && at[1] < signIn.Y+signIn.H
			}
			if strings.HasPrefix(v, "swipe") {
				scrolled++
			}
		}
		if !in {
			return []device.Element{el("window", "Shop", 0, 0, 1, 1), email, signIn}
		}
		out := []device.Element{el("text", "Welcome, ana", .1, .1, .8, .05)}
		if below >= 0 && scrolled >= below {
			out = append(out, el("button", "Checkout", .1, .8, .8, .1))
		} else {
			out = append(out, el("text", strings.Repeat("more ", scrolled+1), .1, .5, .8, .1))
		}
		return out
	}
}

// shops is the same app on an Android and, laid out another way, on an iPhone.
func shops(t *testing.T, s *Service) (android, iphone *phone) {
	t.Helper()
	android, iphone = s.drivers[0].(*phone), s.Machines.(linked)["mac"].drivers[0].(*phone)
	android.shows(shop(el("secure textfield", "Email", 0, .2, 1, .1), el("button", "Sign in", .25, .5, .5, .1), 0))
	iphone.shows(shop(el("secure text field", "Email", 0, .3, 1, .1), el("button", "Sign in", .5, .7, .4, .1), 1))
	return android, iphone
}

func ask(t *testing.T, s *Service, body string) {
	t.Helper()
	if w := get(s, "POST", s.Path()+"api/tests", body); w.Code != 200 {
		t.Fatalf("%s: %s", body, w.Body)
	}
}

// signingIn records, from the page, signing in on the Android.
func signingIn(t *testing.T, s *Service) Test {
	t.Helper()
	const at = `{"udid":"avd:pixel",`
	ask(t, s, at+`"do":"record","device":"Pixel 9","app":"dev.zoes.demo"}`)
	for _, step := range []string{
		`{"do":"tap","x":0.5,"y":0.25}`, `{"do":"type","text":"anna"}`, `{"do":"key","key":"delete"}`, `{"do":"key","key":"delete"}`, `{"do":"type","text":"a"}`,
		`{"do":"tap","x":0.3,"y":0.52}`, `{"do":"see","x":0.5,"y":0.12}`, `{"do":"tap","x":0.5,"y":0.85}`,
	} {
		ask(t, s, at+`"do":"step","step":`+step+`}`)
	}
	ask(t, s, at+`"do":"save","name":" Signing in "}`)
	all := s.Tests()
	return all[len(all)-1]
}

func ended(t *testing.T, s *Service, r *Run) Run {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	return s.Wait(ctx, r, "")
}

func TestWhatTheUserDoesIsRecordedByWhatItWasDoneTo(t *testing.T) {
	s, again := keeping(t)
	android, _ := shops(t, s)
	signingIn(t, s)
	kept := again().Tests()
	if len(kept) != 1 || kept[0].Name != "Signing in" || kept[0].App != "dev.zoes.demo" {
		t.Fatalf("%+v", kept)
	}
	var say []string
	for _, st := range kept[0].Steps {
		say = append(say, st.Say)
	}
	if got := strings.Join(say, ", "); got != "Tap Email, Type a secret, Tap Sign in, See Welcome, ana, Tap Checkout" || kept[0].Steps[1].Text != "ana" {
		t.Errorf("%s: %+v", got, kept[0].Steps[1])
	}
	if got := android.done(); !strings.HasPrefix(got, "restart dev.zoes.demo | tap [0.5,0.25] | type  anna") {
		t.Errorf("did %s", got)
	}
}

func TestATestRunsOnAnotherPlatformWhereThingsAreElsewhere(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	test := signingIn(t, s)
	r, err := s.Run(place{"mac", udid}, test.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := ended(t, s, r); got.State != runPassed || got.Step != 5 {
		t.Fatalf("%+v, did %s", got, iphone.done())
	}
	if got := iphone.done(); got != "start | restart dev.zoes.demo | tap [0.5,0.35] | type  ana | tap [0.54,0.72] | swipe [0.5,0.72] | tap [0.5,0.85]" {
		t.Errorf("did %s", got)
	}
	// The device is free again.
	if err := do(t, s, "mac", "open", Ask{Agent: claude, UDID: udid}); err != nil {
		t.Error(err)
	}
}

func TestARunStopsAtTheFirstStepThatFailsAndKeepsThePicture(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	test := signingIn(t, s)
	iphone.shows(shop(el("text field", "Email", 0, .3, 1, .1), el("button", "Sign in", .5, .7, .4, .1), -1))
	r, _ := s.Run(place{"mac", udid}, test.ID, "", nil)
	got := ended(t, s, r)
	if got.State != runFailed || got.Step != 5 || got.Why != `button "Checkout" isn't on the screen` || !strings.HasPrefix(got.Picture, s.shots()) {
		t.Fatalf("%+v", got)
	}
}

func TestAScreenshotTakenWhileRecordingIsTakenAgainByTheRun(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	const at = `{"udid":"avd:pixel",`
	ask(t, s, at+`"do":"record","device":"Pixel 9","app":"dev.zoes.demo"}`)
	ask(t, s, at+`"do":"step","step":{"do":"tap","x":0.3,"y":0.52}}`)
	ask(t, s, at+`"do":"step","step":{"do":"shot"},"done":true}`)
	ask(t, s, at+`"do":"save","name":"Signed in"}`)
	test := s.Tests()[0]
	if len(test.Steps) != 2 || test.Steps[1].Say != "Take a screenshot" {
		t.Fatalf("%+v", test.Steps)
	}
	r, err := s.Run(place{"mac", udid}, test.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := ended(t, s, r); got.State != runPassed || !strings.HasPrefix(got.Picture, s.shots()) {
		t.Fatalf("%+v, did %s", got, iphone.done())
	}
}

func TestARunFailsWhenTheAppCrashes(t *testing.T) {
	s, _ := keeping(t)
	android, _ := shops(t, s)
	test := signingIn(t, s)
	was := android.screen
	android.shows(func(did []string) []device.Element {
		if strings.HasPrefix(did[len(did)-1], "type") {
			android.dead = []device.Crash{{At: time.Now().Add(time.Minute).UnixMilli(), App: "dev.zoes.demo", What: "boom"}}
		}
		return was(did)
	})
	r, _ := s.Run(place{"", "avd:pixel"}, test.ID, "", nil)
	if got := ended(t, s, r); got.State != runFailed || !strings.Contains(got.Why, "crashed: boom") {
		t.Fatalf("%+v", got)
	}
}

func TestARunWaitsForTheReportOfAnAppThatClosed(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	test := signingIn(t, s)
	// What it died of before the run isn't the run's.
	iphone.dead = []device.Crash{{At: time.Now().Add(-time.Minute).UnixMilli(), App: "dev.zoes.demo", What: "old"}}
	was := iphone.screen
	iphone.shows(func(did []string) []device.Element {
		if strings.HasSuffix(did[len(did)-1], "tap [0.5,0.85]") && len(iphone.dead) == 1 {
			iphone.quit = "dev.zoes.demo"
			time.AfterFunc(50*time.Millisecond, func() {
				iphone.dies(device.Crash{At: time.Now().UnixMilli(), App: "dev.zoes.demo", What: "boom"})
			})
		}
		return was(did)
	})
	r, _ := s.Run(place{"mac", udid}, test.ID, "", nil)
	if got := ended(t, s, r); got.State != runFailed || got.Step != 5 || !strings.Contains(got.Why, "crashed: boom") {
		t.Fatalf("%+v, did %s", got, iphone.done())
	}
}

func TestTakingTheDeviceOverStopsARun(t *testing.T) {
	s, _ := keeping(t)
	android, _ := shops(t, s)
	test := signingIn(t, s)
	android.shows(func([]string) []device.Element {
		go get(s, "POST", s.Path()+"api/hold", `{"udid":"avd:pixel","value":"take"}`)
		return nil
	})
	r, _ := s.Run(place{"", "avd:pixel"}, test.ID, "", nil)
	if got := ended(t, s, r); got.State != runStopped || got.Picture != "" {
		t.Fatalf("%+v", got)
	}
}

func TestAnAgentAskingAgainAboutARunThatEndedMeanwhileIsToldHowItWent(t *testing.T) {
	s, _ := keeping(t)
	android, _ := shops(t, s)
	test := signingIn(t, s)
	p := place{"", "avd:pixel"}
	if err := do(t, s, "", "open", Ask{Agent: claude, UDID: p.UDID}); err != nil {
		t.Fatal(err)
	}
	// The app is slow, so the agent's wait for the run ends first.
	android.mu.Lock()
	screen, slow := android.screen, make(chan struct{})
	android.screen = func(did []string) []device.Element {
		<-slow
		return screen(did)
	}
	android.mu.Unlock()
	first, err := s.Run(p, test.ID, "", &claude)
	if err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if got := s.Wait(gone, first, claude.ID); got.State != runGoing {
		t.Fatalf("%+v", got)
	}
	// Another that stopped waiting for it, and what the user ran there since, take nothing from the first.
	s.Wait(gone, first, "another")
	close(slow)
	<-first.done
	if since, err := s.Run(p, test.ID, "", nil); err != nil || ended(t, s, since).State == runGoing {
		t.Fatalf("%v", err)
	}
	starts := func() int { return strings.Count(android.done(), "restart") }
	before := starts()
	again, err := s.Run(p, test.ID, "", &claude)
	if err != nil || again != first || starts() != before {
		t.Fatalf("ran it again: %v, %d starts after %d", err, starts(), before)
	}
	if got := ended(t, s, again); got.State != runPassed {
		t.Fatalf("%+v", got)
	}
	// Told how it went, its next ask is for another go.
	next, err := s.Run(p, test.ID, "", &claude)
	if err != nil || next == first {
		t.Fatalf("%v, the same run: %v", err, next == first)
	}
	if got := ended(t, s, next); got.State != runPassed || starts() != before+1 {
		t.Fatalf("%+v, %d starts after %d", got, starts(), before)
	}
}

// muted is machines whose hosts stop hearing this one once quiet, as one that hung with its tunnel still open.
type muted struct {
	Machines
	quiet *atomic.Bool
}

func (m muted) Dial(ctx context.Context, id string) (net.Conn, error) {
	c, err := m.Machines.Dial(ctx, id)
	if err != nil {
		return nil, err
	}
	return deaf{c, m.quiet}, nil
}

type deaf struct {
	net.Conn
	quiet *atomic.Bool
}

func (c deaf) Write(b []byte) (int, error) {
	if c.quiet.Load() {
		return len(b), nil
	}
	return c.Conn.Write(b)
}

func TestARunTheUserStopsEndsEvenWhenItsMachineWentSilent(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	test := signingIn(t, s)
	was := stopWait
	stopWait = 50 * time.Millisecond
	t.Cleanup(func() { stopWait = was })
	quiet := &atomic.Bool{}
	s.Machines = muted{s.Machines, quiet}
	iphone.mu.Lock()
	screen, read := iphone.screen, make(chan struct{})
	var once sync.Once
	iphone.screen = func(did []string) []device.Element {
		once.Do(func() {
			quiet.Store(true)
			close(read)
		})
		return screen(did)
	}
	iphone.mu.Unlock()
	r, err := s.Run(place{"mac", udid}, test.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	<-read
	ask(t, s, `{"host":"mac","udid":"`+udid+`","do":"stop"}`)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if got := s.Wait(ctx, r, ""); got.State != runStopped {
		t.Fatalf("%+v", got)
	}
}

func TestAnAgentsActsAreRecordedToo(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	ask, p := Ask{Agent: claude, UDID: udid}, place{"mac", udid}
	do(t, s, "mac", "open", ask)
	var snap Snapshot
	s.Do(t.Context(), "mac", "snapshot", ask, &snap)
	if err := s.Record(t.Context(), p, "iPhone", "dev.zoes.demo", &claude); err != nil {
		t.Fatal(err)
	}
	act := func(ref string, a device.Act) {
		t.Helper()
		v := ask
		v.Ref, v.Act = ref, a
		if err := s.Do(t.Context(), "mac", "act", v, &Acted{}); err != nil {
			t.Fatal(err)
		}
	}
	act("e2", device.Act{Kind: "type", Text: "ana"})
	act("e3", device.Act{Kind: "tap"})
	if err := s.Check(t.Context(), p, ask, "welcome,  ANA"); err != nil {
		t.Fatal(err)
	}
	test, err := s.SaveTest(p, "")
	if err != nil {
		t.Fatal(err)
	}
	var say []string
	for _, st := range test.Steps {
		say = append(say, st.Say)
	}
	if got := strings.Join(say, ", "); got != "Tap Email, Type a secret, Tap Sign in, See welcome,  ANA" || test.Name != "Test 1" {
		t.Errorf("%s in %s, did %s", got, test.Name, iphone.done())
	}
}

func TestAThingIsFoundByWhatItSaysThenByItsIdIfNoOtherHasIt(t *testing.T) {
	seen := []Seen{
		{Ref: "e1", Role: "button", Label: "Add", ID: "add", X: .9, Y: .2},
		{Ref: "e2", Role: "button", Label: "add ", ID: "add", X: .9, Y: .6},
		{Ref: "e3", Role: "text field", Label: "Email"},
		{Ref: "e4", Role: "button", Label: "Entrar", ID: "login"},
		{Ref: "e5", Role: "text", Value: "12 items"},
	}
	for _, c := range []struct {
		on   Target
		want string
	}{
		{Target{Role: "button", Label: "Add", X: .85, Y: .55, W: .1, H: .1}, "e2"},
		{Target{Role: "textfield", Label: "Email"}, "e3"},
		{Target{Role: "button", Label: "Sign in", ID: "login"}, "e4"},
		{Target{Role: "button", Label: "Remove", ID: "add"}, ""},
		{Target{Role: "text", Value: "12 items"}, "e5"},
		{Target{Role: "image"}, ""},
	} {
		if e, ok := find(seen, c.on); e.Ref != c.want || ok != (c.want != "") {
			t.Errorf("%+v found %+v", c.on, e)
		}
	}
}

func TestOneTestAtATimeIsRecordedOrRunOnADevice(t *testing.T) {
	s, _ := keeping(t)
	shops(t, s)
	test := signingIn(t, s)
	ask(t, s, `{"udid":"avd:pixel","do":"record"}`)
	p := place{"", "avd:pixel"}
	if _, err := s.Run(p, test.ID, "", nil); err != errRecording {
		t.Error(err)
	}
	if err := s.Record(t.Context(), p, "", "", nil); err != errRecording {
		t.Error(err)
	}
	if w := get(s, "POST", s.Path()+"api/tests", `{"udid":"avd:pixel","do":"save"}`); w.Code == 200 {
		t.Error("kept a test of no steps")
	}
	ask(t, s, `{"udid":"avd:pixel","do":"discard"}`)
	ask(t, s, `{"do":"remove","id":"`+test.ID+`"}`)
	if _, err := s.Run(p, test.ID, "", nil); err == nil || len(s.Tests()) != 0 {
		t.Error("ran a test that is gone")
	}
}

func TestThePageFollowsARecordingAndARun(t *testing.T) {
	s, _ := keeping(t)
	shops(t, s)
	until := watchFeed[struct {
		Recordings []struct {
			UDID  string
			Steps []Step
		}
		Runs []Run
	}](t, s, "api/desk")
	_ = until
	test := signingIn(t, s)
	if b, _ := json.Marshal(test); !slices.Contains(strings.Split(string(b), `"`), "Signing in") {
		t.Fatal(string(b))
	}
	s.Run(place{"", "avd:pixel"}, test.ID, "", nil)
	until(func(v struct {
		Recordings []struct {
			UDID  string
			Steps []Step
		}
		Runs []Run
	}) bool {
		return len(v.Runs) == 1 && v.Runs[0].State == runPassed && v.Runs[0].Of == 5
	})
}

func TestATestIsNotRecordedWhileAnotherRunsOrStartsOnTheDevice(t *testing.T) {
	s, _ := keeping(t)
	android, _ := shops(t, s)
	test := signingIn(t, s)
	p := place{"", "avd:pixel"}
	// stuck holds the next app to open on the phone at its opening, until open closes; any after it opens at once.
	stuck := func() (opening, open chan struct{}) {
		opening, open = make(chan struct{}), make(chan struct{})
		var held atomic.Bool
		android.hears(func(what string) error {
			if strings.HasPrefix(what, "restart") && held.CompareAndSwap(false, true) {
				close(opening)
				<-open
			}
			return nil
		})
		return opening, open
	}
	// A run that is opening its app: what it does next would be the new test's steps.
	opening, open := stuck()
	r, err := s.Run(p, test.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	<-opening
	if err := s.Record(t.Context(), p, "", "", nil); err == nil || !strings.Contains(err.Error(), "Signing in") {
		t.Errorf("recording over a run: %v", err)
	}
	close(open)
	if got := ended(t, s, r); got.State != runPassed {
		t.Fatalf("%+v", got)
	}
	// A recording that is opening its app has the device already.
	opening, open = stuck()
	first := make(chan error, 1)
	go func() { first <- s.Record(t.Context(), p, "", "dev.zoes.demo", nil) }()
	<-opening
	if err := s.Record(t.Context(), p, "", "dev.zoes.demo", nil); err != errRecording {
		t.Errorf("two recordings at once: %v", err)
	}
	if _, err := s.Run(p, test.ID, "", nil); err != errRecording {
		t.Errorf("a run over a recording about to start: %v", err)
	}
	close(open)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestAStepOfARecordingThatEndedIsNoStepOfTheNextOne(t *testing.T) {
	s, _ := keeping(t)
	android, _ := shops(t, s)
	p := place{"", "avd:pixel"}
	if err := s.Record(t.Context(), p, "", "", nil); err != nil {
		t.Fatal(err)
	}
	tapping, tap := make(chan struct{}), make(chan struct{})
	android.hears(func(what string) error {
		if strings.HasPrefix(what, "tap") {
			close(tapping)
			<-tap
		}
		return nil
	})
	done := make(chan error, 1)
	go func() { done <- s.step(t.Context(), p, Step{Do: "tap", X: .5, Y: .25}, false) }()
	<-tapping
	s.Discard(p)
	if err := s.Record(t.Context(), p, "", "", nil); err != nil {
		t.Fatal(err)
	}
	close(tap)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if test, err := s.SaveTest(p, ""); err == nil {
		t.Errorf("the new test has the old one's steps: %+v", test.Steps)
	}
}

func TestAnAgentThatLostTheDeviceStartsNoRecordingOnIt(t *testing.T) {
	s, _ := keeping(t)
	_, iphone := shops(t, s)
	ask, p := Ask{Agent: claude, UDID: udid}, place{"mac", udid}
	do(t, s, "mac", "open", ask)
	mac := s.Machines.(linked)["mac"]
	if w := get(mac, "POST", mac.Path()+"api/hold", `{"udid":"`+udid+`","value":"take"}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if err := s.Record(t.Context(), p, "iPhone", "dev.zoes.demo", &claude); err == nil || err.Error() != errTaken.Error() {
		t.Errorf("recorded on a device the user had taken: %v", err)
	}
	if got := iphone.done(); strings.Contains(got, "restart") {
		t.Errorf("did %s", got)
	}
	// Whoever is at the page has the device, and records on it.
	if err := s.Record(t.Context(), p, "iPhone", "dev.zoes.demo", nil); err != nil {
		t.Error(err)
	}
}

func TestWhatAnAgentDidWhileARecordingEndedIsNoStepOfTheNextOne(t *testing.T) {
	s, _ := keeping(t)
	android, _ := shops(t, s)
	ask, p := Ask{Agent: claude, UDID: "avd:pixel", Act: device.Act{Kind: "tap", X: .5, Y: .25}}, place{"", "avd:pixel"}
	do(t, s, "", "open", ask)
	if err := s.Record(t.Context(), p, "", "", &claude); err != nil {
		t.Fatal(err)
	}
	tapping, tap := make(chan struct{}), make(chan struct{})
	android.hears(func(what string) error {
		if strings.HasPrefix(what, "tap") {
			close(tapping)
			<-tap
		}
		return nil
	})
	done := make(chan error, 1)
	go func() { done <- s.Do(t.Context(), "", "act", ask, &Acted{}) }()
	select {
	case <-tapping:
	case err := <-done:
		t.Fatalf("the agent's tap never reached the device: %v", err)
	}
	s.Discard(p)
	if err := s.Record(t.Context(), p, "", "", nil); err != nil {
		t.Fatal(err)
	}
	close(tap)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if test, err := s.SaveTest(p, ""); err == nil {
		t.Errorf("the new test has what was done during the old one: %+v", test.Steps)
	}
}
