package board

import (
	"database/sql"
	"errors"
	"slices"
	"time"

	"pocketd/internal/proto"
)

// Typing autosaves every pause, so one edit's saves fold into a single event.
const foldEdits = 2 * time.Minute

func (s *Store) Ticket(id string) (proto.Ticket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.f.find(id)
	if i < 0 {
		return proto.Ticket{}, false
	}
	return s.f.Tickets[i], true
}

// Log records what actor did to a ticket. A rename or description edit right after the same actor's last one replaces it.
func (s *Store) Log(id, actor, kind, value string, now time.Time) error {
	if kind == proto.EventRenamed || kind == proto.EventDescribed {
		var last int64
		var lastActor, lastKind string
		var at int64
		err := s.db.QueryRow(`SELECT id, actor, kind, created_at FROM ticket_events WHERE ticket_id = ? ORDER BY id DESC LIMIT 1`, id).Scan(&last, &lastActor, &lastKind, &at)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && lastActor == actor && lastKind == kind && now.UnixMilli()-at < foldEdits.Milliseconds() {
			_, err = s.db.Exec(`UPDATE ticket_events SET value = ?, created_at = ? WHERE id = ?`, value, now.UnixMilli(), last)
			s.wake()
			return err
		}
	}
	_, err := s.db.Exec(`INSERT INTO ticket_events(ticket_id, actor, kind, value, created_at) VALUES (?, ?, ?, ?, ?)`, id, actor, kind, value, now.UnixMilli())
	s.wake()
	return err
}

func (s *Store) Events(id string) ([]proto.TicketEvent, error) {
	rows, err := s.db.Query(`SELECT id, actor, kind, value, created_at FROM ticket_events WHERE ticket_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []proto.TicketEvent{}
	for rows.Next() {
		var e proto.TicketEvent
		if err := rows.Scan(&e.ID, &e.Actor, &e.Kind, &e.Value, &e.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// Pick shows a ticket under a status the owner chose, starting and stopping nothing.
// A queued ticket leaves the line, so no agent takes it; To do drops the pick.
func (s *Store) Pick(id, column string, now time.Time) error {
	if !slices.Contains(proto.PickColumns, column) {
		return ErrInvalid
	}
	return s.commit(func(f *File) error {
		i := f.find(id)
		if i < 0 {
			return ErrUnknown
		}
		t := &f.Tickets[i]
		if t.State == proto.TicketClosed {
			return ErrBusy
		}
		if t.State == proto.TicketQueued {
			t.State = proto.TicketTodo
		}
		t.Picked = column
		if column == proto.TicketTodo && t.State == proto.TicketTodo {
			t.Picked = ""
		}
		t.ChangedAt = max(now.UnixMilli(), t.ChangedAt+1)
		return nil
	})
}
