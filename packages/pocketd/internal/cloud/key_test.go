package cloud

import "testing"

func TestAKeyThatLosesTheRaceIsNeverReplaced(t *testing.T) {
	store := newStore(t)
	first, _, err := store.Identity()
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := store.insertKey(); err != nil {
			t.Fatal(err)
		}
	}
	if again, _, _ := store.Identity(); again != first {
		t.Fatal("a second insert replaced the key")
	}
}
