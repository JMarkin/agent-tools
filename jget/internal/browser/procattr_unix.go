//go:build !windows

package browser

import "syscall"

// detached puts the reaper in its own session, so a terminal hangup leaves it
// running with the browser it guards.
func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
