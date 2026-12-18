package sim

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// place names a device from this machine: host is "" for its own.
type place struct {
	Host string `json:"host"`
	UDID string `json:"udid"`
}

func (p place) compare(o place) int {
	return cmp.Or(strings.Compare(p.Host, o.Host), strings.Compare(p.UDID, o.UDID))
}

// At names the device udid of host.
func At(host, udid string) place { return place{host, udid} }

// id is the device as the tools agents call write it.
func (p place) id() string {
	if p.Host == "" {
		return p.UDID
	}
	return p.Host + "/" + p.UDID
}

// desk is what this machine keeps of its user's work on devices, wherever those are: the agents it is for are here.
type desk struct {
	mu    sync.Mutex
	db    *sql.DB
	notes []Note
	tests []Test
	// recs is the tests being recorded, and runs the last one repeated on each device.
	recs map[place]*recording
	runs map[place]*Run
	// opening is the devices a recording is about to start on, while its app starts over.
	opening map[place]bool
	// left is the runs agents stopped waiting for: each is told how its own went, whatever ran there since.
	left map[waiter]*Run
	// news closes when the page has something new to show.
	news chan struct{}
}

// told is the desk as the page shows it.
type told struct {
	Notes      []Note      `json:"notes"`
	Tests      []Test      `json:"tests"`
	Recordings []recording `json:"recordings"`
	Runs       []Run       `json:"runs"`
}

func newDesk() *desk {
	return &desk{recs: map[place]*recording{}, runs: map[place]*Run{}, left: map[waiter]*Run{}, opening: map[place]bool{}, news: make(chan struct{})}
}

// tell wakes the pages watching. d.mu is held.
func (d *desk) tell() {
	close(d.news)
	d.news = make(chan struct{})
}

func (d *desk) now() (told, <-chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := told{Notes: append([]Note{}, d.notes...), Tests: append([]Test{}, d.tests...), Recordings: []recording{}, Runs: []Run{}}
	for _, r := range d.recs {
		v.Recordings = append(v.Recordings, *r)
	}
	for _, r := range d.runs {
		v.Runs = append(v.Runs, *r)
	}
	// A map tells them in any order, and the page takes another order for a change.
	slices.SortFunc(v.Recordings, func(a, b recording) int { return a.place.compare(b.place) })
	slices.SortFunc(v.Runs, func(a, b Run) int { return a.place.compare(b.place) })
	return v, d.news
}

// Keep reads the desk from db and writes what changes there. Without it nothing outlives pocketd.
func (s *Service) Keep(db *sql.DB) error {
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	notes, err := read[Note](db, `SELECT note FROM device_notes ORDER BY host, udid, n`)
	if err != nil {
		return fmt.Errorf("device notes: %w", err)
	}
	tests, err := read[Test](db, `SELECT test FROM device_tests ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("device tests: %w", err)
	}
	d.db, d.notes, d.tests = db, notes, tests
	return nil
}

func read[T any](db *sql.DB, query string) ([]T, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		var v T
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// write runs query, for a desk that is kept. d.mu is held.
func (d *desk) write(query string, args ...any) error {
	if d.db == nil {
		return nil
	}
	_, err := d.db.Exec(query, args...)
	return err
}

// maxPicture bounds a marked screenshot the page sends.
const maxPicture = 48 << 20

// deskRoute answers for what is kept here, and reports whether route is of that.
func (s *Service) deskRoute(w http.ResponseWriter, r *http.Request, route string) bool {
	at := r.Method + " " + route
	if !slices.Contains([]string{"GET api/desk", "POST api/notes", "POST api/note", "POST api/tests"}, at) {
		return false
	}
	body := http.MaxBytesReader(w, r.Body, maxPicture)
	switch at {
	case "GET api/desk":
		feed(w, r, time.Minute, s.desk.now)
	case "POST api/notes":
		with(r.Context(), w, body, s.pin)
	case "POST api/note":
		with(r.Context(), w, body, s.noted)
	case "POST api/tests":
		with(r.Context(), w, body, s.tested)
	}
	return true
}

// with answers do's result for the JSON in body.
func with[T, R any](ctx context.Context, w http.ResponseWriter, body io.Reader, do func(context.Context, T) (R, error)) {
	var v T
	if err := json.NewDecoder(body).Decode(&v); err != nil {
		reply(w, http.StatusBadRequest, errors.New("Bad request"))
		return
	}
	answer(w)(do(ctx, v))
}
