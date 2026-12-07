//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// HideWindow does nothing outside Windows.
func HideWindow(*exec.Cmd) {}

// Detach starts cmd in its own process group, so Ctrl+C in avd-ksu's terminal leaves it running.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
