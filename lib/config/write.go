package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// The config directory may hold a secret, so it is owner-only.
const (
	dirMode  = 0o700
	fileMode = 0o600
)

// GitState reports whether a path is git-ignored, and whether its directory is a
// work tree at all. Unknown states (no git, not a repository) are "not ignored",
// so a secret never lands in something a commit would publish.
type GitState struct {
	Ignored bool
	InRepo  bool
}

// IgnoreState asks git about dir; tests swap the seam.
var IgnoreState = queryGitIgnore

// SecretAllowed reports whether a secret may be written to path: either the
// directory is not a work tree (nothing to commit) or git ignores both the
// destination and the temp names a write leaves behind.
func SecretAllowed(path string) (allowed, inRepo bool) {
	dir := filepath.Dir(path)
	dest := IgnoreState(dir, path)
	if !dest.InRepo {
		return true, false
	}
	tmp := IgnoreState(dir, path+".tmp-probe")
	return dest.Ignored && tmp.Ignored, true
}

// TempNameShape is the glob covering a write's temp names, so the ignore file
// keeps them out of git too.
func TempNameShape(path string) string { return filepath.Base(path) + "*" }

// EnsureIgnoreFile writes dir/.gitignore with glob when the file is absent and
// reports whether this call created it.
func EnsureIgnoreFile(dir, glob string) (bool, error) {
	path := filepath.Join(dir, ".gitignore")
	switch _, err := os.Stat(path); {
	case err == nil:
		return false, nil
	case !errors.Is(err, os.ErrNotExist):
		return false, errs.Wrap(errs.Config, err, "stat %s", path)
	}
	if err := os.WriteFile(path, []byte(glob+"\n"), fileMode); err != nil {
		return false, errs.Wrap(errs.Config, err, "write %s", path)
	}
	return true, nil
}

// WriteNew publishes body at path atomically and refuses to replace an existing
// file. A failure leaves nothing half-written, so a retry starts from scratch.
func WriteNew(path string, body []byte) error {
	dir := filepath.Dir(path)
	_, statErr := os.Stat(dir)
	createdDir := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return errs.Wrap(errs.Config, err, "create %s", dir)
	}
	if err := publish(dir, path, body); err != nil {
		if createdDir {
			_ = os.Remove(dir)
		}
		return err
	}
	return nil
}

// publish links a fully written temp file into place: the destination name never
// refers to a partial file, and an existing file is never replaced.
func publish(dir, path string, body []byte) error {
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-")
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

// queryGitIgnore is the real seam: git owns the ignore rules, nested .gitignore
// files included, so the answer comes from git itself.
func queryGitIgnore(dir, path string) GitState {
	if _, err := exec.LookPath("git"); err != nil {
		return GitState{}
	}
	inside := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	inside.Dir = dir
	if inside.Run() != nil {
		return GitState{}
	}
	ignore := exec.Command("git", "check-ignore", "-q", "--", path) //nolint:gosec // fixed argv, path follows --
	ignore.Dir = dir
	return GitState{Ignored: ignore.Run() == nil, InRepo: true}
}
