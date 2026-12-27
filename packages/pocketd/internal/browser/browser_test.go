package browser

import (
	"context"
	"encoding/json"
	"errors"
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

func TestAChatOpensOnTheDesktopThatShowsIt(t *testing.T) {
	var b Bridge
	var asked []string
	connect := func(name string, shows bool) {
		d := &Desktop{}
		d.Send = func(_ context.Context, r Request) error {
			asked = append(asked, name)
			if !shows {
				b.Answer(d, r.ID, Result{Error: NotShown})
			} else {
				b.Answer(d, r.ID, Result{Value: json.RawMessage(`"` + name + `"`)})
			}
			return nil
		}
		b.Connect(d)
	}
	call := func(tool string) (string, error) {
		asked = nil
		v, err := b.Call(t.Context(), "a", tool, nil)
		return string(v), err
	}
	connect("away", false)
	if _, err := call("browser_open"); err == nil || err.Error() != offScreen {
		t.Fatalf("no desktop shows the chat: %v", err)
	}
	connect("linked", true)
	connect("newest", false)
	if got, err := call("browser_open"); err != nil || got != `"linked"` || strings.Join(asked, " ") != "newest linked" {
		t.Fatalf("opened on %s, asking %v: %v", got, asked, err)
	}
	if got, err := call("browser_snapshot"); err != nil || got != `"linked"` || len(asked) != 1 {
		t.Fatalf("the tab moved to %s, asking %v: %v", got, asked, err)
	}
}

// fakeDesktops answer as the desktop app does: NotShown to open a tab or show a
// card in a chat they don't show, and "Use browser_open first" to a tab's tools
// when they don't hold its tab.
type fakeDesktops struct {
	shows, tabs map[string]bool
	asked       []string
}

func connectDesktops(t *testing.T, b *Bridge, names ...string) *fakeDesktops {
	f := &fakeDesktops{shows: map[string]bool{}, tabs: map[string]bool{}}
	for _, name := range names {
		d := &Desktop{}
		d.Send = func(_ context.Context, r Request) error {
			f.asked = append(f.asked, name)
			answer := Result{Value: json.RawMessage(`"` + name + `"`)}
			switch r.Tool {
			case "browser_open":
				if !f.tabs[name] && !f.shows[name] {
					answer = Result{Error: NotShown}
				}
				f.tabs[name] = answer.Error == ""
			case "request_secret":
				if !f.shows[name] {
					answer = Result{Error: NotShown}
				}
			default:
				if !f.tabs[name] {
					answer = Result{Error: "Use browser_open first"}
				}
			}
			b.Answer(d, r.ID, answer)
			return nil
		}
		t.Cleanup(b.Connect(d))
	}
	return f
}

func (f *fakeDesktops) call(t *testing.T, b *Bridge, tool string) (string, error) {
	f.asked = nil
	v, err := b.Call(t.Context(), "a", tool, json.RawMessage("{}"))
	return string(v), err
}

func TestATabClosedOnOneDesktopOpensOnTheOneNowShowingTheChat(t *testing.T) {
	var b Bridge
	f := connectDesktops(t, &b, "old", "new")
	f.shows["old"] = true
	if got, err := f.call(t, &b, "browser_open"); err != nil || got != `"old"` {
		t.Fatalf("opened on %s: %v", got, err)
	}
	f.tabs["old"], f.shows["old"], f.shows["new"] = false, false, true
	if got, err := f.call(t, &b, "browser_open"); err != nil || got != `"new"` || strings.Join(f.asked, " ") != "old new" {
		t.Fatalf("opened on %s, asking %v: %v", got, f.asked, err)
	}
	if got, err := f.call(t, &b, "browser_snapshot"); err != nil || got != `"new"` {
		t.Fatalf("the tab is on %s: %v", got, err)
	}
}

func TestACardTheTabsDesktopCannotShowLeavesTheTabWhereItIs(t *testing.T) {
	var b Bridge
	f := connectDesktops(t, &b, "old", "new")
	f.shows["old"] = true
	if _, err := f.call(t, &b, "browser_open"); err != nil {
		t.Fatal(err)
	}
	f.shows["old"] = false
	if _, err := f.call(t, &b, "request_secret"); err == nil || err.Error() != NotShown || strings.Join(f.asked, " ") != "old new" {
		t.Fatalf("asking %v: %v", f.asked, err)
	}
	if got, err := f.call(t, &b, "browser_snapshot"); err != nil || got != `"old"` || len(f.asked) != 1 {
		t.Fatalf("the tab moved to %s, asking %v: %v", got, f.asked, err)
	}
}
