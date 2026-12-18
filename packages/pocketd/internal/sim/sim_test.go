package sim

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pocketd/internal/device"
)

const udid = "82EC7C77-326D-4F72-BE65-BAA3F7C81A22"

func get(s *Service, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestOnlyThePathWithTheTokenServesThePage(t *testing.T) {
	s := New(func() []string { return nil }, t.TempDir())
	if w := get(s, "GET", s.Path(), ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<html") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("page: %d %q", w.Code, w.Header())
	}
	for _, path := range []string{Prefix, Prefix + "nope/", Prefix + "nope/api/devices", strings.TrimSuffix(s.Path(), "/")} {
		if w := get(s, "GET", path, ""); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if New(nil, "").Path() == s.Path() {
		t.Error("two services share a token")
	}
}

func TestTheApiRefusesWhatIsntASimulatorOrASetting(t *testing.T) {
	s := With(t.TempDir(), newMac(func() []string { return nil }, t.TempDir()))
	for _, c := range []struct{ method, path, body string }{
		{"GET", "api/ui?udid=../../etc", ""},
		{"POST", "api/start", `{"udid":"; rm -rf ~"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"appearance","value":"dark; rm"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"--json","value":"on"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"","value":"on"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"appearance","value":"-d"}`},
		{"POST", "api/type", `{"udid":"` + udid + `","value":""}`},
	} {
		if w := get(s, c.method, s.Path()+c.path, c.body); w.Code != 400 {
			t.Errorf("%s %s %s: %d", c.method, c.path, c.body, w.Code)
		}
	}
	if w := get(s, "DELETE", s.Path()+"api/devices", ""); w.Code != 404 {
		t.Errorf("unknown route: %d", w.Code)
	}
}

func TestOnlyASimulatorPngIsServedAsAFile(t *testing.T) {
	dir := t.TempDir()
	s := New(func() []string { return nil }, dir)
	os.MkdirAll(s.shots(), 0o755)
	shot := filepath.Join(s.shots(), "simulator-1.png")
	os.WriteFile(shot, []byte("\x89PNG\r\n\x1a\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.png"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(s.shots(), "notes.txt"), []byte("x"), 0o644)
	file := func(path string) int { return get(s, "GET", s.Path()+"api/file?path="+url.QueryEscape(path), "").Code }
	if code := file(shot); code != 200 {
		t.Fatalf("screenshot: %d", code)
	}
	for _, path := range []string{
		filepath.Join(dir, "secret.png"),
		filepath.Join(s.shots(), "..", "secret.png"),
		filepath.Join(s.shots(), "notes.txt"),
		s.shots() + "-elsewhere/x.png",
		"/etc/passwd",
		"/Library/Developer/CoreSimulator/Volumes/../../../../etc/x.png",
	} {
		if code := file(path); code != 403 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

// The helper refuses a socket from another origin, so the proxy strips the page's prefix and its Origin.
func TestAHelperRequestReachesItsHelperWithoutThePagesOrigin(t *testing.T) {
	var path, origin string
	helper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, origin = r.URL.RequestURI(), r.Header.Get("Origin")
		w.Write([]byte("frames"))
	}))
	defer helper.Close()
	u, _ := url.Parse(helper.URL)
	m := newMac(func() []string { return nil }, t.TempDir())
	m.helpers[udid], _ = strconv.Atoi(u.Port())
	s := With(t.TempDir(), m)

	r := httptest.NewRequest("GET", s.Path()+"helper/"+udid+"/stream.avcc", nil)
	r.Header.Set("Origin", "http://100.77.0.1:4618")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Body.String() != "frames" || path != "/helper/"+udid+"/stream.avcc" || origin != "" {
		t.Fatalf("got %q at %q with Origin %q", w.Body, path, origin)
	}
	if w := get(s, "GET", s.Path()+"appstate?device="+udid, ""); w.Code != 200 || path != "/appstate?device="+udid {
		t.Fatalf("appstate: %d at %q", w.Code, path)
	}
	other := strings.Replace(udid, "8", "9", 1)
	for _, missing := range []string{"0000", other} {
		if w := get(s, "GET", s.Path()+"helper/"+missing+"/stream.avcc", ""); w.Code != 404 {
			t.Fatalf("a simulator that isn't started: %d", w.Code)
		}
	}
}

func TestAHostsDevicesAreReachedThroughItsTunnel(t *testing.T) {
	here, _, iphone := two(t)
	at := here.Path() + "at/mac/"
	if w := get(here, "GET", at+"api/devices", ""); w.Code != 200 || !strings.Contains(w.Body.String(), iphone.udid) {
		t.Fatalf("devices: %d %s", w.Code, w.Body)
	}
	if w := get(here, "GET", at+"helper/"+iphone.udid+"/stream.mjpeg", ""); w.Body.String() != "stream.mjpeg of "+iphone.udid {
		t.Fatalf("stream: %d %s", w.Code, w.Body)
	}
	if w := get(here, "GET", here.Path()+"at/off/api/devices", ""); w.Code != 502 || !strings.Contains(w.Body.String(), `"That machine is offline"`) {
		t.Fatalf("a host that is off: %d %s", w.Code, w.Body)
	}
	// Another machine is given this one's devices, never its page nor the machines it is linked to.
	for _, route := range []string{"", "at/mac/api/devices", "api/machines"} {
		if w := get(here, "GET", at+route, ""); w.Code != 404 {
			t.Errorf("%q through the tunnel: %d", route, w.Code)
		}
	}
}

func TestTextIsTypedOnAUsKeyboardOrPasted(t *testing.T) {
	got, ok := typed("aZ1!\n ?çÃ")
	want := []stroke{{4, false, false}, {29, true, false}, {30, false, false}, {30, true, false}, {40, false, false}, {44, false, false}, {56, true, false},
		{6, false, true}, {17, false, true}, {4, true, false}}
	if !ok || !slices.Equal(got, want) {
		t.Fatalf("%v %v", got, ok)
	}
	if _, ok := typed("日"); ok {
		t.Fatal("a US keyboard typed 日")
	}
}

func TestASimulatorsScreenIsReadInFractionsOfIt(t *testing.T) {
	got, err := parseAX([]byte(`[{"AXUniqueId":null,"AXLabel":" ","AXValue":null,"role_description":"application","enabled":true,"frame":{"x":0,"y":0,"width":400,"height":800},"children":[
		{"AXUniqueId":null,"AXLabel":"Sign in","role_description":"Button","enabled":true,"frame":{"x":100,"y":400,"width":200,"height":80},"children":[
			{"AXUniqueId":"email","AXValue":"me","role_description":"text field","enabled":false,"frame":{"x":0,"y":0,"width":400,"height":80}}]},
		{"AXUniqueId":null,"AXLabel":null,"role_description":"group","enabled":true,"frame":{"x":0,"y":0,"width":10,"height":10}}]}]`), upright)
	want := []device.Element{{Role: "button", Label: "Sign in", Enabled: true, X: .25, Y: .5, W: .5, H: .1}, {ID: "email", Role: "text field", Value: "me", W: 1, H: .1}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := parseAX([]byte(`{"error":"ax_unavailable"}`), upright); err == nil {
		t.Fatal("an unreadable screen read as an empty one")
	}
}

func TestASimulatorOnItsSideIsReadAndTouchedAsItIsSeen(t *testing.T) {
	at := func(w, h int, seen turn) [2]float64 {
		// A button in the top left corner of the app, a tenth of its width and height.
		ax := fmt.Sprintf(`[{"frame":{"x":0,"y":0,"width":%d,"height":%d},"children":[{"AXLabel":"Back","frame":{"x":0,"y":0,"width":%d,"height":%d}}]}]`, w, h, w/10, h/10)
		got, err := parseAX([]byte(ax), seen)
		if err != nil || len(got) != 1 {
			t.Fatal(got, err)
		}
		x, y := got[0].Center()
		return [2]float64{math.Round(x*100) / 100, math.Round(y*100) / 100}
	}
	for _, c := range []struct {
		name string
		w, h int
		seen turn
		want [2]float64
	}{
		{"an app that turned with it", 800, 400, landscapeLeft, [2]float64{.05, .05}},
		{"an app that only runs upright", 400, 800, landscapeLeft, [2]float64{.95, .05}},
		{"the same, held the other way", 400, 800, landscapeRight, [2]float64{.05, .95}},
		{"a game on its side in an upright phone", 800, 400, upright, [2]float64{.05, .95}},
	} {
		if got := at(c.w, c.h, c.seen); got != c.want {
			t.Errorf("%s: %v, not %v", c.name, got, c.want)
		}
	}
	for _, turn := range []turn{upright, landscapeLeft, landscapeRight} {
		if x, y := turn.fromPanel(turn.toPanel(.25, .125)); x != .25 || y != .125 {
			t.Errorf("turn %d there and back: %v %v", turn, x, y)
		}
	}
}

func TestDevicesListIOSOnlyBootedFirst(t *testing.T) {
	got, err := parseDevices([]byte(`{"devices":{
		"com.apple.CoreSimulator.SimRuntime.iOS-26-5":[{"udid":"B","name":"iPhone 17","state":"Shutdown"},{"udid":"A","name":"iPhone Air","state":"Booted"}],
		"com.apple.CoreSimulator.SimRuntime.watchOS-12-0":[{"udid":"W","name":"Watch","state":"Booted"}],
		"com.apple.CoreSimulator.SimRuntime.iOS-18-2":[{"udid":"C","name":"iPad","state":"Shutdown"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range got {
		names = append(names, d.UDID+" "+d.OS)
	}
	if strings.Join(names, ",") != "A iOS 26.5,C iOS 18.2,B iOS 26.5" {
		t.Fatalf("%v", names)
	}
	if _, err := parseDevices([]byte("simctl: not json")); err == nil {
		t.Fatal("garbage parsed")
	}
}

func TestSetupNamesTheNewestAvailableRuntimeAndANewEnoughNode(t *testing.T) {
	list := `{"runtimes":[{"platform":"iOS","version":"18.2","isAvailable":true},{"platform":"watchOS","version":"12.0","isAvailable":true},
		{"platform":"iOS","version":"26.5","isAvailable":true},{"platform":"iOS","version":"27.0","isAvailable":false}]}`
	if got := latestRuntime([]byte(list)); got != "iOS 26.5" {
		t.Errorf("runtime %q", got)
	}
	if got := latestRuntime([]byte(`{"runtimes":[]}`)); got != "" {
		t.Errorf("no runtime %q", got)
	}
	for v, want := range map[string]string{"v20.0.0": "Node.js v20.0.0", "v26.12.1": "Node.js v26.12.1", "v19.9.0": "", "": "", "garbage": ""} {
		if got := nodeVersion(v); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}

func TestPicturesTakenAtOnceAreEachTheirOwnAndAskedForWhateverTheirPath(t *testing.T) {
	s, _, _ := two(t)
	seen := map[string]bool{}
	for range 50 {
		path, err := s.newShot()
		if err != nil {
			t.Fatal(err)
		}
		if seen[path] {
			t.Fatalf("%s twice", path)
		}
		seen[path] = true
	}
	const path = "/home/ana & co/#1 100%/device-1.png"
	u, err := url.Parse(shotAt(path).URL)
	if err != nil || u.Query().Get("path") != path {
		t.Errorf("%v: asks for %q", err, u.Query().Get("path"))
	}
}
