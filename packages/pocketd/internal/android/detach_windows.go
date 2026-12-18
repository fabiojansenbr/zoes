package android

import (
	"os/exec"
	"syscall"
)

// detach lets an emulator outlive pocketd, which an upgrade restarts, and opens no console window for it.
func detach(cmd *exec.Cmd) {
	const createNewProcessGroup, createNoWindow = 0x00000200, 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | createNoWindow}
}
