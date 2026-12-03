//go:build windows

package cli

import (
	"fmt"
	"os"
)

// settingsTrust reports why a settings file may not be used, empty when it may.
// Windows ACLs, not mode bits, decide who can read a file, so only presence is
// checked here.
func settingsTrust(path string) string {
	if _, err := os.Stat(path); err != nil {
		return fmt.Sprintf("ignoring %s: %v", path, err)
	}
	return ""
}
