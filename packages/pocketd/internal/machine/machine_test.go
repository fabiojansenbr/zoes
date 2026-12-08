package machine

import "testing"

func TestTheMachineIsAMacOnMacOSAPCOnWindowsAndAComputerElsewhere(t *testing.T) {
	for goos, want := range map[string]string{"darwin": "Mac", "windows": "PC", "linux": "computer", "freebsd": "computer"} {
		if got := word(goos); got != want {
			t.Errorf("word(%q) = %q, want %q", goos, got, want)
		}
	}
}
