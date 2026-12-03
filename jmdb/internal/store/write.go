package store

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// CreateNew writes a fresh store holding one active connection and reports whether
// the password in url made it into the file: outside a work tree there is nothing
// to commit, inside one git must ignore both the file and the temp names after it.
func CreateNew(path, alias, rawURL, drv string) (bool, error) {
	dir := filepath.Dir(path)
	_, statErr := os.Stat(dir)
	createdDir := errors.Is(statErr, os.ErrNotExist)
	// The git probe reads the ignore file, so the directory comes first; the shared
	// writer would create it later, and removes only a directory it created.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	createdIgnore, err := libconfig.EnsureIgnoreFile(dir, libconfig.TempNameShape(path))
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, err
	}
	keepPassword, _ := libconfig.SecretAllowed(path)
	if !keepPassword {
		rawURL = WithoutPassword(rawURL)
	}
	body, err := toml.Marshal(contents{
		Connections: map[string]Conn{alias: {URL: rawURL, Driver: drv}},
		Active:      &alias,
	})
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, err
	}
	if err := libconfig.WriteNew(path, body); err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, err
	}
	return keepPassword, nil
}

// cleanup removes what a failed write created, so a retry starts from scratch.
func cleanup(dir string, createdDir, createdIgnore bool) {
	if createdIgnore {
		_ = os.Remove(filepath.Join(dir, ".gitignore"))
	}
	if createdDir {
		_ = os.Remove(dir)
	}
}
