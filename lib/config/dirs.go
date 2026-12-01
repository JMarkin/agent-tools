package config

import (
	"os"
	"path/filepath"
)

// Home is the user home directory, "." when unknown; it only fires without HOME.
func Home() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

// DataDir is $XDG_DATA_HOME or ~/.local/share.
func DataDir() string {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(Home(), ".local", "share")
}

// StateDir is $XDG_STATE_HOME or ~/.local/state.
func StateDir() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(Home(), ".local", "state")
}

// CacheDir is $XDG_CACHE_HOME or ~/.cache.
func CacheDir() string {
	if dir := os.Getenv("XDG_CACHE_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(Home(), ".cache")
}
