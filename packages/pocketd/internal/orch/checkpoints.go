package orch

import "encoding/json"

// Checkpoint is one chat turn's checkpoints: what the work tree held when the prompt of the user item at ItemSeq
// went out, and when its turn ended. End is "" while the turn runs, or when its end couldn't be captured.
type Checkpoint struct {
	Session string
	ItemSeq int64
	Top     string
	GitDir  string
	Start   string
	End     string
	Head    string
	Branch  string
	// Point is where the provider's own conversation stood before the prompt, for a rewind to go back to.
	Point   string
	Files   int
	Added   int
	Removed int
	Paths   []string
	Skipped []string
	Status  string
	At      int64
}

// Checkpoint statuses.
const (
	CheckpointCaptured = "captured"
	// CheckpointPartial is a turn whose end couldn't be captured: its changes can't be told apart.
	CheckpointPartial = "partial"
)

// CheckpointsKept is how many of a session's newest turns keep their checkpoints.
const CheckpointsKept = 200

// PutCheckpoint records c, replacing the row for its turn, and returns the turns that fell past CheckpointsKept,
// whose refs are for the caller to delete.
func (s *Store) PutCheckpoint(c Checkpoint) (dropped []Checkpoint, err error) {
	paths, _ := json.Marshal(nonNil(c.Paths))
	skipped, _ := json.Marshal(nonNil(c.Skipped))
	err = s.Tx(func(tx *Tx) error {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO checkpoints (session_id, item_seq, top, git_dir, start_sha, end_sha, head, branch, point,
			files, added, removed, paths, skipped, status, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.Session, c.ItemSeq, c.Top, c.GitDir, c.Start, c.End, c.Head, c.Branch, c.Point,
			c.Files, c.Added, c.Removed, string(paths), string(skipped), c.Status, c.At); err != nil {
			return err
		}
		old, err := checkpoints(tx.Tx, `session_id = ? AND item_seq NOT IN (SELECT item_seq FROM checkpoints WHERE session_id = ? ORDER BY item_seq DESC LIMIT ?)`,
			c.Session, c.Session, CheckpointsKept)
		if err != nil {
			return err
		}
		for _, o := range old {
			if _, err := tx.Exec(`DELETE FROM checkpoints WHERE session_id = ? AND item_seq = ?`, o.Session, o.ItemSeq); err != nil {
				return err
			}
		}
		dropped = old
		return nil
	})
	return dropped, err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Checkpoints are session's turns, oldest first.
func (s *Store) Checkpoints(session string) ([]Checkpoint, error) {
	return checkpoints(s.db, `session_id = ?`, session)
}

// CheckpointsIn are the turns of every session whose work tree is top.
func (s *Store) CheckpointsIn(top string) ([]Checkpoint, error) {
	return checkpoints(s.db, `top = ?`, top)
}

// DropCheckpoints removes session's turns from the one at itemSeq on, as a rewind does, and returns them.
func (s *Store) DropCheckpoints(session string, itemSeq int64) (dropped []Checkpoint, err error) {
	err = s.Tx(func(tx *Tx) error {
		var err error
		if dropped, err = checkpoints(tx.Tx, `session_id = ? AND item_seq >= ?`, session, itemSeq); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM checkpoints WHERE session_id = ? AND item_seq >= ?`, session, itemSeq)
		return err
	})
	return dropped, err
}

// OrphanCheckpoints are the turns of sessions the store no longer holds, which Prune dropped: their refs are
// for the caller to delete before ForgetCheckpoints.
func (s *Store) OrphanCheckpoints() ([]Checkpoint, error) {
	return checkpoints(s.db, `session_id NOT IN (SELECT id FROM sessions)`)
}

// ForgetCheckpoints removes every row of sessions.
func (s *Store) ForgetCheckpoints(sessions []string) error {
	return s.Tx(func(tx *Tx) error {
		for _, id := range sessions {
			if _, err := tx.Exec(`DELETE FROM checkpoints WHERE session_id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// CutItems removes session's stored items from seq on, as a rewind cuts its conversation there.
func (s *Store) CutItems(session string, seq int64) error {
	return s.Tx(func(tx *Tx) error {
		if _, err := tx.Exec(`DELETE FROM items_fts WHERE rowid IN (SELECT rowid FROM items WHERE session_id = ? AND seq >= ?)`, session, seq); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM items WHERE session_id = ? AND seq >= ?`, session, seq)
		return err
	})
}

func checkpoints(q querier, where string, args ...any) ([]Checkpoint, error) {
	rows, err := q.Query(`SELECT session_id, item_seq, top, git_dir, start_sha, end_sha, head, branch, point, files, added, removed,
		paths, skipped, status, at FROM checkpoints WHERE `+where+` ORDER BY session_id, item_seq`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Checkpoint
	for rows.Next() {
		var c Checkpoint
		var paths, skipped string
		if err := rows.Scan(&c.Session, &c.ItemSeq, &c.Top, &c.GitDir, &c.Start, &c.End, &c.Head, &c.Branch, &c.Point,
			&c.Files, &c.Added, &c.Removed, &paths, &skipped, &c.Status, &c.At); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(paths), &c.Paths)
		json.Unmarshal([]byte(skipped), &c.Skipped)
		out = append(out, c)
	}
	return out, rows.Err()
}
