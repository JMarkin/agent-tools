//go:build !windows

package upgrade

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/lockfile"
)

// Keep existing access despite umask, without copying special bits or shared writes.
func setInstallMode(source, target string, allowed os.FileMode) error {
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	return os.Chmod(source, info.Mode().Perm()&allowed)
}

func installLock(exe string) (*lockfile.Lock, error) {
	path := filepath.Join(filepath.Dir(exe), ".upgrade")
	// Acquire truncates the PID file. Never follow a link to another target.
	info, err := os.Lstat(path + ".lock")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if info != nil && (!info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 || exe == path+".lock") {
		return nil, errors.New("unsafe upgrade lock path")
	}
	return lockfile.Acquire(path, 0)
}

func replaceFiles(stage, exe, skill string) (bool, error) {
	lock, err := installLock(exe)
	if err != nil {
		return false, err
	}
	defer lock.Unlock()

	program := filepath.Join(stage, "program")
	if err := setInstallMode(program, exe, 0o755); err != nil {
		return false, err
	}
	backup := filepath.Join(stage, "previous-skill")
	if skill != "" {
		doc := filepath.Join(stage, "SKILL.md")
		if err := setInstallMode(doc, skill, 0o644); err != nil {
			return false, err
		}
		if err := os.Link(skill, backup); err != nil {
			return false, err
		}
		if err := os.Rename(doc, skill); err != nil {
			return false, err
		}
	}
	// Publish the executable last so a running command never sees a missing binary.
	err = os.Rename(program, exe)
	if err != nil && skill != "" {
		if restore := os.Rename(backup, skill); restore != nil {
			return false, errors.Join(err, errRollback, restore)
		}
	}
	return false, err
}
