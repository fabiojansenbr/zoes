package orch

import (
	"slices"
	"testing"
	"time"
)

func cp(session string, seq int64) Checkpoint {
	return Checkpoint{Session: session, ItemSeq: seq, Top: "/r", GitDir: "/r/.git", Start: "s", End: "e", Status: CheckpointCaptured,
		Paths: []string{"a"}, Files: 1, Added: 2, Removed: 3}
}

func seqs(cs []Checkpoint) []int64 {
	var out []int64
	for _, c := range cs {
		out = append(out, c.ItemSeq)
	}
	return out
}

func TestACheckpointIsReadBackAsItWasPut(t *testing.T) {
	s := openTest(t)
	want := cp("s1", 4)
	want.Skipped, want.Point, want.Head, want.Branch, want.At = []string{"big.bin"}, "uuid-3", "h", "main", 99
	if _, err := s.PutCheckpoint(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Checkpoints("s1")
	if err != nil || len(got) != 1 {
		t.Fatalf("checkpoints = %+v, %v", got, err)
	}
	if g := got[0]; g.Point != "uuid-3" || g.Head != "h" || g.Branch != "main" || !slices.Equal(g.Paths, []string{"a"}) ||
		!slices.Equal(g.Skipped, []string{"big.bin"}) || g.Files != 1 || g.Added != 2 || g.Removed != 3 || g.At != 99 {
		t.Fatalf("checkpoint = %+v", g)
	}
}

func TestOnlyTheNewestTurnsKeepTheirCheckpoints(t *testing.T) {
	s := openTest(t)
	var dropped []Checkpoint
	for seq := int64(1); seq <= CheckpointsKept+2; seq++ {
		d, err := s.PutCheckpoint(cp("s1", seq))
		if err != nil {
			t.Fatal(err)
		}
		dropped = append(dropped, d...)
	}
	if got := seqs(dropped); !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("dropped = %v", got)
	}
	kept, _ := s.Checkpoints("s1")
	if len(kept) != CheckpointsKept || kept[0].ItemSeq != 3 {
		t.Fatalf("kept %d from %d", len(kept), kept[0].ItemSeq)
	}
}

func TestARewindDropsTheTurnsFromItsItemOn(t *testing.T) {
	s := openTest(t)
	for _, seq := range []int64{1, 5, 9} {
		s.PutCheckpoint(cp("s1", seq))
	}
	s.PutCheckpoint(cp("s2", 5))
	dropped, err := s.DropCheckpoints("s1", 5)
	if err != nil || !slices.Equal(seqs(dropped), []int64{5, 9}) {
		t.Fatalf("dropped = %v, %v", seqs(dropped), err)
	}
	left, _ := s.Checkpoints("s1")
	other, _ := s.Checkpoints("s2")
	if !slices.Equal(seqs(left), []int64{1}) || len(other) != 1 {
		t.Fatalf("left = %v, other = %v", seqs(left), seqs(other))
	}
}

func TestCheckpointsOutliveTheDailyPruneUntilTheirSessionGoes(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	for _, q := range []string{
		`INSERT INTO sessions (id, closed_at) VALUES ('gone', ` + itoa(now.Add(-16*24*time.Hour).UnixMilli()) + `)`,
		`INSERT INTO sessions (id, closed_at) VALUES ('open', 0)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.PutCheckpoint(cp("gone", 1))
	s.PutCheckpoint(cp("open", 1))
	if err := s.Prune(now.Add(2 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if kept, _ := s.Checkpoints("open"); len(kept) != 1 {
		t.Fatal("the prune dropped a live session's checkpoints")
	}
	orphans, err := s.OrphanCheckpoints()
	if err != nil || len(orphans) != 1 || orphans[0].Session != "gone" {
		t.Fatalf("orphans = %+v, %v", orphans, err)
	}
	if err := s.ForgetCheckpoints([]string{"gone"}); err != nil {
		t.Fatal(err)
	}
	if orphans, _ := s.OrphanCheckpoints(); len(orphans) != 0 {
		t.Fatalf("orphans after forgetting = %+v", orphans)
	}
}

func TestCutItemsDropsTheConversationFromASeqOn(t *testing.T) {
	s := openTest(t)
	for _, q := range []string{
		`INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) VALUES ('s1', 'i1', 1, 1, 'user', '{"kind":"user","id":"i1","seq":1,"ts":0,"text":"a"}', 1)`,
		`INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) VALUES ('s1', 'i2', 2, 1, 'user', '{"kind":"user","id":"i2","seq":2,"ts":0,"text":"b"}', 1)`,
		`INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) VALUES ('s1', 'i3', 3, 1, 'user', '{"kind":"user","id":"i3","seq":3,"ts":0,"text":"c"}', 1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CutItems("s1", 2); err != nil {
		t.Fatal(err)
	}
	items, err := s.Items("s1")
	if err != nil || len(items) != 1 || items[0].Text != "a" {
		t.Fatalf("items = %+v, %v", items, err)
	}
}
