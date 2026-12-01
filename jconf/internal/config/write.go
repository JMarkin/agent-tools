package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// ignoreBody is written next to a fresh config: the file and its write-temp names.
const ignoreBody = ProjectFile + "*\n"

// gitIgnoreState reports whether path is ignored and whether dir is a work tree.
// Unknown states (no git, not a repository) mean "not ignored", so no token is
// written into something git would happily publish.
var gitIgnoreState = func(dir, path string) (ignored, inRepo bool) {
	inside := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	inside.Dir = dir
	if inside.Run() != nil {
		return false, false
	}
	ignore := exec.Command("git", "check-ignore", "-q", "--", path) //nolint:gosec // fixed argv, path is one argument after --
	ignore.Dir = dir
	return ignore.Run() == nil, true
}

// WriteNew writes cfg to path and reports whether the token made it into the
// file: outside a work tree there is nothing to commit, inside one git must
// ignore both the destination and the temp shape around it.
func WriteNew(path string, cfg *Config) (bool, error) {
	dir := filepath.Dir(path)
	_, statErr := os.Stat(dir)
	createdDir := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, errs.Wrap(errs.Config, err, "create %s", dir)
	}
	createdIgnore, err := ensureIgnoreFile(dir)
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, err
	}
	ignoredPath, inRepo := gitIgnoreState(dir, path)
	ignoredTemp, _ := gitIgnoreState(dir, path+".tmp-probe")
	keepToken := !inRepo || (ignoredPath && ignoredTemp)
	if !keepToken {
		cfg = withoutTokens(cfg)
	}
	body, err := toml.Marshal(cfg)
	if err != nil {
		cleanup(dir, createdDir, createdIgnore)
		return false, errs.Wrap(errs.Config, err, "encode config")
	}
	if err := publish(dir, path, body); err != nil {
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

// ensureIgnoreFile creates .jconf/.gitignore when absent and reports whether it
// was this call that created it.
func ensureIgnoreFile(dir string) (bool, error) {
	path := filepath.Join(dir, ".gitignore")
	switch _, err := os.Stat(path); {
	case err == nil:
		return false, nil
	case !errors.Is(err, os.ErrNotExist):
		return false, errs.Wrap(errs.Config, err, "stat %s", path)
	}
	if err := os.WriteFile(path, []byte(ignoreBody), 0o600); err != nil {
		return false, errs.Wrap(errs.Config, err, "write %s", path)
	}
	return true, nil
}

// publish links a fully written temp file into place: the destination name never
// refers to a partial file, and an existing file is never replaced.
func publish(dir, path string, body []byte) error {
	tmp, err := os.CreateTemp(dir, ProjectFile+".tmp-")
	if err != nil {
		return errs.Wrap(errs.Config, err, "create temp file in %s", dir)
	}
	name := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return errs.Wrap(errs.Config, err, "write %s", name)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return errs.Wrap(errs.Config, err, "close %s", name)
	}
	if err := os.Link(name, path); err != nil {
		_ = os.Remove(name)
		return errs.Wrap(errs.Config, err, "create %s", path)
	}
	_ = os.Remove(name)
	return nil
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
