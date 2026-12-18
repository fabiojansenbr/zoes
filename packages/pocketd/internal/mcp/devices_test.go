package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"pocketd/internal/device"
	"pocketd/internal/sim"
)

// phone is a driver of one device, which keeps what was done to it. What these tests don't use is left nil.
type phone struct {
	device.Driver
	udid string
	did  []string
	dead []device.Crash
}

func (p *phone) Owns(udid string) bool { return udid == p.udid }
func (p *phone) Devices(context.Context) ([]device.Device, error) {
	return []device.Device{{UDID: p.udid, Name: "Phone " + p.udid, OS: "1", Platform: device.IOS}}, nil
}
func (p *phone) Start(context.Context, string) error { p.did = append(p.did, "start"); return nil }
func (p *phone) Erase(context.Context, string) error { p.did = append(p.did, "erase"); return nil }
func (p *phone) Elements(context.Context, string) ([]device.Element, error) {
	return []device.Element{{Role: "button", Label: "Sign in", W: .5, H: .5}}, nil
}
func (p *phone) Act(_ context.Context, _ string, a device.Act) error {
	p.did = append(p.did, a.Kind+" "+a.Text)
	return nil
}

func (p *phone) Crashes(context.Context, string) ([]device.Crash, error) { return p.dead, nil }
func (p *phone) Logs(_ context.Context, _ string, q device.LogAsk, on func(device.Line)) error {
	on(device.Line{Level: "error", App: q.App, Tag: "Shop", Text: "Cart is empty"})
	on(device.Line{Level: "debug", App: q.App, Tag: "Shop", Text: "Drew the cart"})
	return nil
}

type farDevices struct {
	far *sim.Service
}

func (farDevices) List() []sim.Machine {
	return []sim.Machine{{ID: "mac", Name: "Mac mini", Online: true}, {ID: "work", Name: "Work", Online: true}}
}
func (f farDevices) Dial(context.Context, string) (net.Conn, error) {
	near, far := net.Pipe()
	go f.far.Tunnel(far)
	return near, nil
}

// gatedHost asks before an agent uses another machine.
type gatedHost struct {
	*host
	asked []string
	no    bool
}

func (h *gatedHost) AuthorizeMachine(_ context.Context, _, id, action, title string, _ bool) (string, error) {
	h.asked = append(h.asked, id+" "+action+" "+title)
	if h.no {
		return "", errors.New("No")
	}
	return "full", nil
}

type deviceRig struct {
	here, there *phone
	host        *gatedHost
	shown       []string
	tools       *Toolkit
	call        func(name, args string) (text string, ok bool)
}

func newDeviceRig(t *testing.T) *deviceRig {
	t.Helper()
	r := &deviceRig{here: &phone{udid: "avd:pixel"}, there: &phone{udid: "IPHONE"}, host: &gatedHost{host: newFixture(t).host}}
	r.host.envs = &fakeEnvironments{list: []Environment{{ID: "mac"}}}
	s := sim.With(t.TempDir(), r.here)
	s.Machines = farDevices{sim.With(t.TempDir(), r.there)}
	r.tools = NewToolkit(r.host)
	r.tools.Devices = &Devices{Service: s, Show: func(agent, host, udid string) { r.shown = append(r.shown, agent+" "+host+" "+udid) }}
	r.call = func(name, args string) (string, bool) {
		res, _ := r.tools.Call(t.Context(), Grant{Terminal: "t-parent"}, "device_"+name, json.RawMessage(args))
		b, _ := json.Marshal(res["content"])
		return string(b), res["isError"] != true
	}
	return r
}

func TestAnAgentIsToldOfTheDevicesOnMachinesItMayUse(t *testing.T) {
	r := newDeviceRig(t)
	got, ok := r.call("list", `{}`)
	if !ok || !strings.Contains(got, "avd:pixel") || !strings.Contains(got, "mac/IPHONE") || strings.Contains(got, "Work") {
		t.Fatal(got)
	}
}

func TestADeviceElsewhereIsAskedForOnceAndShownBesideTheChat(t *testing.T) {
	r := newDeviceRig(t)
	if got, ok := r.call("open", `{"device":"mac/IPHONE"}`); !ok {
		t.Fatal(got)
	}
	if got, ok := r.call("act", `{"device":"mac/IPHONE","action":"type","text":"hi"}`); !ok {
		t.Fatal(got)
	}
	if want := []string{"mac run Phone IPHONE"}; !slices.Equal(r.host.asked, want) {
		t.Errorf("asked %v", r.host.asked)
	}
	if want := []string{"parent mac IPHONE"}; !slices.Equal(r.shown, want) {
		t.Errorf("shown %v", r.shown)
	}
	if want := []string{"start", "type hi"}; !slices.Equal(r.there.did, want) {
		t.Errorf("did %v", r.there.did)
	}
}

func TestADeviceTheUserRefusedIsNeitherShownNorUsable(t *testing.T) {
	r := newDeviceRig(t)
	r.host.no = true
	if got, ok := r.call("open", `{"device":"mac/IPHONE"}`); ok {
		t.Fatal(got)
	}
	for _, c := range [][2]string{{"act", `{"device":"mac/IPHONE","action":"key","key":"home"}`}, {"snapshot", `{"device":"mac/IPHONE"}`}, {"erase", `{"device":"mac/IPHONE"}`}} {
		if got, ok := r.call(c[0], c[1]); ok {
			t.Errorf("%s: %s", c[0], got)
		}
	}
	if len(r.shown) != 0 || len(r.there.did) != 0 {
		t.Fatalf("shown %v, did %v", r.shown, r.there.did)
	}
}

func TestADeviceIsErasedOnlyAfterAYes(t *testing.T) {
	r := newDeviceRig(t)
	var asked []string
	say := errors.New("The user said no")
	r.tools.Devices.Approve = func(_ context.Context, agent, what string) error {
		asked = append(asked, agent+": "+what)
		return say
	}
	r.call("open", `{"device":"avd:pixel"}`)
	if got, ok := r.call("erase", `{"device":"avd:pixel"}`); ok || !strings.Contains(got, "said no") {
		t.Fatal(got)
	}
	say = nil
	if got, ok := r.call("erase", `{"device":"avd:pixel"}`); !ok {
		t.Fatal(got)
	}
	if want := []string{"start", "erase"}; !slices.Equal(r.here.did, want) || !slices.Equal(asked, []string{"parent: Erase Phone avd:pixel", "parent: Erase Phone avd:pixel"}) {
		t.Fatalf("did %v, asked %v", r.here.did, asked)
	}
}

func TestAnActMissingItsPointOrTextIsRefused(t *testing.T) {
	r := newDeviceRig(t)
	r.call("open", `{"device":"avd:pixel"}`)
	for _, args := range []string{`"action":"tap"`, `"action":"tap","x":0.5`, `"action":"swipe","x":0,"y":0`, `"action":"type"`, `"action":"shake"`, `"action":"scroll"`} {
		if got, ok := r.call("act", `{"device":"avd:pixel",`+args+`}`); ok {
			t.Errorf("%s: %s", args, got)
		}
	}
	// A null is no point, though it reads as 0, and neither is one off the screen.
	for _, args := range []string{`"action":"tap","x":null,"y":0`, `"action":"swipe","x":0,"y":0,"toX":null,"toY":1`, `"action":"drag","x":0,"y":0,"toX":"1","toY":1`, `"action":"tap","x":1.5,"y":0`, `"action":"swipe","x":0,"y":0,"toX":0,"toY":-1`} {
		if got, ok := r.call("act", `{"device":"avd:pixel",`+args+`}`); ok {
			t.Errorf("%s: %s", args, got)
		}
	}
	// The very corner is a point.
	if got, ok := r.call("act", `{"device":"avd:pixel","action":"tap","x":0,"y":0}`); !ok {
		t.Error(got)
	}
}

func TestAnAgentReadsTheUsersNotesAndClosesThem(t *testing.T) {
	r := newDeviceRig(t)
	s := r.tools.Devices.Service
	w := httptest.NewRecorder()
	body := `{"host":"mac","udid":"IPHONE","device":"iPhone","picture":"data:image/png;base64,iVBORw0KGgo=","notes":[{"n":1,"text":"Too small","on":{"label":"Sign in"}}]}`
	s.ServeHTTP(w, httptest.NewRequest("POST", s.Path()+"api/notes", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	if got, ok := r.call("notes", `{"device":"mac/IPHONE"}`); !ok || !strings.Contains(got, "Too small") || !strings.Contains(got, "open") {
		t.Fatal(got)
	}
	if got, ok := r.call("note_close", `{"device":"mac/IPHONE","note":1,"status":"done","reply":"x"}`); ok {
		t.Fatal(got)
	}
	if got, ok := r.call("note_close", `{"device":"mac/IPHONE","note":1,"status":"fixed","reply":"Made it taller"}`); !ok {
		t.Fatal(got)
	}
	if got, _ := r.call("notes", `{"device":"mac/IPHONE"}`); !strings.Contains(got, "fixed") || !strings.Contains(got, "Made it taller") {
		t.Fatal(got)
	}
}

func TestAnAgentIsToldAnActCrashedTheAppAndReadsWhy(t *testing.T) {
	r := newDeviceRig(t)
	r.call("open", `{"device":"mac/IPHONE"}`)
	if got, _ := r.call("act", `{"device":"mac/IPHONE","action":"key","key":"home"}`); strings.Contains(got, "crashed") {
		t.Fatal(got)
	}
	r.there.dead = []device.Crash{{ID: "c1", At: time.Now().Add(time.Second).UnixMilli(), App: "dev.zoes.demo", What: "Index out of range", Where: "main.swift:29", Stack: []string{"Main.total"}}}
	if got, _ := r.call("act", `{"device":"mac/IPHONE","action":"key","key":"home"}`); !strings.Contains(got, "Index out of range") || strings.Contains(got, "Main.total") {
		t.Fatal(got)
	}
	if got, _ := r.call("act", `{"device":"mac/IPHONE","action":"key","key":"home"}`); strings.Contains(got, "crashed") {
		t.Fatal("told twice: " + got)
	}
	if got, ok := r.call("crashes", `{"device":"mac/IPHONE"}`); !ok || !strings.Contains(got, "Main.total") {
		t.Fatal(got)
	}
	if got, ok := r.call("logs", `{"device":"mac/IPHONE","app":"dev.zoes.demo","level":"warn"}`); !ok || !strings.Contains(got, "error Shop: Cart is empty") || strings.Contains(got, "Drew") {
		t.Fatal(got)
	}
}
