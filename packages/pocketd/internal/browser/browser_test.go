package browser

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestOnlyTheChosenDesktopCanAnswerAndCancellationReleasesTheChat(t *testing.T) {
	var b Bridge
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &Desktop{}
	attempts := 0
	d.Send = func(ctx context.Context, r Request) error {
		if _, err := b.Call(ctx, "a", "browser_stop", nil); err == nil {
			t.Fatal("concurrent action")
		}
		attempts++
		b.Answer(&Desktop{}, r.ID, Result{Error: "wrong peer"})
		if attempts == 1 {
			cancel()
		} else {
			b.Answer(d, r.ID, Result{Value: json.RawMessage("{}")})
		}
		return nil
	}
	remove := b.Connect(d)
	if _, err := b.Call(ctx, "a", "browser_open", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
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
		withdrawn = r.ID == id && r.Tool == "cancel_secret" && sendCtx.Err() == nil && r.AgentID == "agent"
		return nil
	}}
	defer b.Connect(d)()
	if _, err := b.Call(ctx, "agent", "request_secret", json.RawMessage("{}")); !errors.Is(err, context.Canceled) || !withdrawn {
		t.Fatal("card remained after cancellation", err)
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
