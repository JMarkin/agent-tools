package store

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// NewDocument prepares a fresh store holding one active connection and reports
// whether the password in url made it into the body: outside a work tree there is
// nothing to commit, inside one git must ignore both the file and the temp names
// after it. The caller publishes the body.
func NewDocument(path, alias, rawURL, drv string) (body []byte, keepPassword bool, err error) {
	dir := filepath.Dir(path)
	_, statErr := os.Stat(dir)
	createdDir := errors.Is(statErr, os.ErrNotExist)
	// The git probe reads the ignore file, so the directory comes first; the shared
	// writer would create it later, and removes only a directory it created.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	createdIgnore, err := ensureIgnoreEntry(dir, libconfig.TempNameShape(path))
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return nil, false, err
	}
	keepPassword, _ = libconfig.SecretAllowed(path)
	if !keepPassword {
		rawURL = WithoutPassword(rawURL)
	}
	body, err = toml.Marshal(contents{
		Connections: map[string]Conn{alias: {URL: rawURL, Driver: drv}},
		Active:      &alias,
	})
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return nil, false, err
	}
	return body, keepPassword, nil
}

// cleanup removes what a failed build created, so a retry starts from scratch.
func cleanup(dir string, createdDir, createdIgnore bool) {
	if createdIgnore {
		_ = os.Remove(filepath.Join(dir, ".gitignore"))
	}
	if createdDir {
		_ = os.Remove(dir)
	}
}
