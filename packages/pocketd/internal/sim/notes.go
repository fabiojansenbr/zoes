package sim

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// A note's state: open until the agent closes it, as fixed or as asking for the user's word.
const (
	noteOpen  = "open"
	noteFixed = "fixed"
	noteAsks  = "asks"
)

// Note is what the user pinned on a device's frozen screen for an agent to fix. N is its number on that device.
type Note struct {
	place
	Device string `json:"device"`
	N      int    `json:"n"`
	Text   string `json:"text"`
	On     Target `json:"on"`
	// Picture is the screen as it was, with every note sent together drawn on it.
	Picture string `json:"picture"`
	At      int64  `json:"at"`
	State   string `json:"state"`
	// Reply is what the agent said as it closed the note, By whom.
	Reply string `json:"reply,omitempty"`
	By    string `json:"by,omitempty"`
}

// Target is what something on a screen is known by, and where it was: a box in fractions of the screen.
type Target struct {
	ID    string  `json:"id,omitempty"`
	Role  string  `json:"role,omitempty"`
	Label string  `json:"label,omitempty"`
	Value string  `json:"value,omitempty"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

// named is a target in words: what it says, or else where it is.
func (t Target) named() string {
	name := clip(cmp.Or(t.Label, t.Value))
	if name != "" {
		name = fmt.Sprintf("%q", name)
	}
	if t.ID != "" {
		name = strings.TrimSpace(name + " (id " + t.ID + ")")
	}
	if name == "" {
		return fmt.Sprintf("the %s at %.2f, %.2f", cmp.Or(t.Role, "spot"), t.X+t.W/2, t.Y+t.H/2)
	}
	return strings.TrimSpace(t.Role + " " + name)
}

type pinned struct {
	place
	Device string `json:"device"`
	// Picture is the marked screen, a PNG as a data URL.
	Picture string `json:"picture"`
	Notes   []struct {
		N    int    `json:"n"`
		Text string `json:"text"`
		On   Target `json:"on"`
	} `json:"notes"`
}

// prompt is what the page has the app send the chat's agent.
type prompt struct {
	Text string `json:"text"`
}

const pngURL = "data:image/png;base64,"

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// pin keeps the notes of one frozen screen, and words them for the agent.
func (s *Service) pin(_ context.Context, p pinned) (prompt, error) {
	if p.UDID == "" || len(p.Notes) == 0 {
		return prompt{}, errors.New("No notes to send")
	}
	b64, ok := strings.CutPrefix(p.Picture, pngURL)
	png, err := base64.StdEncoding.DecodeString(b64)
	if !ok || err != nil || !bytes.HasPrefix(png, pngMagic) {
		return prompt{}, errors.New("The marked screen didn't arrive whole")
	}
	path, err := s.newShot()
	if err != nil {
		return prompt{}, err
	}
	// A picture of notes that weren't kept is no one's.
	kept := false
	defer func() {
		if !kept {
			os.Remove(path)
		}
	}()
	if err := os.WriteFile(path, png, 0o600); err != nil {
		return prompt{}, err
	}
	d := s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	var fresh []Note
	for _, n := range p.Notes {
		text := strings.TrimSpace(n.Text)
		if text == "" || n.N < 1 {
			return prompt{}, errors.New("A note is empty")
		}
		taken := func(o Note) bool { return o.place == p.place && o.N == n.N }
		if slices.ContainsFunc(d.notes, taken) || slices.ContainsFunc(fresh, taken) {
			return prompt{}, fmt.Errorf("There is a note %d on this device already. Send them again", n.N)
		}
		fresh = append(fresh, Note{place: p.place, Device: p.Device, N: n.N, Text: text, On: n.On, Picture: path, At: time.Now().UnixMilli(), State: noteOpen})
	}
	if err := d.putNotes(fresh); err != nil {
		return prompt{}, err
	}
	kept = true
	d.notes = append(d.notes, fresh...)
	d.tell()
	return prompt{sayNotes(fresh)}, nil
}

func sayNotes(notes []Note) string {
	first := notes[0]
	var b strings.Builder
	some := "a note"
	if len(notes) > 1 {
		some = fmt.Sprintf("%d notes", len(notes))
	}
	fmt.Fprintf(&b, "I pinned %s on the screen of %s. The marked screenshot: %s\n\n", some, first.Device, first.Picture)
	for _, n := range notes {
		fmt.Fprintf(&b, "%d. On %s: %s\n", n.N, n.On.named(), n.Text)
	}
	fmt.Fprintf(&b, "\nFix each one and check it on the device (%s), then close it with device_note_close.", first.id())
	return b.String()
}

const putNote = `INSERT INTO device_notes (host, udid, n, note) VALUES (?, ?, ?, ?) ON CONFLICT DO UPDATE SET note = excluded.note`

// putNote writes one note. d.mu is held.
func (d *desk) putNote(n Note) error {
	return d.write(putNote, n.Host, n.UDID, n.N, encode(n))
}

// putNotes writes the notes of one screen, all or none: some of them kept would come back with the next pocketd, on a
// desk that never showed them. d.mu is held.
func (d *desk) putNotes(notes []Note) error {
	if d.db == nil {
		return nil
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, n := range notes {
		if _, err := tx.Exec(putNote, n.Host, n.UDID, n.N, encode(n)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// change runs do on note n of the device at p and keeps it, or drops it when do says so.
func (d *desk) change(p place, n int, do func(*Note) (keep bool)) (Note, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.notes, func(o Note) bool { return o.place == p && o.N == n })
	if i < 0 {
		return Note{}, fmt.Errorf("There is no note %d on this device", n)
	}
	note := d.notes[i]
	if !do(&note) {
		if err := d.write(`DELETE FROM device_notes WHERE host = ? AND udid = ? AND n = ?`, p.Host, p.UDID, n); err != nil {
			return Note{}, err
		}
		d.notes = slices.Delete(slices.Clone(d.notes), i, i+1)
	} else {
		if err := d.putNote(note); err != nil {
			return Note{}, err
		}
		d.notes[i] = note
	}
	d.tell()
	return note, nil
}

type noteDone struct {
	place
	N int `json:"n"`
	// Do is remove or reopen.
	Do string `json:"do"`
}

// noted is what the user does with a note already sent. A reopened one is worded for the agent again.
func (s *Service) noted(_ context.Context, v noteDone) (prompt, error) {
	if v.Do != "reopen" && v.Do != "remove" {
		return prompt{}, errors.New("A note is reopened or removed")
	}
	how := "is still open"
	n, err := s.desk.change(v.place, v.N, func(n *Note) bool {
		if n.State == noteFixed {
			how = "isn't fixed yet"
		}
		n.State, n.Reply, n.By = noteOpen, "", ""
		return v.Do == "reopen"
	})
	if err != nil || v.Do == "remove" {
		return prompt{}, err
	}
	return prompt{fmt.Sprintf("Note %d on %s %s. On %s: %s\n\nThe marked screenshot: %s\n\nCheck it on the device (%s), then close it with device_note_close.", n.N, n.Device, how, n.On.named(), n.Text, n.Picture, n.id())}, nil
}

// Notes is what the user pinned on the device udid of host, or on every device for "".
func (s *Service) Notes(host, udid string) []Note {
	s.desk.mu.Lock()
	defer s.desk.mu.Unlock()
	out := []Note{}
	for _, n := range s.desk.notes {
		if udid == "" || n.place == (place{host, udid}) {
			out = append(out, n)
		}
	}
	return out
}

// CloseNote is an agent's word on a note: fixed, or that it needs the user's.
func (s *Service) CloseNote(host, udid string, n int, asks bool, reply, by string) error {
	_, err := s.desk.change(place{host, udid}, n, func(n *Note) bool {
		n.State, n.Reply, n.By = noteFixed, strings.TrimSpace(reply), by
		if asks {
			n.State = noteAsks
		}
		return true
	})
	return err
}
