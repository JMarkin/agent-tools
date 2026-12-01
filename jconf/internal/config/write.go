package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
)

// WriteNew writes cfg to path and reports whether the token made it into the
// file: outside a work tree there is nothing to commit, inside one git must
// ignore both the destination and the temp shape around it.
func WriteNew(path string, cfg *Config) (bool, error) {
	dir := filepath.Dir(path)
	_, statErr := os.Stat(dir)
	createdDir := errors.Is(statErr, os.ErrNotExist)
	// The git probe reads the ignore file, so the directory comes first; the shared
	// writer would create it later, and removes only a directory it created.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, errs.Wrap(errs.Config, err, "create %s", dir)
	}
	createdIgnore, err := libconfig.EnsureIgnoreFile(dir, libconfig.TempNameShape(path))
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, err
	}
	keepToken, _ := libconfig.SecretAllowed(path)
	if !keepToken {
		cfg = withoutTokens(cfg)
	}
	body, err := toml.Marshal(cfg)
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, errs.Wrap(errs.Config, err, "encode config")
	}
	if err := libconfig.WriteNew(path, body); err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, err
	}
	return keepToken, nil
}

// withoutTokens copies the config with every token dropped.
func withoutTokens(cfg *Config) *Config {
	targets := make(map[string]*Target, len(cfg.Targets))
	for name, target := range cfg.Targets {
		plain := *target
		plain.Token = ""
		targets[name] = &plain
	}
	return &Config{Default: cfg.Default, Targets: targets}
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
