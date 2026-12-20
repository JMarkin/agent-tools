//go:build unix

package config

import (
	"os"
	"syscall"
)

// Opening a FIFO must not block before the regular-file check.
const nonblock = syscall.O_NONBLOCK

func ownedImport(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
func trustedImport(info os.FileInfo) bool {
	return ownedImport(info) && info.Mode().Perm()&0o022 == 0
}

func privateImport(info os.FileInfo) bool {
	perm := info.Mode().Perm()
	return ownedImport(info) && (perm == 0o400 || perm == 0o600)
}
