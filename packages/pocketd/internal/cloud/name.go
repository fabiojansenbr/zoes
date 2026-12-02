package cloud

import (
	"os"
	"strings"
	"unicode"
)

const maxName = 100

// CleanName drops control and bidirectional-formatting characters from a device name, trims it and caps it at
// maxName runes. An empty result is the hostname, cleaned the same way.
func CleanName(name string) string {
	if name = cleanName(name); name != "" {
		return name
	}
	host, _ := os.Hostname()
	return cleanName(host)
}

func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), r == 0x061c, r == 0x200e, r == 0x200f, r == 0x2028, r == 0x2029,
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > maxName {
		name = strings.TrimSpace(string(r[:maxName]))
	}
	return name
}
