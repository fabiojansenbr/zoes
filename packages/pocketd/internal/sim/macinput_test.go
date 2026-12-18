package sim

import (
	"strings"
	"testing"
)

func TestTextTooLongToTypeInAnActsTimeIsPasted(t *testing.T) {
	// The page sends what was pasted into it whole, and each letter has a key.
	if _, ok := typable(strings.Repeat("a", 2000)); ok {
		t.Error("2000 letters were to be typed, which takes 48 seconds of the 30 an act has")
	}
	if got, ok := typable("Hello"); !ok || len(got) != 5 {
		t.Errorf("%v %v", got, ok)
	}
	if _, ok := typable("日"); ok {
		t.Error("a US keyboard typed 日")
	}
}
