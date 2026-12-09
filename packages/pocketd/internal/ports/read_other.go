//go:build !linux && !darwin

package ports

// Windows lists no ports yet.
func listeners([]int) []listener { return nil }

func describe(int) (string, int64, bool) { return "", 0, false }
