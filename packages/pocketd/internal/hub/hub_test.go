package hub

import (
	"context"
	"testing"
	"time"
)

func TestPublishReachesEverySubscriber(t *testing.T) {
	h := New()
	a, _ := h.Subscribe()
	b, _ := h.Subscribe()
	h.Publish(map[string]int{"n": 1})
	for _, ch := range []<-chan []byte{a, b} {
		if got := string(<-ch); got != `{"n":1}` {
			t.Fatal(got)
		}
	}
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	h := New()
	slow, _ := h.Subscribe()
	for range buffer + 1 {
		h.Publish(1)
	}
	n := 0
	for range slow {
		n++
	}
	if n != buffer {
		t.Fatalf("got %d then close, want %d", n, buffer)
	}
}

func TestUnsubscribeTwiceIsSafe(t *testing.T) {
	h := New()
	_, stop := h.Subscribe()
	stop()
	stop()
	h.Publish(1)
}

func TestASubagentsItemReachesOnlySubscribersThatTakeThem(t *testing.T) {
	h := New()
	plain, _ := h.Subscribe()
	subs, _ := h.SubscribeSubagents()
	h.PublishSubagent(1)
	h.Publish(2)
	if got := string(<-subs); got != "1" {
		t.Fatal(got)
	}
	if got := string(<-plain); got != "2" {
		t.Fatalf("plain subscriber got %s first", got)
	}
}

func TestDrainWaitsForASubscriberFarBehindUntilItCatchesUpOrTheLimit(t *testing.T) {
	h := New()
	ch, _ := h.Subscribe()
	for range buffer / 2 {
		h.Publish(1)
	}
	if d := h.Drain(t.Context(), time.Minute); d != 0 {
		t.Fatalf("waited %v for a subscriber half a buffer behind", d)
	}
	h.Publish(1)
	if d := h.Drain(t.Context(), 20*time.Millisecond); d < 20*time.Millisecond {
		t.Fatalf("waited only %v for one that doesn't read", d)
	}
	ended, end := context.WithCancel(t.Context())
	end()
	if d := h.Drain(ended, time.Minute); d > 10*time.Second {
		t.Fatalf("waited %v past the end", d)
	}
	time.AfterFunc(10*time.Millisecond, func() { <-ch })
	if d := h.Drain(t.Context(), time.Minute); d == 0 || d > 10*time.Second {
		t.Fatalf("waited %v for one that caught up", d)
	}
}
