//go:build !windows

package android

import (
	"os/exec"
	"syscall"
)

// detach lets an emulator outlive pocketd, which an upgrade restarts.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
