//go:build !windows

package secret

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// setProcessGroup gives the child its own group so a deadline can kill a helper
// it spawned, not only the child.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup kills pid and everything it started.
func killProcessGroup(pid int) error {
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
