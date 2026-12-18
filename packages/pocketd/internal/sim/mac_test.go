package sim

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"pocketd/internal/device"
)

func TestAButtonThatFillsTheScreenIsStillRead(t *testing.T) {
	got, err := parseAX([]byte(`[{"AXLabel":"Shop","role_description":"application","enabled":true,"frame":{"x":0,"y":0,"width":400,"height":800},"children":[
		{"AXLabel":"Continue","role_description":"Button","enabled":true,"frame":{"x":0,"y":0,"width":400,"height":800},"children":[
			{"AXLabel":"Skip","role_description":"Button","enabled":true,"frame":{"x":300,"y":0,"width":100,"height":80}}]}]}]`), upright)
	want := []device.Element{{Role: "button", Label: "Continue", Enabled: true, W: 1, H: 1}, {Role: "button", Label: "Skip", Enabled: true, X: .75, W: .25, H: .1}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
}

// helperSaying is a simulator's helper, as far as saying how it is held.
func helperSaying(t *testing.T, config http.HandlerFunc) (port int) {
	srv := httptest.NewServer(config)
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ = strconv.Atoi(p)
	return port
}

func TestAHelperThatNeverSaysHowItIsHeldDoesntKeepAScreenshot(t *testing.T) {
	gone := make(chan struct{})
	silent := helperSaying(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-gone:
		}
	})
	t.Cleanup(func() { close(gone) })
	done := make(chan turn, 1)
	go func() { done <- heldWithin(context.Background(), 50*time.Millisecond, silent, udid) }()
	select {
	case got := <-done:
		if got != upright {
			t.Errorf("held %d with nothing said", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the helper")
	}
	turned := helperSaying(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"orientation":"landscape_right"}`)) })
	if got := heldWithin(context.Background(), heldWait, turned, udid); got != landscapeRight {
		t.Errorf("held %d, not on its right side", got)
	}
}
