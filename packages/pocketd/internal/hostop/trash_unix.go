//go:build unix

package hostop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// xdgTrash is the home trash, or for a file on another filesystem, which a
// rename can't cross, the trash at the top of that filesystem. original is
// what its .trashinfo records: path, or path from the top in a top trash.
func xdgTrash(path, dataHome string) (trash, original string, err error) {
	home := filepath.Join(dataHome, "Trash")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", "", err
	}
	if same, err := sameDevice(path, home); same || err != nil {
		return home, path, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", "", err
	}
	top := dir
	for top != filepath.Dir(top) {
		if same, err := sameDevice(top, filepath.Dir(top)); !same || err != nil {
			break
		}
		top = filepath.Dir(top)
	}
	if trash, err = topdirTrash(top); err != nil {
		return "", "", err
	}
	original, err = filepath.Rel(top, filepath.Join(dir, filepath.Base(path)))
	return trash, original, err
}

// topdirTrash is $top/.Trash/$uid when $top/.Trash is a sticky folder, not
// a link, where that can be made, else $top/.Trash-$uid.
func topdirTrash(top string) (string, error) {
	uid := strconv.Itoa(os.Getuid())
	shared := filepath.Join(top, ".Trash")
	if fi, err := os.Lstat(shared); err == nil && fi.IsDir() && fi.Mode()&fs.ModeSticky != 0 {
		if own, err := ownDir(filepath.Join(shared, uid)); err == nil {
			return own, nil
		}
	}
	return ownDir(filepath.Join(top, ".Trash-"+uid))
}

// ownDir makes dir, or accepts it only as a folder of ours that isn't a
// link: in a folder anyone can write to, another user could have made it.
func ownDir(dir string) (string, error) {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() || int(fi.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return "", fmt.Errorf("%s isn't a trash folder of this user's", dir)
	}
	return dir, nil
}

// sameDevice is whether a, itself, is on the filesystem b, after its links,
// is on.
func sameDevice(a, b string) (bool, error) {
	ia, err := os.Lstat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return uint64(ia.Sys().(*syscall.Stat_t).Dev) == uint64(ib.Sys().(*syscall.Stat_t).Dev), nil
}
