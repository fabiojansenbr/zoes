package sim

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pocketd/internal/statedb/dbtest"

	"github.com/coder/websocket"
)

// watchFeed opens one of the page's feeds; what it returns reads it until what it says is wanted.
func watchFeed[T any](t *testing.T, s *Service, route string) func(want func(T) bool) {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http", "ws", 1)+s.Path()+route, nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(1 << 20)
	t.Cleanup(func() { ws.CloseNow() })
	return func(want func(T) bool) {
		t.Helper()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatalf("the feed ended first: %v", err)
			}
			var v T
			if err := json.Unmarshal(b, &v); err != nil {
				t.Fatal(err)
			}
			if want(v) {
				return
			}
		}
	}
}

// keeping is a service whose desk is in a database, which again opens anew as a restarted pocketd would.
func keeping(t *testing.T) (s *Service, again func() *Service) {
	t.Helper()
	db := dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db"))
	again = func() *Service {
		s, _, _ := two(t)
		if err := s.Keep(db); err != nil {
			t.Fatal(err)
		}
		return s
	}
	return again(), again
}

var marked = pngURL + base64.StdEncoding.EncodeToString(append(pngMagic, "a marked screen"...))

func pinOn(s *Service, host, udid, notes string) *httptest.ResponseRecorder {
	return get(s, "POST", s.Path()+"api/notes", `{"host":"`+host+`","udid":"`+udid+`","device":"iPhone 17","picture":"`+marked+`","notes":[`+notes+`]}`)
}

func TestNotesReachTheAgentWithTheMarkedScreenAndWhatTheyAreOn(t *testing.T) {
	s, _ := keeping(t)
	w := pinOn(s, "mac", udid, `{"n":1,"text":" Too small ","on":{"role":"button","label":"Sign in","id":"login","x":0.2,"y":0.5,"w":0.6,"h":0.1}},{"n":2,"text":"Empty space","on":{"x":0.4,"y":0.8,"w":0.2,"h":0.1}}`)
	var p prompt
	json.Unmarshal(w.Body.Bytes(), &p)
	for _, want := range []string{"2 notes on the screen of iPhone 17", `1. On button "Sign in" (id login): Too small`, "2. On the spot at 0.50, 0.85: Empty space", "(mac/" + udid + ")"} {
		if !strings.Contains(p.Text, want) {
			t.Errorf("no %q in %s", want, p.Text)
		}
	}
	notes := s.Notes("mac", udid)
	if len(notes) != 2 {
		t.Fatalf("%+v", notes)
	}
	if b, _ := os.ReadFile(notes[0].Picture); !strings.HasSuffix(string(b), "a marked screen") || !strings.Contains(p.Text, notes[0].Picture) {
		t.Errorf("the picture at %s is %q", notes[0].Picture, b)
	}
	if other := s.Notes("", udid); len(other) != 0 {
		t.Errorf("another machine's device has %+v", other)
	}
}

func TestANoteClosedByTheAgentShowsOnThePageAndIsStillThereAfterARestart(t *testing.T) {
	s, again := keeping(t)
	until := watchFeed[told](t, s, "api/desk")
	pinOn(s, "", "avd:pixel", `{"n":1,"text":"Too small"},{"n":2,"text":"Which blue?"}`)
	until(func(v told) bool { return len(v.Notes) == 2 && v.Notes[0].State == noteOpen })
	if err := s.CloseNote("", "avd:pixel", 1, false, "Made it 44 points", "Claude"); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseNote("", "avd:pixel", 2, true, "Brand or link?", "Claude"); err != nil {
		t.Fatal(err)
	}
	until(func(v told) bool { return v.Notes[0].State == noteFixed && v.Notes[1].State == noteAsks })
	if err := s.CloseNote("", "avd:pixel", 9, false, "", "Claude"); err == nil {
		t.Error("closed a note that isn't there")
	}
	kept := again().Notes("", "")
	if len(kept) != 2 || kept[0].Reply != "Made it 44 points" || kept[1].State != noteAsks {
		t.Fatalf("after a restart: %+v", kept)
	}
}

func TestAReopenedNoteGoesBackToTheAgentAndARemovedOneIsGone(t *testing.T) {
	s, again := keeping(t)
	pinOn(s, "", "avd:pixel", `{"n":1,"text":"Too small"}`)
	s.CloseNote("", "avd:pixel", 1, false, "Done", "Claude")
	w := get(s, "POST", s.Path()+"api/note", `{"udid":"avd:pixel","n":1,"do":"reopen"}`)
	if !strings.Contains(w.Body.String(), "isn't fixed yet") || s.Notes("", "")[0].State != noteOpen {
		t.Fatalf("%s, %+v", w.Body, s.Notes("", ""))
	}
	get(s, "POST", s.Path()+"api/note", `{"udid":"avd:pixel","n":1,"do":"remove"}`)
	if left := again().Notes("", ""); len(left) != 0 {
		t.Fatalf("%+v", left)
	}
}

func TestNotesThatCantBeToldApartOrSeenAreRefused(t *testing.T) {
	s, _ := keeping(t)
	pinOn(s, "", "avd:pixel", `{"n":1,"text":"Too small"}`)
	for _, notes := range []string{``, `{"n":1,"text":"Again"}`, `{"n":2,"text":"  "}`, `{"n":3,"text":"a"},{"n":3,"text":"b"}`} {
		if w := pinOn(s, "", "avd:pixel", notes); w.Code == 200 {
			t.Errorf("took %s", notes)
		}
	}
	if w := get(s, "POST", s.Path()+"api/notes", `{"udid":"avd:pixel","picture":"data:text/html;base64,PGI+","notes":[{"n":4,"text":"x"}]}`); w.Code == 200 {
		t.Error("took a picture that isn't one")
	}
	if got := s.Notes("", ""); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestThePageIsToldOfDevicesInTheSameOrderEveryTime(t *testing.T) {
	s, _ := keeping(t)
	shops(t, s)
	for _, p := range []place{{"mac", udid}, {"", "avd:pixel"}, {"", udid}} {
		s.desk.mu.Lock()
		s.desk.recs[p] = &recording{place: p}
		s.desk.runs[p] = &Run{place: p}
		s.desk.mu.Unlock()
	}
	for range 20 {
		v, _ := s.desk.now()
		var got []string
		for i, r := range v.Recordings {
			got = append(got, r.Host+"/"+r.UDID, v.Runs[i].Host+"/"+v.Runs[i].UDID)
		}
		if want := []string{"/" + udid, "/" + udid, "/avd:pixel", "/avd:pixel", "mac/" + udid, "mac/" + udid}; !slices.Equal(got, want) {
			t.Fatalf("%v", got)
		}
	}
}
