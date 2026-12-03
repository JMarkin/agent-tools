//go:build !windows

package cli

import (
	"fmt"
	"os"
	"syscall"
)

// settingsTrust reports why a settings file may not be used, empty when it may.
func settingsTrust(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Sprintf("ignoring %s: %v", path, err)
	}
	return trustRefusal(path, info.Mode().Perm(), fileOwner(info), os.Getuid())
}

// fileOwner returns the uid that owns the file.
func fileOwner(info os.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}
