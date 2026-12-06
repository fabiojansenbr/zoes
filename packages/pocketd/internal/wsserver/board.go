package wsserver

import (
	"context"
	"errors"
	"slices"
	"time"

	"pocketd/internal/board"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
)

// boardFeed keeps the owner's desktop current: a snapshot on hello and after every change.
func (c *conn) boardFeed(caps []string) {
	if c.s.Board == nil || !c.who.Has(peer.Own) || !slices.Contains(caps, proto.CapBoard) {
		return
	}
	if c.stopBoard != nil {
		c.pushBoard()
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.stopBoard = cancel
	go func() {
		for {
			changed := c.s.Board.Changed()
			c.pushBoard()
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	}()
}

// pushBoard waits for a verb in flight, so its ack comes first.
func (c *conn) pushBoard() {
	c.boardMu.Lock()
	defer c.boardMu.Unlock()
	tickets, limit := c.s.Board.Snapshot()
	var labels []proto.BoardLabel
	if slices.Contains(c.caps, proto.CapBoardLabels) {
		labels, _ = c.s.Board.Labels()
	}
	c.send(proto.NewBoard(tickets, limit, labels))
	if c.boardCommentsID != "" {
		_ = c.pushBoardComments(false)
	}
}

func (c *conn) pushBoardComments(force bool) error {
	comments, err := c.s.Board.Comments(c.boardCommentsID)
	if err != nil {
		return err
	}
	events, err := c.s.Board.Events(c.boardCommentsID)
	if err != nil {
		return err
	}
	if force || !slices.EqualFunc(comments, c.boardComments, func(a, b proto.TicketComment) bool { return a.ID == b.ID }) || !slices.Equal(events, c.boardEvents) {
		c.boardComments, c.boardEvents = comments, events
		c.send(proto.TicketComments{Type: "board.comments", TicketID: c.boardCommentsID, Comments: comments, Events: events})
	}
	return nil
}

// actor names who a change is by: the signed-in account, else You.
func (c *conn) actor() string {
	if c.s.Cloud != nil {
		if status, err := c.s.Cloud.Status(); err == nil && status.Account != nil && status.Account.Login != "" {
			return status.Account.Login
		}
	}
	return "You"
}

func (c *conn) boardVerb(m proto.ClientMessage) error {
	if c.s.Board == nil || !slices.Contains(c.caps, proto.CapBoard) {
		return proto.ErrMalformed
	}
	c.boardMu.Lock()
	defer c.boardMu.Unlock()
	ack := proto.NewAck(m.ID)
	if err := c.boardDo(m, &ack); err != nil {
		c.send(boardError(m.ID, err))
		return nil
	}
	c.send(ack)
	return nil
}

func (c *conn) boardDo(m proto.ClientMessage, ack *proto.Ack) error {
	store, now := c.s.Board, time.Now()
	switch m.Type {
	case "board.comments", "board.comment":
		if !slices.Contains(c.caps, proto.CapBoardComments) {
			return board.ErrInvalid
		}
		if m.Type == "board.comments" {
			c.boardCommentsID, c.boardComments, c.boardEvents = m.TicketID, nil, nil
			if m.TicketID != "" {
				return c.pushBoardComments(true)
			}
			return nil
		}
		if len(m.CommentFiles) > 0 && !slices.Contains(c.caps, proto.CapBoardCommentFiles) {
			return board.ErrInvalid
		}
		if !slices.Contains(c.caps, proto.CapBoardCommentStorage) && slices.ContainsFunc(m.CommentFiles, func(file proto.CommentFileUpload) bool { return file.Stored }) {
			return board.ErrInvalid
		}
		return store.Comment(m.TicketID, m.ID, c.actor(), m.Body, m.CommentFiles, now)
	case "board.comment.file":
		if !slices.Contains(c.caps, proto.CapBoardCommentFiles) {
			return board.ErrInvalid
		}
		name, data, err := store.CommentFile(m.TicketID, m.CommentFileID)
		if err == nil {
			c.send(proto.CommentFileDownload{Type: "board.comment.file", ID: m.ID, Name: name, FileData: data})
		}
		return err
	case "board.save":
		if m.Ticket.Run != nil && !slices.Contains(c.caps, proto.CapBoardRun) {
			return board.ErrInvalid
		}
		if err := c.usableFolder(m.Ticket.Folder); err != nil {
			return err
		}
		before, had := store.Ticket(m.Ticket.ID)
		t, err := store.SaveIfUnchanged(*m.Ticket, m.StartNow, m.ExpectedChangedAt, now)
		ack.TicketID = t.ID
		if err != nil || !had {
			return err
		}
		if after, ok := store.Ticket(t.ID); ok {
			if after.Title != before.Title {
				_ = store.Log(t.ID, c.actor(), proto.EventRenamed, after.Title, now)
			}
			if after.Prompt != before.Prompt {
				_ = store.Log(t.ID, c.actor(), proto.EventDescribed, "", now)
			}
		}
		return nil
	case "board.delete":
		return store.Delete(m.TicketID)
	case "board.start":
		return store.Start(m.TicketID, now)
	case "board.move":
		return store.MoveIfUnchanged(m.TicketID, m.Column, m.Before, m.ExpectedChangedAt, now)
	case "board.pick":
		if !slices.Contains(c.caps, proto.CapBoardPick) {
			return board.ErrInvalid
		}
		if err := store.Pick(m.TicketID, m.Column, now); err != nil {
			return err
		}
		return store.Log(m.TicketID, c.actor(), proto.EventMoved, m.Column, now)
	case "board.label":
		if !slices.Contains(c.caps, proto.CapBoardLabels) {
			return board.ErrInvalid
		}
		return store.AddLabel(m.Name, now)
	case "board.close":
		if err := store.Close(m.TicketID, proto.ClosedByUser, now); err != nil {
			return err
		}
		return store.Log(m.TicketID, c.actor(), proto.EventMoved, proto.TicketClosed, now)
	case "board.reopen":
		return store.Reopen(m.TicketID, now)
	}
	return store.SetLimit(m.BoardLimit)
}

func boardError(id string, err error) proto.Error {
	switch {
	case errors.Is(err, board.ErrInvalid), errors.Is(err, errFolderUnusable):
		return proto.NewCodedError(id, proto.CodeInvalidTicket, err.Error(), "")
	case errors.Is(err, board.ErrUnknown):
		return proto.NewCodedError(id, proto.CodeUnknownTicket, err.Error(), "")
	case errors.Is(err, errUnknownProject):
		return proto.NewCodedError(id, proto.CodeUnknownProject, err.Error(), "")
	case errors.Is(err, board.ErrBusy), errors.Is(err, board.ErrStarted):
		return proto.NewCodedError(id, proto.CodeTicketBusy, err.Error(), "")
	}
	return proto.NewError(id, err.Error())
}
