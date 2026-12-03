//go:build unix

package hostop

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestTrashXDGPutsAFileOnAnotherFilesystemInThatMountsTrash(t *testing.T) {
	dir, err := os.MkdirTemp("/dev/shm", "pk")
	if err != nil {
		t.Skip("no /dev/shm")
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	data := t.TempDir()
	if same, _ := sameDevice(dir, data); same {
		t.Skip("/dev/shm is on the same filesystem as the temp dir")
	}
	trash := "/dev/shm/.Trash-" + strconv.Itoa(os.Getuid())
	if _, err := os.Lstat(trash); err == nil {
		t.Skipf("%s is already there", trash)
	}
	t.Cleanup(func() { os.RemoveAll(trash) })
	path := filepath.Join(dir, "debug.log")
	write(t, path, "x")
	got, err := trashXDG(path, data)
	if err != nil || got != filepath.Join(trash, "files", "debug.log") {
		t.Fatalf("%q %v", got, err)
	}
	if b, _ := os.ReadFile(got); string(b) != "x" {
		t.Fatalf("trashed file holds %q", b)
	}
	info, _ := os.ReadFile(filepath.Join(trash, "info", "debug.log.trashinfo"))
	if want := "Path=" + strings.TrimPrefix(path, "/dev/shm/") + "\n"; !strings.Contains(string(info), want) {
		t.Fatalf("%q lacks %q", info, want)
	}
}

func TestTopdirTrashUsesTheSharedTrashOnlyWhenStickyAndNotALink(t *testing.T) {
	uid := strconv.Itoa(os.Getuid())
	own := ".Trash-" + uid
	cases := []struct {
		name string
		make func(top string)
		want string
	}{
		{"none", func(string) {}, own},
		{"sticky", func(top string) {
			os.Mkdir(filepath.Join(top, ".Trash"), 0o777)
			os.Chmod(filepath.Join(top, ".Trash"), 0o777|fs.ModeSticky)
		}, filepath.Join(".Trash", uid)},
		{"not sticky", func(top string) { os.Mkdir(filepath.Join(top, ".Trash"), 0o777) }, own},
		{"link", func(top string) {
			os.Mkdir(filepath.Join(top, "elsewhere"), 0o777)
			os.Chmod(filepath.Join(top, "elsewhere"), 0o777|fs.ModeSticky)
			os.Symlink(filepath.Join(top, "elsewhere"), filepath.Join(top, ".Trash"))
		}, own},
	}
	for _, c := range cases {
		top := t.TempDir()
		c.make(top)
		if got, err := topdirTrash(top); err != nil || got != filepath.Join(top, c.want) {
			t.Errorf("%s: %q %v", c.name, got, err)
		}
	}
}

func TestTopdirTrashRefusesATrashFolderThatIsALink(t *testing.T) {
	top := t.TempDir()
	os.Mkdir(filepath.Join(top, "planted"), 0o700)
	os.Symlink(filepath.Join(top, "planted"), filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid())))
	if got, err := topdirTrash(top); err == nil || !strings.Contains(err.Error(), "isn't a trash folder") {
		t.Fatalf("%q %v", got, err)
	}
}
