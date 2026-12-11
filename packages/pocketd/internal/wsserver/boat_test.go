package wsserver

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pocketd/internal/boat"
	"pocketd/internal/proto"
	"pocketd/internal/statedb/dbtest"
)

func TestAVerbNeedingAScopeTheUserUntickedSaysWhatZoesCantDo(t *testing.T) {
	store := boat.NewStore(dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db")))
	b := NewBoat(store, "http://boat.invalid", boat.NewOAuth(""))
	if f := b.need("1", "sandbox.create"); f != nil {
		t.Fatalf("with nobody signed in: %+v", f)
	}
	store.Save(boat.Session{Refresh: "boatrt_x", Scope: "account.read sandbox.read sandbox.stop ssh", Expires: time.Now().Add(time.Hour)})
	if f := b.need("1", "sandbox.stop", "ssh"); f != nil {
		t.Fatalf("with what it needs: %+v", f)
	}
	f := b.need("2", "sandbox.create", "sandbox.read", "sandbox.resume")
	if f == nil || f.Code != proto.CodeBoatScope || f.ID != "2" || !strings.Contains(f.Message, "create machines or wake machines") || strings.Contains(f.Message, "sandbox.") {
		t.Fatalf("missing scopes: %+v", f)
	}
}
