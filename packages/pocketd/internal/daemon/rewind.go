package daemon

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"pocketd/internal/agent"
	"pocketd/internal/claude"
	"pocketd/internal/proto"
	"pocketd/internal/state"
)

// Point is the newest reply in the transcript the chat follows: a rewind to the prompt sent next resumes there.
func (c streamDriver) Point() string {
	c.pr.mu.Lock()
	path := c.pr.transcript
	c.pr.mu.Unlock()
	return claude.LastReply(path)
}

// Rewind restarts claude on its conversation at point, which drops every turn after it; the session id stays.
// With no point, the prompt dropped was the first: claude starts a new conversation, which the chat shows from
// empty.
func (c streamDriver) Rewind(point string, _ agent.RewindTo) error {
	edit := func(e *state.Terminal) { e.ResumeAt = point }
	if point == "" {
		edit = func(e *state.Terminal) { e.ConversationID, e.Fresh = newSessionID(), true }
	}
	settled := func(s proto.AgentSummary) bool { return !midTurn(s.Status) }
	if !c.d.restart(c.pr, edit, settled, "") {
		return errors.New("Claude couldn't restart at that message")
	}
	return nil
}

// newSessionID is a random version 4 UUID, as claude takes for --session-id.
func newSessionID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Point is the newest turn of the thread: the prompt sent next starts the turn after it.
func (c codexChatDriver) Point() string {
	if c.x.s == nil {
		return ""
	}
	turns := c.x.s.Turns()
	if len(turns) == 0 {
		return ""
	}
	return turns[len(turns)-1]
}

// Rewind reverts the thread to before the turn that followed point, the first with no point. Codex drops that turn
// and every later one from the thread; the thread stays the same.
func (c codexChatDriver) Rewind(point string, _ agent.RewindTo) error {
	if c.x.s == nil {
		return errStarting
	}
	turns := c.x.s.Turns()
	i := 0
	if point != "" {
		if i = slices.Index(turns, point) + 1; i == 0 {
			return errors.New("Codex no longer has that turn")
		}
	}
	if i >= len(turns) {
		return errors.New("Codex has no turn after that message")
	}
	if _, err := c.x.call("thread/revert", map[string]any{"beforeTurnId": turns[i]}); err != nil {
		return err
	}
	c.x.s.Reverted(turns[i])
	return nil
}

// Point is how many prompts the pi session holds: the prompt sent next is the one after them.
func (c piDriver) Point() string {
	if c.x.s == nil {
		return ""
	}
	return c.x.s.Prompts()
}

// Rewind forks the session at the prompt after point's, which drops it and every later turn; pi goes on in the
// new session the fork opens.
func (c piDriver) Rewind(point string, _ agent.RewindTo) error {
	n, err := strconv.Atoi(point)
	if err != nil || c.x.s == nil {
		return errors.New("This session can't tell where that message was")
	}
	return c.x.s.Fork(n)
}

// Point is where an ACP agent's session stands, which it can't go back to: a rewind opens a new session instead.
func (acpDriver) Point() string { return "" }

// Rewind opens a new session, whose next prompt carries the conversation kept: ACP has no way to drop turns.
func (c acpDriver) Rewind(_ string, to agent.RewindTo) error {
	if c.x.s == nil {
		return errStarting
	}
	return c.x.s.Restart(to.Context)
}
