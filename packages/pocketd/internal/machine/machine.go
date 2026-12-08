// Package machine names the machine pocketd runs on as its OS's own text does, for the messages people read.
package machine

import "runtime"

// Word is the machine as a word, "Mac" on macOS, "PC" on Windows and "computer" elsewhere, as in "your Mac" or
// "this computer". The desktop names it the same way.
var Word = word(runtime.GOOS)

func word(goos string) string {
	switch goos {
	case "darwin":
		return "Mac"
	case "windows":
		return "PC"
	}
	return "computer"
}
