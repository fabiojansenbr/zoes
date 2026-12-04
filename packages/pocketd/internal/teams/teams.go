// Package teams keeps the Teams the user made, in creation order, in pocketd.db, and each Team's folder of
// shared notes under pocketd's state folder.
package teams

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"pocketd/internal/bots"
	"pocketd/internal/hub"
	"pocketd/internal/proto"
	"pocketd/internal/registry"
)

var (
	ErrExists  = errors.New("A team with this id already exists")
	ErrUnknown = errors.New("This team was deleted")
	// ErrProjectTaken refuses a second Software house on a project: the client talks to one PM per project.
	ErrProjectTaken = errors.New("This project already has a Software house")
)

// notes is what a new Team's NOTES.md starts with.
const notes = "# Notes\n\nThe PM's memory of this client and project: preferences, decisions, environments. Never secrets.\n"

type Store struct {
	db    *sql.DB
	files func() registry.File
	// dir holds every Team's folder.
	dir string
	// trash moves a deleted Team's folder where the user can still get it back.
	trash func(path string) error
	hub   *hub.Hub

	mu    sync.Mutex
	teams []proto.Team
}

// Open reads the Teams in db. A Team is made only in a project files lists; its folder goes in dir, and
// trash takes it when the Team is deleted.
func Open(db *sql.DB, files func() registry.File, dir string, trash func(path string) error) (*Store, error) {
	s := &Store{db: db, files: files, dir: dir, trash: trash, hub: hub.New()}
	var err error
	if s.teams, err = load(db); err != nil {
		return nil, fmt.Errorf("teams: %w", err)
	}
	return s, nil
}

func load(db *sql.DB) ([]proto.Team, error) {
	rows, err := db.Query(`SELECT t.id, p.path, t.kind, t.pm, t.terminal, t.created_at FROM teams t JOIN projects p ON p.id = t.project_id ORDER BY t.position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []proto.Team
	for rows.Next() {
		var t proto.Team
		if err := rows.Scan(&t.ID, &t.Project, &t.Kind, &t.PM, &t.TerminalID, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Dir is the folder Team id's Bots share.
func (s *Store) Dir(id string) string { return bots.TeamDir(s.dir, id) }

// Reload takes the Teams the database holds, which differ after a project's removal cascaded, and tells
// subscribers when they did. The removed Teams' folders stay.
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := load(s.db)
	if err != nil || slices.Equal(next, s.teams) {
		return err
	}
	s.teams = next
	s.hub.Publish(proto.NewTeamList(next))
	return nil
}

func (s *Store) Subscribe() (<-chan []byte, func()) { return s.hub.Subscribe() }

func (s *Store) List() []proto.Team {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.teams)
}

func (s *Store) Get(id string) (proto.Team, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.index(id); i >= 0 {
		return s.teams[i], true
	}
	return proto.Team{}, false
}

// Create makes Software house id for project, with its folder: NOTES.md and requests/. A folder already
// there, as a Team deleted and made again under its id left none, keeps what it holds. A project has one
// Team: the check and the write both happen under mu, so of two creates for one project only one lands.
func (s *Store) Create(id, project string, now time.Time) (proto.Team, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bots.ValidTeamID(id) {
		return proto.Team{}, fmt.Errorf("%q can't name a team", id)
	}
	if s.index(id) >= 0 {
		return proto.Team{}, ErrExists
	}
	path, projectID, ok := s.project(project)
	if !ok {
		return proto.Team{}, registry.ErrUnknownProject
	}
	if slices.ContainsFunc(s.teams, func(t proto.Team) bool { return filepath.Clean(t.Project) == filepath.Clean(path) }) {
		return proto.Team{}, ErrProjectTaken
	}
	if err := s.folder(id); err != nil {
		return proto.Team{}, err
	}
	t := proto.Team{ID: id, Project: path, Kind: bots.Kind, CreatedAt: now.UnixMilli()}
	return t, s.save(append(slices.Clone(s.teams), t), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO teams (id, project_id, kind, created_at, position) VALUES (?, ?, ?, ?, (SELECT COALESCE(MAX(position) + 1, 0) FROM teams))`,
			t.ID, projectID, t.Kind, t.CreatedAt)
		return err
	})
}

func (s *Store) folder(id string) error {
	dir := s.Dir(id)
	if err := os.MkdirAll(filepath.Join(dir, "requests"), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "NOTES.md"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(notes)
	return errors.Join(err, f.Close())
}

func (s *Store) project(path string) (string, string, bool) {
	f := s.files()
	for _, p := range f.Projects {
		if filepath.Clean(p) == filepath.Clean(path) {
			return p, f.Repos[p].ID, true
		}
	}
	return "", "", false
}

// SetPM records the session now the PM of Team id: its agent and its terminal.
func (s *Store) SetPM(id, agentID, terminalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return ErrUnknown
	}
	next := slices.Clone(s.teams)
	next[i].PM, next[i].TerminalID = agentID, terminalID
	return s.save(next, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE teams SET pm = ?, terminal = ? WHERE id = ?`, agentID, terminalID, id)
		return err
	})
}

// Delete removes Team id and moves its folder to the trash. Its sessions stay, as ordinary sessions.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return ErrUnknown
	}
	if err := s.trash(s.Dir(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("moving the team's folder to the Trash: %w", err)
	}
	return s.save(slices.Delete(slices.Clone(s.teams), i, i+1), func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM teams WHERE id = ?`, id)
		return err
	})
}

func (s *Store) index(id string) int {
	return slices.IndexFunc(s.teams, func(t proto.Team) bool { return t.ID == id })
}

// save writes, then takes next and tells subscribers. A failed write changes nothing.
func (s *Store) save(next []proto.Team, write func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := write(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.teams = next
	s.hub.Publish(proto.NewTeamList(next))
	return nil
}
