package device

import (
	"context"
	"math"
	"testing"
)

type touched struct {
	phase Phase
	at    []Point
}

func play(ctx context.Context, a Act) []touched {
	var out []touched
	_ = Gesture(ctx, a, func(_ context.Context, p Phase, at ...Point) error {
		out = append(out, touched{p, at})
		return nil
	})
	return out
}

func TestEveryGestureLiftsTheFingersWhereItEnds(t *testing.T) {
	for _, kind := range Touches {
		a := Act{Kind: kind, X: .5, Y: .5, X2: .2, Y2: .9, Scale: 2}
		all := play(t.Context(), a)
		down := 0
		for _, v := range all {
			switch v.phase {
			case Begin:
				down++
			case End:
				down--
			}
		}
		last := all[len(all)-1]
		if down != 0 || last.phase != End {
			t.Errorf("%s leaves %d down, ends %v", kind, down, last)
		}
		if (kind == "swipe" || kind == "drag") && last.at[0] != (Point{.2, .9}) {
			t.Errorf("%s ends at %v", kind, last.at)
		}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if all := play(gone, Act{Kind: "drag", X2: 1}); all[len(all)-1].phase != End {
		t.Error("a drag cut short leaves the finger down")
	}
}

func TestAPinchPartsTheFingersAsMuchAsItZooms(t *testing.T) {
	apart := func(v touched) float64 { return v.at[1].Y - v.at[0].Y }
	for _, scale := range []float64{.5, 2, 4} {
		all := play(t.Context(), Act{Kind: "pinch", X: .5, Y: .5, Scale: scale})
		if got := apart(all[len(all)-1]) / apart(all[0]); math.Abs(got-scale) > .01 {
			t.Errorf("a pinch of %v zooms %v", scale, got)
		}
	}
}
