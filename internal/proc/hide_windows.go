package proc

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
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

// Script runs a batch file without a window. cmd.exe splits unquoted arguments at ";" and "=", so
// every one is quoted; none may contain a quote. Ending ctx also ends what the script started.
func Script(ctx context.Context, path string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "cmd.exe")
	line := `cmd.exe /d /s /c ""` + path + `"`
	for _, a := range args {
		line += ` "` + strings.ReplaceAll(a, `"`, "") + `"`
	}
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: line + `"`}
	c.Cancel = func() error {
		k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid))
		HideWindow(k)
		return k.Run()
	}
	return c
}
