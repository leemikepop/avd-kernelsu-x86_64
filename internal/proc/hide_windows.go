package proc

import (
	"os/exec"
	"syscall"
)

// HideWindow keeps a console tool from flashing a window when started from the GUI.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
