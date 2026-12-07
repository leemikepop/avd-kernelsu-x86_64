package proc

import (
	"os/exec"
	"syscall"
)

// HideWindow keeps a console tool from flashing a window when started from the GUI.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

// Detach starts cmd outside our console and process group, so closing avd-ksu's window (or
// Ctrl+C) leaves it running.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | detachedProcess}
}
