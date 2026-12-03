//go:build windows

package browser

import "syscall"

// detached has no windows equivalent: the reaper's lifetime follows its parent.
func detached() *syscall.SysProcAttr { return nil }
