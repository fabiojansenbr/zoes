package device

import (
	"context"
	"errors"
	"math"
	"time"
)

// Point is a place on the screen, in fractions of it.
type Point struct{ X, Y float64 }

// Phase is what the fingers of a touch do.
type Phase string

const (
	Begin Phase = "begin"
	Move  Phase = "move"
	End   Phase = "end"
)

// Touches are the acts that are done with fingers.
var Touches = []string{"tap", "double_tap", "hold", "swipe", "drag", "pinch"}

const (
	tapFor  = 60 * time.Millisecond
	holdFor = 900 * time.Millisecond
	// stepFor is between two places of a moving finger, near a screen's own pace.
	stepFor = 18 * time.Millisecond
)

// Gesture plays a's touches, one of Touches: touch puts the fingers, one or two, where at says. A finger once down is
// always lifted, even when ctx ends on the way.
func Gesture(ctx context.Context, a Act, touch func(ctx context.Context, p Phase, at ...Point) error) error {
	from, to := Point{a.X, a.Y}, Point{a.X2, a.Y2}
	press := func(hold time.Duration) error {
		if err := touch(ctx, Begin, from); err != nil {
			return err
		}
		pause(ctx, hold)
		return touch(context.WithoutCancel(ctx), End, from)
	}
	// travel takes the fingers along at, then stops a moment, so what was dragged stays where they did.
	travel := func(steps int, before, rest time.Duration, at func(k float64) []Point) error {
		if err := touch(ctx, Begin, at(0)...); err != nil {
			return err
		}
		pause(ctx, before)
		var cut error
		for i := 1; i <= steps; i++ {
			if cut = touch(ctx, Move, at(float64(i)/float64(steps))...); cut != nil {
				break
			}
			pause(ctx, stepFor)
		}
		pause(ctx, rest)
		// The fingers are lifted either way, and a gesture cut short on the way is not one that was done.
		return errors.Join(cut, touch(context.WithoutCancel(ctx), End, at(1)...))
	}
	line := func(k float64) []Point { return []Point{{from.X + (to.X-from.X)*k, from.Y + (to.Y-from.Y)*k}} }
	switch a.Kind {
	case "tap":
		return press(tapFor)
	case "double_tap":
		if err := press(tapFor); err != nil {
			return err
		}
		pause(ctx, 90*time.Millisecond)
		return press(tapFor)
	case "hold":
		return press(holdFor)
	case "swipe":
		return travel(16, 0, 80*time.Millisecond, line)
	case "drag":
		// Held first, so a list lets go of the row; slow, so what lies on the way sees it come.
		return travel(40, holdFor, 300*time.Millisecond, line)
	case "pinch":
		return travel(24, 0, 80*time.Millisecond, pinch(from, a.Scale))
	}
	return ErrUnsupported
}

// pinch is two fingers about c, one above the other, which part until what was between them is scale times the size.
func pinch(c Point, scale float64) func(k float64) []Point {
	const wide = .22
	scale = min(10, max(.1, scale))
	// To open they start close together, to shut far apart.
	first, last := wide/scale, wide
	if scale < 1 {
		first, last = wide, wide*scale
	}
	return func(k float64) []Point {
		d := first + (last-first)*k
		return []Point{{c.X, clamp(c.Y - math.Max(d, .02))}, {c.X, clamp(c.Y + math.Max(d, .02))}}
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
