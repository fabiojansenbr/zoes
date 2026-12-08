//go:build !linux

package proc

import "time"

// Group finds a terminal's foreground group. Off Linux the kernel answers by group directly, so it keeps nothing.
type Group struct{}

// Members lists group pgid's live processes, in pid order. root and now go unused.
func (*Group) Members(pgid, _ int, _ time.Time) ([]int, error) {
	return Members(pgid)
}
