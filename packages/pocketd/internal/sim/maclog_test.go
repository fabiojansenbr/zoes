package sim

import (
	"context"
	"errors"
	"testing"

	"pocketd/internal/device"
)

func TestALogThatEndsStillTellsTheLinesItWroteLast(t *testing.T) {
	live, done := make(chan device.Line, 64), make(chan error, 1)
	// The first two are of the moment the log read back ended at, which it told already.
	for at := int64(9); at <= 60; at++ {
		live <- device.Line{At: at}
	}
	ended := errors.New("the simulator shut down")
	done <- ended
	var got []int64
	err := follow(context.Background(), 10, live, done, func(l device.Line) { got = append(got, l.At) })
	if err != ended {
		t.Fatal(err)
	}
	if len(got) != 50 || got[0] != 11 || got[49] != 60 {
		t.Fatalf("told %d of the 50 lines written before it ended: %v", len(got), got)
	}
}
