package board

import (
	"strings"
	"time"
	"unicode/utf8"

	"pocketd/internal/proto"
)

// labelColors are handed out in turn, so labels made one after another differ.
var labelColors = []string{"#eb5757", "#f2994a", "#f2c94c", "#4cb782", "#26b5ce", "#4ea7fc", "#5e6ad2", "#bb87fc", "#f7a1c9", "#95a2b3"}

func (s *Store) Labels() ([]proto.BoardLabel, error) {
	rows, err := s.db.Query(`SELECT name, color FROM board_labels ORDER BY created_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := []proto.BoardLabel{}
	for rows.Next() {
		var l proto.BoardLabel
		if err := rows.Scan(&l.Name, &l.Color); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}

// AddLabel keeps a new label with the next color; one that exists already stays as it is.
func (s *Store) AddLabel(name string, now time.Time) error {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > proto.MaxLabel {
		return ErrInvalid
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM board_labels`).Scan(&count); err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT INTO board_labels (name, color, created_at) VALUES (?, ?, ?) ON CONFLICT (name) DO NOTHING`,
		name, labelColors[count%len(labelColors)], now.UnixMilli()); err != nil {
		return err
	}
	s.wake()
	return nil
}
