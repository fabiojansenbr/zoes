package cloud

import (
	"path/filepath"
	"testing"

	"pocketd/internal/statedb/dbtest"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db")))
}

func TestTheMachineKeyIsMadeOnceAndSurvivesANewLogin(t *testing.T) {
	store := newStore(t)
	pub1, fp1, err := store.Identity()
	if err != nil {
		t.Fatal(err)
	}
	store.SaveLogin("http://a", "d1", "t1")
	store.SaveLogin("http://b", "d2", "t2")
	if pub2, fp2, _ := store.Identity(); pub2 != pub1 || fp2 != fp1 {
		t.Fatal("a new login replaced the key")
	}
	if len(fp1) != 64 {
		t.Fatalf("fingerprint %q", fp1)
	}
}

func TestAStoreWithNoLoginReadsAsSignedOut(t *testing.T) {
	row, err := newStore(t).Get()
	if err != nil || row.SignedIn() {
		t.Fatalf("row %+v, err %v", row, err)
	}
}
