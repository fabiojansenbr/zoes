package sim

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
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
	s := New(func() []string { return nil }, t.TempDir())
	for _, c := range []struct{ method, path, body string }{
		{"GET", "api/ui?udid=../../etc", ""},
		{"POST", "api/start", `{"udid":"; rm -rf ~"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"appearance","value":"dark; rm"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"--json","value":"on"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"","value":"on"}`},
		{"POST", "api/ui", `{"udid":"` + udid + `","option":"appearance","value":"-d"}`},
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
	s := New(func() []string { return nil }, t.TempDir())
	s.helpers[udid], _ = strconv.Atoi(u.Port())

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
	if w := get(s, "GET", s.Path()+"helper/0000/stream.avcc", ""); w.Code != 404 {
		t.Fatalf("a simulator that isn't started: %d", w.Code)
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
