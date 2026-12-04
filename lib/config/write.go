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
// work tree at all. An unknown state reads as a work tree that ignores nothing,
// so it never lets a secret into a file a commit would publish.
type GitState struct {
	Ignored bool
	InRepo  bool
}

// unknownGit is the fail-closed answer: no git binary or a failed probe looks
// exactly like an unprotected repository.
var unknownGit = GitState{InRepo: true}

// IgnoreState asks git about dir; tests swap the seam.
var IgnoreState = queryGitIgnore

// createTemp and renameFile are seams: tests inject a write or rename failure.
var (
	createTemp = os.CreateTemp
	renameFile = os.Rename
)

// SecretAllowed reports whether a secret may be written to path: git ignores
// both the destination and the temp names a write leaves behind. A state git
// cannot answer is refused, never trusted.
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

// PrepareLocal readies a project-level destination: a missing directory (0700)
// plus an ignore file covering TempNameShape, so the git check sees this command's
// own coverage. The returned func removes only what this call created; call it
// when the write that follows fails.
func PrepareLocal(path string) (func(), error) {
	dir := filepath.Dir(path)
	createdDir, err := ensureDir(dir)
	if err != nil {
		return nil, err
	}
	createdIgnore, err := EnsureIgnoreFile(dir, TempNameShape(path))
	if err != nil {
		if createdDir {
			_ = os.Remove(dir)
		}
		return nil, err
	}
	return func() {
		if createdIgnore {
			_ = os.Remove(filepath.Join(dir, ".gitignore"))
		}
		if createdDir {
			_ = os.Remove(dir)
		}
	}, nil
}

// WriteNew publishes body at path atomically and refuses to replace an existing
// file. A failure leaves nothing half-written, so a retry starts from scratch.
func WriteNew(path string, body []byte) error {
	dir := filepath.Dir(path)
	createdDir, err := ensureDir(dir)
	if err != nil {
		return err
	}
	if err := publish(dir, path, body); err != nil {
		if createdDir {
			_ = os.Remove(dir)
		}
		return err
	}
	return nil
}

// WriteAtomic publishes body at path by renaming a 0600 temp file from the same
// directory over it, so the destination never holds a partial file. Unlike
// WriteNew it replaces an existing file; a symlink destination is refused,
// because another program manages what it points at.
func WriteAtomic(path string, body []byte) error {
	if err := refuseSymlink(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	createdDir, err := ensureDir(dir)
	if err != nil {
		return err
	}
	if err := replaceAtomically(dir, path, body); err != nil {
		if createdDir {
			_ = os.Remove(dir)
		}
		return err
	}
	return nil
}

// ensureDir creates dir owner-only and reports whether this call created it.
func ensureDir(dir string) (bool, error) {
	_, statErr := os.Stat(dir)
	created := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return false, errs.Wrap(errs.Config, err, "create %s", dir)
	}
	return created, nil
}

// refuseSymlink stops a write that would replace a package manager's symlink.
func refuseSymlink(path string) error {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return errs.Wrap(errs.Config, err, "stat %s", path)
	case info.Mode()&os.ModeSymlink != 0:
		return errs.New(errs.Config, "config %s is a symlink to a file another program manages", path).
			WithHint("write another file with --config <path>, or use --local")
	}
	return nil
}

// publish links a fully written temp file into place: the destination name never
// refers to a partial file, and an existing file is never replaced.
func publish(dir, path string, body []byte) error {
	name, err := writeTempFile(dir, filepath.Base(path), body)
	if err != nil {
		return err
	}
	if err := os.Link(name, path); err != nil {
		_ = os.Remove(name)
		return errs.Wrap(errs.Config, err, "create %s", path)
	}
	_ = os.Remove(name)
	return nil
}

// replaceAtomically renames a temp file over path, so the old file survives any
// failure before the rename.
func replaceAtomically(dir, path string, body []byte) error {
	name, err := writeTempFile(dir, filepath.Base(path), body)
	if err != nil {
		return err
	}
	if err := renameFile(name, path); err != nil {
		_ = os.Remove(name)
		return errs.Wrap(errs.Config, err, "replace %s", path)
	}
	return nil
}

// writeTempFile writes body to an owner-only temp file in dir and closes it.
func writeTempFile(dir, base string, body []byte) (string, error) {
	tmp, err := createTemp(dir, base+".tmp-")
	if err != nil {
		return "", errs.Wrap(errs.Config, err, "create temp file in %s", dir)
	}
	name := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return "", errs.Wrap(errs.Config, err, "write %s", name)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return "", errs.Wrap(errs.Config, err, "close %s", name)
	}
	return name, nil
}

// queryGitIgnore is the real seam: git owns the ignore rules, nested .gitignore
// files included, so the answer comes from git itself. Anything git cannot
// answer counts as unprotected.
func queryGitIgnore(dir, path string) GitState {
	if _, err := exec.LookPath("git"); err != nil {
		return unknownGit
	}
	inside := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	inside.Dir = dir
	if inside.Run() != nil {
		return unknownGit
	}
	ignore := exec.Command("git", "check-ignore", "-q", "--", path) //nolint:gosec // fixed argv, path follows --
	ignore.Dir = dir
	return GitState{Ignored: ignore.Run() == nil, InRepo: true}
}
