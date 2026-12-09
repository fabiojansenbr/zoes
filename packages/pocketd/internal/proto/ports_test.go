package proto

import "testing"

var portsServerGolden = map[string]any{
	"ports_list": NewPortList("r1", []Port{{Pid: 4242, Pgid: 4240, Port: 5173, Address: "127.0.0.1", TerminalID: "t1", Cwd: "/Users/me/dev/pocket",
		Argv: []string{"node", "/Users/me/dev/pocket/node_modules/.bin/vite"}, StartedAt: 1765180000}}),
	"ports_list_push":    NewPortList("", nil),
	"port_stopped":       NewPortStopped("r2", 4242),
	"error_port_unknown": NewErrorCode("r2", CodePortUnknown, "Nothing here is listening with that process"),
}

func TestPortStopNeedsAWholePid(t *testing.T) {
	for _, raw := range []string{
		`{"type":"port.stop","id":"1"}`,
		`{"type":"port.stop","id":"1","pid":0}`,
		`{"type":"port.stop","id":"1","pid":1.5}`,
		`{"type":"port.stop","id":"1","pid":"4242"}`,
	} {
		if _, err := DecodeClient([]byte(raw)); err != ErrMalformed {
			t.Errorf("%s: got %v, want ErrMalformed", raw, err)
		}
	}
}
