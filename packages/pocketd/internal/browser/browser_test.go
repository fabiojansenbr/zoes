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
