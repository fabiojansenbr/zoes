package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestOnlyTheChosenDesktopCanAnswer(t *testing.T) {
	var b Bridge
	d := &Desktop{}
	d.Send = func(ctx context.Context, r Request) error {
		if _, err := b.Call(ctx, "a", "browser_stop", nil); err == nil {
			t.Fatal("concurrent action")
		}
		b.Answer(&Desktop{}, r.ID, Result{Error: "wrong peer"})
		b.Answer(d, r.ID, Result{Value: json.RawMessage("{}")})
		return nil
	}
	remove := b.Connect(d)
	if _, err := b.Call(t.Context(), "a", "browser_open", nil); err != nil {
		t.Fatal(err)
	}
	remove()
	if _, err := b.Call(t.Context(), "a", "browser_open", nil); err == nil {
		t.Fatal("missing desktop")
	}
}

func TestCancelingPrivateInputWithdrawsOnlyTheOriginalCard(t *testing.T) {
	var b Bridge
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var id string
	var withdrawn bool
	d := &Desktop{Send: func(sendCtx context.Context, r Request) error {
		if id == "" {
			id = r.ID
			cancel()
			return nil
		}
		withdrawn = r.ID == id && r.Tool == Cancel && sendCtx.Err() == nil && r.AgentID == "agent"
		return nil
	}}
	defer b.Connect(d)()
	if _, err := b.Call(ctx, "agent", "request_secret", json.RawMessage("{}")); !errors.Is(err, context.Canceled) || !withdrawn {
		t.Fatal("card remained after cancellation", err)
	}
}

func TestACanceledActionHoldsTheChatUntilItsDesktopStopsOrLeaves(t *testing.T) {
	var b Bridge
	var sent []Request
	var cancel context.CancelFunc
	connect := func() (*Desktop, func()) {
		d := &Desktop{Send: func(_ context.Context, r Request) error {
			if sent = append(sent, r); r.Tool == "browser_act" {
				cancel()
			}
			return nil
		}}
		return d, b.Connect(d)
	}
	abandon := func() Request {
		t.Helper()
		sent = nil
		var ctx context.Context
		ctx, cancel = context.WithCancel(t.Context())
		if _, err := b.Call(ctx, "a", "browser_act", nil); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if len(sent) != 2 || sent[1].Tool != Cancel || sent[1].ID != sent[0].ID || sent[1].AgentID != "a" {
			t.Fatalf("the desktop was told %+v", sent)
		}
		if _, err := b.Call(t.Context(), "a", "browser_open", nil); err == nil || len(sent) != 2 {
			t.Fatalf("a second action overlapped the first: %v", err)
		}
		return sent[0]
	}
	free := func() {
		t.Helper()
		if len(b.busy) != 0 || len(b.waiting) != 0 {
			t.Fatalf("still held: %v %v", b.busy, b.waiting)
		}
	}

	d, leave := connect()
	r := abandon()
	b.Answer(&Desktop{}, r.ID, Result{Error: "wrong peer"})
	if !b.busy["a"] {
		t.Fatal("another desktop released the chat")
	}
	b.Answer(d, r.ID, Result{Error: "cancelled"})
	free()

	abandon()
	leave()
	free()
}

func TestADesktopLeavingMidRequestSaysItMayHaveTakenEffect(t *testing.T) {
	for _, closed := range []bool{true, false} {
		var b Bridge
		done := make(chan struct{})
		d := &Desktop{Done: done}
		leave := b.Connect(d)
		d.Send = func(context.Context, Request) error {
			if closed {
				close(done)
			} else {
				leave()
			}
			return nil
		}
		if _, err := b.Call(t.Context(), "a", "browser_act", nil); err == nil || !strings.Contains(err.Error(), "may still have taken effect") {
			t.Fatalf("connection closed %v: %v", closed, err)
		}
	}
}

func TestBrowserTabStaysOnItsDesktopUntilStopped(t *testing.T) {
	var b Bridge
	connect := func(name string) func() {
		d := &Desktop{}
		d.Send = func(_ context.Context, r Request) error {
			b.Answer(d, r.ID, Result{Value: json.RawMessage(name)})
			return nil
		}
		return b.Connect(d)
	}
	check := func(tool, want string) {
		t.Helper()
		got, err := b.Call(t.Context(), "a", tool, nil)
		if err != nil || string(got) != want {
			t.Fatalf("%s: %s %v", tool, got, err)
		}
	}
	defer connect("1")()
	check("browser_open", "1")
	defer connect("2")()
	check("browser_snapshot", "1")
	check("browser_open", "1")
	check("browser_stop", "1")
	check("browser_open", "2")
}

func TestInterruptedFillKeepsConsoleLockedUntilOriginalDesktopReleases(t *testing.T) {
	var b Bridge
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &Desktop{}
	var fill string
	released := false
	d.Send = func(_ context.Context, r Request) error {
		switch r.Tool {
		case "use_secret":
			fill = r.ID
			cancel()
			return nil
		case Cancel: // A fill under way answers only once it has released the page.
			return nil
		case "browser_console":
			if !released {
				t.Fatal("read the page log before release")
			}
			b.Answer(d, r.ID, Result{Error: "Use browser_open first"})
			return nil
		}
		b.Answer(d, r.ID, Result{Value: json.RawMessage(`{"ok":true}`)})
		return nil
	}
	defer b.Connect(d)()
	args := json.RawMessage(`{"secretRef":"one"}`)
	for _, tool := range []string{"browser_open", "request_secret"} {
		if _, err := b.Call(t.Context(), "a", tool, args); err != nil {
			t.Fatal(err)
		}
	}
	other := &Desktop{Send: func(context.Context, Request) error { t.Fatal("continuation reached a different desktop"); return nil }}
	defer b.Connect(other)()
	if _, err := b.Call(ctx, "a", "use_secret", args); !errors.Is(err, context.Canceled) || fill == "" {
		t.Fatal(err)
	}
	b.Answer(other, fill, Result{})
	if _, err := b.Call(t.Context(), "a", "browser_console", nil); err == nil {
		t.Fatal("unlocked before release")
	}
	released = true
	b.Answer(d, fill, Result{Value: json.RawMessage(`{"ok":true}`)})
	if _, err := b.Call(t.Context(), "a", "browser_console", nil); err == nil || err.Error() != "Use browser_open first" {
		t.Fatal(err)
	}
}

func TestApprovedCommandStaysWithItsDesktopWithoutATab(t *testing.T) {
	var b Bridge
	d := &Desktop{}
	d.Send = func(_ context.Context, r Request) error {
		b.Answer(d, r.ID, Result{Value: json.RawMessage(`{"ok":true}`)})
		return nil
	}
	defer b.Connect(d)()
	args := json.RawMessage(`{"secretRef":"once"}`)
	if _, err := b.Call(t.Context(), "a", "request_secret", args); err != nil {
		t.Fatal(err)
	}
	defer b.Connect(&Desktop{Send: func(context.Context, Request) error { t.Fatal("wrong desktop"); return nil }})()
	if _, err := b.Call(t.Context(), "a", "use_secret", json.RawMessage(`{"secretRef":"once","scope":"changed"}`)); err == nil {
		t.Fatal("wrong session consumed a valid reference")
	}
	if _, err := b.Call(t.Context(), "other", "use_secret", args); err == nil {
		t.Fatal("wrong agent")
	}
	if _, err := b.Call(t.Context(), "a", "use_secret", args); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(t.Context(), "a", "use_secret", args); err == nil {
		t.Fatal("reused approval")
	}
}

func TestAChatsTabOpensOnTheAppItWasLastSentFrom(t *testing.T) {
	var b Bridge
	connect := func(name string, phone bool) (*Desktop, func()) {
		d := &Desktop{Phone: phone}
		d.Send = func(_ context.Context, r Request) error {
			b.Answer(d, r.ID, Result{Value: json.RawMessage(`"` + name + `"`)})
			return nil
		}
		return d, b.Connect(d)
	}
	opens := func(want string) {
		t.Helper()
		got, err := b.Call(t.Context(), "a", "browser_open", nil)
		if err != nil || string(got) != `"`+want+`"` {
			t.Fatalf("opened on %s %v, want %s", got, err, want)
		}
		if _, err := b.Call(t.Context(), "a", "browser_stop", nil); err != nil {
			t.Fatal(err)
		}
	}
	phone, leave := connect("phone", true)
	opens("phone")
	desktop, quit := connect("desktop", false)
	defer quit()
	// A phone connected later than the desktop still waits to be the one sent from.
	_, later := connect("other phone", true)
	defer later()
	opens("desktop")
	b.Touch("a", phone)
	opens("phone")
	b.Touch("b", desktop)
	opens("phone")
	leave()
	opens("desktop")
	b.Touch("a", phone)
	opens("desktop")
}

func TestAPhonesScreenshotIsSavedHereForTheAgent(t *testing.T) {
	var b Bridge
	png := []byte("\x89PNG\r\n\x1a\nimage")
	d := &Desktop{Phone: true}
	d.Send = func(_ context.Context, r Request) error {
		raw, _ := json.Marshal(map[string]string{"image": base64.StdEncoding.EncodeToString(png), "format": "png"})
		b.Answer(d, r.ID, Result{Value: raw})
		return nil
	}
	defer b.Connect(d)()
	got, err := b.Call(t.Context(), "a", "browser_screenshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	var shot struct{ Path string }
	if json.Unmarshal(got, &shot) != nil || !strings.HasSuffix(shot.Path, ".png") {
		t.Fatalf("answer %s", got)
	}
	defer os.Remove(shot.Path)
	if saved, err := os.ReadFile(shot.Path); err != nil || string(saved) != string(png) {
		t.Fatalf("saved %q %v", saved, err)
	}
	d.Send = func(_ context.Context, r Request) error {
		b.Answer(d, r.ID, Result{Value: json.RawMessage(`{"path":"/etc/passwd"}`)})
		return nil
	}
	if got, err := b.Call(t.Context(), "a", "browser_screenshot", nil); err == nil {
		t.Fatalf("a phone named a path here: %s", got)
	}
}

// The phone decodes requests by the golden file the protocol package checks too.
func TestARequestIsSentAsTheGoldenFileSaysTheAppsRead(t *testing.T) {
	r := Request{"browser.request", "QZ7KX2M4TFJ3YB6WNAEGRCV5DH", "a1", "browser_act", json.RawMessage(`{"action":"fill","ref":"k3x9-2","value":"zoes"}`), 1766440000000}
	got, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../proto/testdata/golden/server/browser_request.json")
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Compact(&want, raw); err != nil {
		t.Fatal(err)
	}
	if string(got) != want.String() {
		t.Fatalf("got %s\nwant %s", got, want.String())
	}
}
