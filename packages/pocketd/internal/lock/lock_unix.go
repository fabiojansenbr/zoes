//go:build unix

package lock

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

var errBusy = syscall.EWOULDBLOCK

func lockNB(f *os.File, exclusive bool) error {
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	return syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
}

// Keep copies l's fd to one that survives exec. The flock belongs to the open
// file, so the exec'd image holds it with no gap.
func (l *Lock) Keep() (int, error) {
	rc, err := l.f.SyscallConn()
	if err != nil {
		return 0, err
	}
	var fd int
	var dupErr error
	if err := rc.Control(func(p uintptr) { fd, dupErr = unix.FcntlInt(p, unix.F_DUPFD, 0) }); err != nil {
		return 0, err
	}
	return fd, dupErr
}

// Check fails unless fd, which an image before exec kept, is home's lock: another channel's build has a home of its own.
// It compares files, as a home that moved leaves a symlink at its old path.
func Check(fd int, home string) error {
	var kept, own unix.Stat_t
	if err := unix.Fstat(fd, &kept); err != nil {
		return fmt.Errorf("lock: fd %d: %w", fd, err)
	}
	if err := unix.Stat(path(home), &own); err != nil {
		return fmt.Errorf("lock: %s: %w", path(home), err)
	}
	if kept.Dev != own.Dev || kept.Ino != own.Ino {
		return fmt.Errorf("lock: this pocketd serves %s, and the lock handed down is another home's", home)
	}
	return nil
}

// Adopt is the lock an image before exec kept as fd, once Check passes it.
func Adopt(fd int, home string) (*Lock, error) {
	if err := Check(fd, home); err != nil {
		return nil, err
	}
	syscall.CloseOnExec(fd)
	return &Lock{os.NewFile(uintptr(fd), path(home))}, nil
}
