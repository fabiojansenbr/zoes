package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// tailRead is how much of a transcript's end LastReply reads: a turn's final message is near it.
const tailRead = 4 << 20

// LastReply is the uuid of the newest assistant message on the chain that ends at the transcript's leaf, which
// --resume-session-at takes to drop every turn after it, and that leaf: the newest message of the main chain. A
// rewind leaves the turns it dropped in the file, so the newest assistant line there may be on a branch the
// conversation left. The reply is "" when there is none, as before a first prompt.
func LastReply(path string) (reply, leaf string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return "", ""
	}
	from := max(0, end-tailRead)
	buf := make([]byte, end-from)
	if _, err := f.ReadAt(buf, from); err != nil && err != io.EOF {
		return "", ""
	}
	if from > 0 {
		// The first line read may be cut.
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	byID := map[string]line{}
	for _, raw := range bytes.Split(buf, []byte("\n")) {
		var l line
		if json.Unmarshal(raw, &l) != nil || l.UUID == "" || l.IsSidechain {
			continue
		}
		byID[l.UUID] = l
		leaf = l.UUID
	}
	for id := leaf; id != ""; {
		l, ok := byID[id]
		if !ok {
			break
		}
		if l.Type == "assistant" && !l.IsAPIError {
			return l.UUID, leaf
		}
		delete(byID, id)
		id = l.ParentUUID
	}
	return "", leaf
}
