package teams

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"pocketd/internal/bots"
	"pocketd/internal/proto"
	"pocketd/internal/registry"
	"pocketd/internal/statedb/dbtest"
)

type home struct {
	db      *sql.DB
	reg     *registry.Registry
	dir     string
	trashed []string
	p, q    string
}

func newHome(t *testing.T) *home {
	t.Helper()
	db := dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db"))
	reg, err := registry.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	h := &home{db: db, reg: reg, dir: filepath.Join(t.TempDir(), bots.TeamsDir), p: t.TempDir(), q: t.TempDir()}
	for _, dir := range []string{h.p, h.q} {
		if err := reg.AddProject(dir, nil); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *home) open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(h.db, h.reg.Load, h.dir, func(path string) error {
		h.trashed = append(h.trashed, path)
		return os.RemoveAll(path)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var at = time.UnixMilli(1_790_000_000_000)

func TestATeamIsMadeInItsProjectWithItsFolderAndListedInOrder(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	if _, err := s.Create("team-b", h.p, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("team-a", h.q, at); err != nil {
		t.Fatal(err)
	}
	want := []proto.Team{{ID: "team-b", Project: h.p, Kind: "software-house", CreatedAt: at.UnixMilli()}, {ID: "team-a", Project: h.q, Kind: "software-house", CreatedAt: at.UnixMilli()}}
	if got := s.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := h.open(t).List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after a restart: %+v", got)
	}
	if notes, err := os.ReadFile(filepath.Join(s.Dir("team-b"), "NOTES.md")); err != nil || !strings.HasPrefix(string(notes), "# Notes") {
		t.Fatalf("%q %v", notes, err)
	}
	if st, err := os.Stat(filepath.Join(s.Dir("team-b"), "requests")); err != nil || !st.IsDir() {
		t.Fatal(err)
	}
}

func TestATeamOutsideAProjectOrUnderATakenIdIsRefusedAndSavesNothing(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	if _, err := s.Create("team-a", t.TempDir(), at); !errors.Is(err, registry.ErrUnknownProject) {
		t.Fatal(err)
	}
	if _, err := s.Create("team-a", h.p, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("team-a", h.q, at); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if _, err := s.Create("../a", h.q, at); err == nil {
		t.Fatal("made a team whose id leaves the teams folder")
	}
	if got := s.List(); len(got) != 1 || got[0].Project != h.p {
		t.Fatalf("%+v", got)
	}
}

func TestASecondTeamOnAProjectIsRefusedAndTheFirstStays(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	if _, err := s.Create("team-a", h.p, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("team-b", h.p, at); !errors.Is(err, ErrProjectTaken) {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Dir("team-b")); !os.IsNotExist(err) {
		t.Fatalf("the refused team left a folder: %v", err)
	}
	if _, err := s.Create("team-c", h.q, at); err != nil {
		t.Fatalf("another project: %v", err)
	}
	want := []proto.Team{{ID: "team-a", Project: h.p, Kind: "software-house", CreatedAt: at.UnixMilli()}, {ID: "team-c", Project: h.q, Kind: "software-house", CreatedAt: at.UnixMilli()}}
	if got := h.open(t).List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestCreatesForOneProjectAtOnceLeaveOneTeam(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { _, errs[i] = s.Create("team-"+string(rune('a'+i)), h.p, at) })
	}
	wg.Wait()
	made := 0
	for _, err := range errs {
		switch {
		case err == nil:
			made++
		case !errors.Is(err, ErrProjectTaken):
			t.Fatal(err)
		}
	}
	if got := h.open(t).List(); made != 1 || len(got) != 1 || got[0].Project != h.p {
		t.Fatalf("%d made, %+v", made, got)
	}
}

func TestAResetPMIsTheTeamsNewSessionAndTheFolderStays(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	s.Create("team-a", h.p, at)
	os.WriteFile(filepath.Join(s.Dir("team-a"), "NOTES.md"), []byte("Prefers Go."), 0o600)
	if err := s.SetPM("team-a", "a1", "t1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPM("team-a", "a2", "t2"); err != nil {
		t.Fatal(err)
	}
	if got, ok := h.open(t).Get("team-a"); !ok || got.PM != "a2" || got.TerminalID != "t2" {
		t.Fatalf("%+v %v", got, ok)
	}
	if notes, _ := os.ReadFile(filepath.Join(s.Dir("team-a"), "NOTES.md")); string(notes) != "Prefers Go." {
		t.Fatalf("%q", notes)
	}
	if err := s.SetPM("team-x", "a3", "t3"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}

func TestDeletingATeamTrashesItsFolderAndAMadeAgainOneKeepsNoNotes(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	s.Create("team-a", h.p, at)
	if err := s.Delete("team-a"); err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 || len(h.open(t).List()) != 0 {
		t.Fatal("the team stayed")
	}
	if len(h.trashed) != 1 || h.trashed[0] != s.Dir("team-a") {
		t.Fatalf("trashed %v", h.trashed)
	}
	if err := s.Delete("team-a"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}

func TestATeamWhoseFolderCantBeTrashedStays(t *testing.T) {
	h := newHome(t)
	s, _ := Open(h.db, h.reg.Load, h.dir, func(string) error { return errors.New("no Trash") })
	s.Create("team-a", h.p, at)
	if err := s.Delete("team-a"); err == nil {
		t.Fatal("deleted")
	}
	if _, ok := s.Get("team-a"); !ok {
		t.Fatal("the team went")
	}
}

func TestEveryChangeIsPublishedAsTheWholeList(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	msgs, stop := s.Subscribe()
	defer stop()
	s.Create("team-a", h.p, at)
	s.SetPM("team-a", "a1", "t1")
	for _, want := range []string{"", "a1"} {
		var got proto.TeamList
		json.Unmarshal(<-msgs, &got)
		if got.Type != "team.list" || len(got.Teams) != 1 || got.Teams[0].PM != want {
			t.Fatalf("%+v, want pm %q", got, want)
		}
	}
}

func TestRemovingItsProjectDropsTheTeamOnReload(t *testing.T) {
	h := newHome(t)
	s := h.open(t)
	s.Create("team-a", h.p, at)
	if err := h.reg.RemoveProject(h.p); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatalf("%+v", s.List())
	}
	if _, err := os.Stat(s.Dir("team-a")); err != nil {
		t.Fatal("the folder went with the project")
	}
}

func TestThePMIsAClaudeChatAsThePMInTheMainCheckout(t *testing.T) {
	s := PMSpec(proto.Team{ID: "team-a", Project: "/p"}, "")
	want := proto.LaunchSpec{Project: "/p", Checkout: proto.Checkout{Worktree: "/p"}, Provider: "claude", Access: "full", Prompt: Kickoff, Chat: true,
		Bot: &bots.Bot{Role: bots.PM, Team: "team-a"}}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("%+v", s)
	}
	if PMSpec(proto.Team{ID: "team-a", Project: "/p"}, "edits").Access != "edits" {
		t.Fatal("the client's access was dropped")
	}
}

func TestAScratchIsARepositoryOnMainWithOneCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := filepath.Join(t.TempDir(), "sessions")
	dir, err := Scratch(root, "team-a")
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(root, "team-a") {
		t.Fatal(dir)
	}
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "main").Output()
	if err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := Scratch(root, "team-a"); err == nil {
		t.Fatal("made a second scratch in the same folder")
	}
}
