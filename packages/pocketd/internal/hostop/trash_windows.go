package hostop

import (
	"errors"
	"path/filepath"
	"strings"
)

func xdgTrash(path, dataHome string) (string, string, error) {
	return "", "", errors.ErrUnsupported
}

func sameDevice(a, b string) (bool, error) {
	return strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b)), nil
}
