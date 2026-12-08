package proto

// CapCheckpoints: checkpoint.list, checkpoint.preview, checkpoint.rewind and checkpoint.update, a chat's turn
// checkpoints and the rewind to before one of its prompts.
const CapCheckpoints = "checkpoint.v1"

// Turn is one chat turn's checkpoints: what its prompt, the user item at ItemSeq, found in the work tree, and what
// the turn changed in it. Start and End are commits in the repo at Top; End is "" while the turn runs, and when its
// end couldn't be captured (Status "partial").
type Turn struct {
	ItemSeq int64  `json:"itemSeq"`
	Top     string `json:"top"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Files   int    `json:"files"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Status  string `json:"status"` // captured partial
	At      int64  `json:"at"`
}

type CheckpointList struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	AgentID string `json:"agentId"`
	Turns   []Turn `json:"turns"`
}

func NewCheckpointList(id, agentID string, turns []Turn) CheckpointList {
	if turns == nil {
		turns = []Turn{}
	}
	return CheckpointList{"checkpoint.list", id, agentID, turns}
}

// CheckpointUpdate pushes a turn whose checkpoints changed: its start went in, or its end.
type CheckpointUpdate struct {
	Type    string `json:"type"`
	AgentID string `json:"agentId"`
	Turn    Turn   `json:"turn"`
}

func NewCheckpointUpdate(agentID string, t Turn) CheckpointUpdate {
	return CheckpointUpdate{"checkpoint.update", agentID, t}
}

// CheckpointPreview is what a rewind to before the prompt at ItemSeq would do, for the sheet to say before it
// runs. Paths go back to their content before that prompt (a path that didn't exist then is deleted). Edited
// are those the user changed since a turn of this session last wrote them, Others those a turn of another
// session in the same checkout changed since; a rewind of files overwrites both. Commits is how many commits
// HEAD moved since that prompt: they stay. Files is whether files can go back at all, with Reason when not.
type CheckpointPreview struct {
	Type    string   `json:"type"`
	ID      string   `json:"id"`
	AgentID string   `json:"agentId"`
	ItemSeq int64    `json:"itemSeq"`
	Paths   []string `json:"paths"`
	Edited  []string `json:"edited"`
	Others  []string `json:"others"`
	Skipped []string `json:"skipped"`
	Commits int      `json:"commits"`
	Files   bool     `json:"files"`
	Reason  string   `json:"reason,omitempty"`
}

// CheckpointRewound answers checkpoint.rewind: the prompt the rewind took back, for the composer, and the files
// it put back or deleted.
type CheckpointRewound struct {
	Type     string   `json:"type"`
	ID       string   `json:"id"`
	AgentID  string   `json:"agentId"`
	Prompt   string   `json:"prompt"`
	Restored []string `json:"restored"`
	Removed  []string `json:"removed"`
}

func NewCheckpointRewound(id, agentID, prompt string, restored, removed []string) CheckpointRewound {
	if restored == nil {
		restored = []string{}
	}
	if removed == nil {
		removed = []string{}
	}
	return CheckpointRewound{"checkpoint.rewind", id, agentID, prompt, restored, removed}
}

// checkpointVerb reads checkpoint.list, checkpoint.preview and checkpoint.rewind.
func checkpointVerb(f fields, m *ClientMessage) (handled, ok bool) {
	switch m.Type {
	case "checkpoint.list":
		return true, f.text("agentId", &m.AgentID)
	case "checkpoint.preview":
		return true, f.text("agentId", &m.AgentID) && f.get("itemSeq", &m.ItemSeq) && m.ItemSeq > 0
	case "checkpoint.rewind":
		return true, f.text("agentId", &m.AgentID) && f.get("itemSeq", &m.ItemSeq) && m.ItemSeq > 0 && f.optionalBool("files", &m.Files)
	}
	return false, false
}
