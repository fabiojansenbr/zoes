package wsserver

import (
	"context"
	"errors"
	"time"

	"pocketd/internal/proto"
)

// rewindWait bounds a rewind: stopping the turn, putting files back and restarting the agent's conversation.
const rewindWait = 2 * time.Minute

// checkpointed answers the checkpoint verbs; false leaves m to dispatch.
func (c *conn) checkpointed(m proto.ClientMessage) (bool, error) {
	switch m.Type {
	case "checkpoint.list", "checkpoint.preview", "checkpoint.rewind":
	default:
		return false, nil
	}
	t := c.s.Checkpoints
	if t == nil {
		return true, errors.New("Checkpoints are off on this computer")
	}
	switch m.Type {
	case "checkpoint.list":
		turns, err := t.List(m.AgentID)
		if err != nil {
			return true, err
		}
		c.send(proto.NewCheckpointList(m.ID, m.AgentID, turns))
	case "checkpoint.preview":
		// A preview reads the whole work tree; the conn's other messages don't wait.
		go func() {
			pv, err := t.Preview(context.Background(), m.AgentID, m.ItemSeq)
			if err != nil {
				c.send(errorReply(m.ID, err))
				return
			}
			pv.ID = m.ID
			c.send(pv)
		}()
	case "checkpoint.rewind":
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), rewindWait)
			defer cancel()
			done, err := t.Rewind(ctx, m.AgentID, m.ItemSeq, m.Files)
			if err != nil {
				c.send(errorReply(m.ID, err))
				return
			}
			c.send(proto.NewCheckpointRewound(m.ID, m.AgentID, done.Prompt, done.Restored, done.Removed))
		}()
	}
	return true, nil
}
