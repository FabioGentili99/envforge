//go:build windows

package host

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps Windows from flashing a console window for each ssh process.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
