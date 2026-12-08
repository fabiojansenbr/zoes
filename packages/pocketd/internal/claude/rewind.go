package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// tailRead is how much of a transcript's end LastReply reads: a turn's final message is near it.
const tailRead = 4 << 20

// LastReply is the uuid of the newest assistant message in the main chain of the transcript at path, which
// --resume-session-at takes to drop every turn after it; "" when there is none, as before a first prompt.
func LastReply(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return ""
	}
	from := max(0, end-tailRead)
	buf := make([]byte, end-from)
	if _, err := f.ReadAt(buf, from); err != nil && err != io.EOF {
		return ""
	}
	if from > 0 {
		// The first line read may be cut.
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	lines := bytes.Split(buf, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var l line
		if json.Unmarshal(lines[i], &l) != nil {
			continue
		}
		if l.Type == "assistant" && !l.IsSidechain && !l.IsAPIError && l.UUID != "" {
			return l.UUID
		}
	}
	return ""
}
