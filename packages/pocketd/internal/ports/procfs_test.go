package ports

import (
	"encoding/binary"
	"net/netip"
	"testing"
)

const tcp = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1435 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41001 1 0000000000000000 100 0 0 10 0
   1: 0100007F:A2C2 0100007F:1435 01 00000000:00000000 00:00000000 00000000  1000        0 41002 1 0000000000000000 20 4 30 10 -1
`

const tcp6 = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0BB8 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41003 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000001000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41004 1 0000000000000000 100 0 0 10 0
   2: 0000000000000000FFFF00000100007F:2382 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41005 1 0000000000000000 100 0 0 10 0
`

func TestOnlyListeningSocketsAreReadFromProcNet(t *testing.T) {
	if binary.NativeEndian.Uint16([]byte{1, 0}) != 1 {
		t.Skip("the fixtures are a little-endian kernel's")
	}
	want := map[string]listener{
		"41001": {port: 5173, addr: netip.MustParseAddr("127.0.0.1")},
		"41003": {port: 3000, addr: netip.MustParseAddr("::")},
		"41004": {port: 8080, addr: netip.MustParseAddr("::1")},
		"41005": {port: 9090, addr: netip.MustParseAddr("127.0.0.1")},
	}
	got := parseTCP([]byte(tcp))
	for k, v := range parseTCP([]byte(tcp6)) {
		got[k] = v
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for inode, l := range want {
		if got[inode] != l {
			t.Errorf("%s = %+v, want %+v", inode, got[inode], l)
		}
	}
}

func TestAProcessStartIsReadPastACommandNameWithParentheses(t *testing.T) {
	stat := "4242 (vite (dev) x) S 4240 4242 4240 34816 4242 4194304 1 0 0 0 1 1 0 0 20 0 1 0 987654 1000 100"
	if ticks, ok := startTicks([]byte(stat)); !ok || ticks != 987654 {
		t.Fatal(ticks, ok)
	}
	if boot, ok := bootTime([]byte("cpu 1 2\nbtime 1765000000\nprocesses 9\n")); !ok || boot != 1765000000 {
		t.Fatal(boot, ok)
	}
}
