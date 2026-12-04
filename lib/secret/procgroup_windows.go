//go:build windows

package secret

import (
	"errors"
	"os"
	"os/exec"
)

// setProcessGroup is a no-op: Windows has no process group to kill as a tree.
func setProcessGroup(*exec.Cmd) {}

// killProcessGroup kills the child only; a helper it spawned may outlive it.
// shortcut: no job object on windows, add one when a windows backend spawns helpers
func killProcessGroup(pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return os.ErrProcessDone
	}
	err = proc.Kill()
	if errors.Is(err, os.ErrProcessDone) {
		return os.ErrProcessDone
	}
	return err
}
