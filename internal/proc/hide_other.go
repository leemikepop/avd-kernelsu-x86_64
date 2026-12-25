//go:build !windows

package proc

import (
	"context"
	"os/exec"
	"syscall"
)

// HideWindow does nothing outside Windows.
func HideWindow(*exec.Cmd) {}

// Detach starts cmd in its own process group, so Ctrl+C in avd-ksu's terminal leaves it running.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// Script runs a shell script. Ending ctx also ends what the script started.
func Script(ctx context.Context, path string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, path, args...)
	Detach(c)
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	return c
}
