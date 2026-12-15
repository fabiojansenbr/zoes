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
