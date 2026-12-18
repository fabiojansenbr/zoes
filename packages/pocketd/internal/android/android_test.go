package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/device"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestTheSdkIsFoundWhereItIsWhenTheEnvironmentPointsNowhere(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the place it falls back to is Linux's")
	}
	home := t.TempDir()
	env := []string{"PATH=", "ANDROID_HOME=" + filepath.Join(home, "gone"), "ANDROID_AVD_HOME=" + filepath.Join(home, "avds")}
	if s := find(env, home); s.root != "" {
		t.Fatalf("found %q", s.root)
	}
	write(t, filepath.Join(home, "Android/Sdk/emulator/emulator"), "")
	s := find(env, home)
	if s.root != filepath.Join(home, "Android/Sdk") || s.avds[0] != filepath.Join(home, "avds") {
		t.Fatalf("%+v", s)
	}
}

func TestAnSdkWithBothToolsWinsOverOneThatLacksAdb(t *testing.T) {
	home := t.TempDir()
	half, tools, whole := filepath.Join(home, "half"), filepath.Join(home, "tools"), filepath.Join(home, "whole")
	write(t, sdk{root: tools}.adb(), "")
	// Only these are looked in: the machine the test runs on may have an SDK of its own.
	roots := []string{"", tools, half, whole}
	if got := pick(roots); got != tools {
		t.Fatalf("found %q", got)
	}
	// Alone it is still found, for Setup to say what it lacks.
	write(t, sdk{root: half}.emulator(), "")
	if got := pick(roots); got != half {
		t.Fatalf("found %q", got)
	}
	write(t, sdk{root: whole}.emulator(), "")
	write(t, sdk{root: whole}.adb(), "")
	if got := pick(roots); got != whole {
		t.Fatalf("found %q", got)
	}
	// Where the environment says is looked in first.
	if s := find([]string{"PATH=", "ANDROID_HOME=" + whole}, home); s.root != whole {
		t.Fatalf("found %q", s.root)
	}
}

func TestDevicesAreLookedForInTheEmulatorsOrderAndNowhereTwice(t *testing.T) {
	home := t.TempDir()
	env := []string{
		"ANDROID_AVD_HOME=" + filepath.Join(home, "z"),
		"ANDROID_USER_HOME=" + filepath.Join(home, "y"),
		"ANDROID_EMULATOR_HOME=" + filepath.Join(home, ".android"),
	}
	want := []string{filepath.Join(home, "z"), filepath.Join(home, "y", "avd"), filepath.Join(home, ".android", "avd")}
	if runtime.GOOS == "linux" {
		want = append(want, filepath.Join(home, ".config", ".android", "avd"))
	}
	if got := avdHomes(env, home); !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestOnlyDevicesWhoseFilesAreThereAreListed(t *testing.T) {
	home := t.TempDir()
	add := func(name, config string) {
		write(t, filepath.Join(home, name+".ini"), "path="+filepath.Join(home, name+".avd")+"\ntarget=android-35\n")
		if config != "" {
			write(t, filepath.Join(home, name+".avd", "config.ini"), config)
		}
	}
	add("Pixel_8", "hw.lcd.width = 1080\n")
	add("named", "avd.ini.displayname=My phone\n")
	add("unmounted", "")
	var got []string
	for _, a := range (sdk{avds: []string{filepath.Join(home, "none"), home}}).list() {
		got = append(got, a.name+"/"+a.title+"/"+a.os)
	}
	if !slices.Equal(got, []string{"Pixel_8/Pixel 8/Android 15", "named/My phone/Android 15"}) {
		t.Fatalf("%v", got)
	}
}

func TestANewDeviceBootsTheNewestPhoneImageAndIsThenListed(t *testing.T) {
	abi := map[string]string{"amd64": "x86_64", "arm64": "arm64-v8a"}[runtime.GOARCH]
	root, avds := t.TempDir(), filepath.Join(t.TempDir(), "avd")
	s := sdk{root: root, avds: []string{avds}}
	if _, err := s.create(); err == nil {
		t.Fatal("made a device of nothing")
	}
	for _, at := range []string{"android-34/google_apis/" + abi, "android-36/google_apis_playstore/" + abi, "android-99/android-wear/" + abi, "android-98/google_apis/mips"} {
		write(t, filepath.Join(root, "system-images", at, "system.img"), "")
	}
	for _, title := range []string{"Pixel 9", "Pixel 9 (2)"} {
		a, err := s.create()
		if err != nil || a.title != title || a.os != "Android 16" {
			t.Fatalf("%+v %v", a, err)
		}
		c := readINI(filepath.Join(avds, a.name+".avd", "config.ini"))
		if c["image.sysdir.1"] != "system-images/android-36/google_apis_playstore/"+abi+"/" || c["PlayStore.enabled"] != "yes" {
			t.Fatalf("%v", c)
		}
	}
	if got := s.list(); len(got) != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestDevicesMadeAtOnceEachGetANameOfTheirOwn(t *testing.T) {
	abi := map[string]string{"amd64": "x86_64", "arm64": "arm64-v8a"}[runtime.GOARCH]
	root, avds := t.TempDir(), filepath.Join(t.TempDir(), "avd")
	s := sdk{root: root, avds: []string{avds}}
	write(t, filepath.Join(root, "system-images", "android-36", "google_apis", abi, "system.img"), "")
	names := make([]string, 16)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range names {
		wg.Go(func() {
			<-start
			a, err := s.create()
			if err != nil {
				t.Error(err)
			}
			names[i] = a.name
		})
	}
	close(start)
	wg.Wait()
	slices.Sort(names)
	if got := slices.Compact(slices.Clone(names)); len(got) != len(names) || len(s.list()) != len(names) {
		t.Fatalf("%d devices are %v, %d listed", len(names), names, len(s.list()))
	}
}

func TestReleasesAreNamedAsTheUserKnowsThem(t *testing.T) {
	for target, want := range map[string]string{"android-36": "Android 16", "android-33": "Android 13", "android-32": "Android 12L", "android-30": "Android 11", "android-21": "Android API 21", "": "Android"} {
		if got := release(target); got != want {
			t.Errorf("%q: %q", target, got)
		}
	}
}

const dump = `UI hierchary dumped to: /dev/tty
<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0"><node class="android.widget.FrameLayout" text="" content-desc="" bounds="[0,0][1000,2000]" enabled="true">
<node class="android.widget.LinearLayout" text="" content-desc="" clickable="true" enabled="true" bounds="[0,200][1000,400]">
<node class="android.widget.TextView" text="Wi-Fi" content-desc="" enabled="true" bounds="[100,200][500,300]"/>
<node class="android.widget.Switch" text="" content-desc="Turn on" clickable="true" checkable="true" checked="true" enabled="true" bounds="[800,200][1000,400]"/></node>
<node class="android.widget.EditText" resource-id="dev.zoes:id/pass" text="secret" hint="Password" password="true" content-desc="" enabled="true" bounds="[0,1000][1000,1200]"/>
<node class="android.view.View" text="" content-desc="" enabled="true" bounds="[0,1300][10,1310]"/>
</node></hierarchy>`

func TestTheScreenIsReadAsWhatCanBePressedAndSaid(t *testing.T) {
	got, err := parseScreen(dump)
	want := []device.Element{
		{Role: "button", Label: "Wi-Fi", Enabled: true, Y: .1, W: 1, H: .1},
		{Role: "text", Label: "Wi-Fi", Enabled: true, X: .1, Y: .1, W: .4, H: .05},
		{Role: "switch", Label: "Turn on", Value: "on", Enabled: true, X: .8, Y: .1, W: .2, H: .1},
		{ID: "pass", Role: "secure textfield", Label: "Password", Enabled: true, Y: .5, W: 1, H: .1},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTheAppInstalledLastIsTheOneJustInstalled(t *testing.T) {
	if got := newest("  Package [a.b] (1):\n    lastUpdateTime=2026-12-18 12:00:19\n  Package [dev.zoes.demo] (2):\n    lastUpdateTime=2026-12-18 13:00:00\n  Package [c] (3):\n    lastUpdateTime=2025-01-01 00:00:00\n"); got != "dev.zoes.demo" {
		t.Fatal(got)
	}
}

func TestSettingsGoToAndroidAndBackUnderThePagesNames(t *testing.T) {
	got := parseSettings("Night mode: yes\r\n1.15\r\n0\r\n1\r\ntrue\r\n")
	want := map[string]any{"appearance": "dark", "text-size": "extra-large", "reduce-motion": "on", "increase-contrast": "on", "show-borders": "on"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %v", k, got[k])
		}
	}
	if got := parseSettings("Night mode: no\nnull\nnull\nnull\n\n"); got["text-size"] != "large" || got["reduce-motion"] != "off" {
		t.Errorf("never set: %v", got)
	}
	for _, bad := range [][2]string{{"voiceover", "on"}, {"text-size", "huge"}, {"reduce-motion", "maybe"}} {
		if _, err := settingCommand(bad[0], bad[1]); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}

func TestWhatGoesToTheDevicesShellStaysOneWord(t *testing.T) {
	if got := quote(`a'; rm -rf /; '`); got != `'a'\''; rm -rf /; '\'''` {
		t.Fatal(got)
	}
	for text, want := range map[string]bool{"hello world": true, "ação": false, "50%spare": false, "two\nlines": false} {
		if plain(text) != want {
			t.Errorf("%q", text)
		}
	}
}

func TestATouchLandsWhereItWasSeenWhicheverWayTheDeviceIsTurned(t *testing.T) {
	// The top left of the picture as shown.
	for turn, want := range map[int][2]float64{0: {.1, .2}, 1: {.8, .1}, 2: {.9, .8}, 3: {.2, .9}} {
		if x, y := natural(.1, .2, turn); !near(x, want[0]) || !near(y, want[1]) {
			t.Errorf("turned %d: %v, %v", turn, x, y)
		}
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

// console stands for the emulator's own server, in its wire format.
type console struct {
	mu    sync.Mutex
	calls []string
	// refuse is how many of the next calls fail, as one does that never got to the device.
	refuse int
}

func (c *console) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer secret" {
		w.Header().Set("Grpc-Status", "16")
		w.Header().Set("Grpc-Message", "no%20token")
		return
	}
	w.Header().Set("Content-Type", "application/grpc")
	w.Header().Set("Trailer", "Grpc-Status")
	status := "0"
	defer func() { w.Header().Set("Grpc-Status", status) }()
	body, _ := io.ReadAll(r.Body)
	send := func(m msg) {
		head := make([]byte, 5)
		binary.BigEndian.PutUint32(head[1:], uint32(len(m)))
		w.Write(append(head, m...))
		w.(http.Flusher).Flush()
	}
	method := filepath.Base(r.URL.Path)
	if method == "streamScreenshot" {
		format := msg{}.int(1, rgba8888).bytes(2, msg{}.int(1, 3)).int(3, 4).int(4, 2)
		send(msg{}.bytes(1, format).bytes(4, bytes.Repeat([]byte{200, 30, 30, 255}, 8)))
		<-r.Context().Done()
		return
	}
	note := method
	_ = fields(body[5:], func(f int, n uint64, data []byte) {
		if method == "sendTouch" {
			_ = fields(data, func(f int, n uint64, _ []byte) { note += " " + strconv.Itoa(f) + "=" + strconv.Itoa(int(n)) })
			return
		}
		note += " " + strconv.Itoa(f) + "=" + strconv.Itoa(int(n)) + string(data)
	})
	c.mu.Lock()
	refused := c.refuse > 0
	if refused {
		c.refuse--
		note = "refused " + note
		status = "14"
	}
	c.calls = append(c.calls, note)
	c.mu.Unlock()
	if !refused {
		send(nil)
	}
}

func emulated(t *testing.T, token string) (*screen, *console) {
	t.Helper()
	c := &console{}
	srv := httptest.NewUnstartedServer(c)
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	srv.Config.Protocols = p
	srv.Start()
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	s := newScreen(emulator{serial: "emulator-1", grpc: port, token: token}, sdk{})
	s.size = [2]int{100, 200}
	t.Cleanup(s.close)
	return s, c
}

func TestAFrameReachesTheViewerWholeWithoutWaitingForTheNext(t *testing.T) {
	s, _ := emulated(t, "secret")
	srv := httptest.NewServer(http.HandlerFunc(s.serveMJPEG))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	// The emulator sends one frame and stays still, so everything up to the next boundary has to be here already.
	var got []byte
	for b := make([]byte, 4096); bytes.Count(got, []byte("--"+boundary)) < 2; {
		n, err := res.Body.Read(b)
		if err != nil {
			t.Fatalf("%v after %q", err, got)
		}
		got = append(got, b[:n]...)
	}
	_, part, _ := bytes.Cut(got, []byte("\r\n\r\n"))
	img, err := jpeg.Decode(bytes.NewReader(part))
	if err != nil || img.Bounds().Dx() != 4 || img.Bounds().Dy() != 2 {
		t.Fatalf("%v", err)
	}
}

func TestThePagesInputReachesTheEmulatorAndAFingerIsNeverLeftDown(t *testing.T) {
	s, c := emulated(t, "secret")
	srv := httptest.NewServer(http.HandlerFunc(s.serveInput))
	defer srv.Close()
	ws, _, err := websocket.Dial(t.Context(), strings.Replace(srv.URL, "http", "ws", 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := ws.Read(t.Context())
	if err != nil || b[0] != tagScreen || string(b[1:]) != `{"height":2,"orientation":"landscape_right","width":4}` {
		t.Fatalf("%q %v", b, err)
	}
	send := func(tag byte, body string) {
		if err := ws.Write(t.Context(), websocket.MessageBinary, append([]byte{tag}, body...)); err != nil {
			t.Fatal(err)
		}
	}
	send(tagButton, `{"button":"back"}`)
	send(tagKey, `{"type":"down","usage":4}`)
	send(tagTouch, `{"type":"begin","x":0.5,"y":0.25}`)
	want := "sendKey 2=2 4=0GoBack | sendKey 3=458756 | sendTouch 1=25 2=100 4=1"
	calls := func() string { c.mu.Lock(); defer c.mu.Unlock(); return strings.Join(c.calls, " | ") }
	eventually(t, func() bool { return calls() == want }, calls)
	ws.CloseNow()
	eventually(t, func() bool { return calls() == want+" | sendTouch 1=25 2=100" }, calls)
}

func TestALiftTheEmulatorNeverGotIsSentAgainWhenThePageGoes(t *testing.T) {
	s, c := emulated(t, "secret")
	srv := httptest.NewServer(http.HandlerFunc(s.serveInput))
	defer srv.Close()
	ws, _, err := websocket.Dial(t.Context(), strings.Replace(srv.URL, "http", "ws", 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	// The screen is told of once its picture is here, which says which way up a touch goes.
	if _, _, err := ws.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	send := func(body string) {
		if err := ws.Write(t.Context(), websocket.MessageBinary, append([]byte{tagTouch}, body...)); err != nil {
			t.Fatal(err)
		}
	}
	calls := func() string { c.mu.Lock(); defer c.mu.Unlock(); return strings.Join(c.calls, " | ") }
	send(`{"type":"begin","x":0.5,"y":0.25}`)
	want := "sendTouch 1=25 2=100 4=1"
	eventually(t, func() bool { return calls() == want }, calls)
	c.mu.Lock()
	c.refuse = 1
	c.mu.Unlock()
	send(`{"type":"end","x":0.5,"y":0.25}`)
	want += " | refused sendTouch 1=25 2=100"
	eventually(t, func() bool { return calls() == want }, calls)
	ws.CloseNow()
	eventually(t, func() bool { return calls() == want+" | sendTouch 1=25 2=100" }, calls)
}

func eventually(t *testing.T, ok func() bool, got func() string) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("got %s", got())
		}
	}
}

func TestARefusalSaysWhy(t *testing.T) {
	s, _ := emulated(t, "wrong")
	if err := s.press(t.Context(), "home"); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Fatal(err)
	}
}

func TestAnEmulatorThatDiedLeavesNoneRunning(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the discovery directory is Linux's")
	}
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	write(t, filepath.Join(dir, "avd/running/pid_1.ini"), "port.serial="+port+"\navd.name=zz_pixel\navd.id=zz_pixel\ngrpc.port=8554\ngrpc.token=secret\n")
	if got := running()["zz_pixel"]; got != (emulator{"emulator-" + port, 8554, "secret"}) {
		t.Fatalf("%+v", got)
	}
	ln.Close()
	if _, on := running()["zz_pixel"]; on {
		t.Fatal("still running")
	}
}

// upAs stands for an emulator that runs under name: the file it keeps while it does, and its console's port open.
func upAs(t *testing.T, name string) net.Listener {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	write(t, filepath.Join(dir, "avd/running/pid_1.ini"), "port.serial="+port+"\navd.id="+name+"\ngrpc.port=8554\ngrpc.token=secret\n")
	return ln
}

func TestAnEmulatorThatWontStopKeepsItsScreen(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the discovery directory is Linux's")
	}
	ln := upAs(t, "zz_stuck")
	// An adb that can't reach the device, which is how an order to stop gets lost.
	root := t.TempDir()
	write(t, sdk{root: root}.emulator(), "")
	write(t, sdk{root: root}.adb(), "#!/bin/sh\necho 'error: device offline' >&2\nexit 1\n")
	m := New(func() []string { return []string{"PATH=", "ANDROID_HOME=" + root} }, t.TempDir())
	udid := Prefix + "zz_stuck"
	t.Cleanup(func() { m.drop(udid) })
	s, err := m.screen(udid)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(t.Context(), udid); err == nil || !strings.Contains(err.Error(), "device offline") {
		t.Fatalf("stopped: %v", err)
	}
	if again, _ := m.screen(udid); again != s {
		t.Fatal("whoever watched it was cut off")
	}
	ln.Close()
	if err := m.Stop(t.Context(), udid); err != nil || m.screens[udid] != nil {
		t.Fatalf("one that is gone keeps its screen: %v", err)
	}
}

func TestNoAppIsMadeUpForAnEmulatorThatIsOff(t *testing.T) {
	m := New(func() []string { return nil }, t.TempDir())
	if app, err := m.App(t.Context(), Prefix+"zz_off", "dev.zoes.demo"); err == nil {
		t.Fatalf("%+v", app)
	}
}

func TestTheEmulatorsOwnReasonIsWhatTheUserReads(t *testing.T) {
	log := filepath.Join(t.TempDir(), "e.log")
	write(t, log, "INFO         | Boot\nERROR        | Running multiple emulators with the same AVD\nINFO | bye\n")
	if got := whyExited(log); got != "The emulator didn't start: Running multiple emulators with the same AVD" {
		t.Fatal(got)
	}
}
