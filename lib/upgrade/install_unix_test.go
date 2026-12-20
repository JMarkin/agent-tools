//go:build !windows

package upgrade

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/lockfile"
)

func TestInstallLockRejectsLink(t *testing.T) {
	bin := t.TempDir()
	exe := filepath.Join(bin, "jmdb")
	checkInstallErr(t, os.WriteFile(exe, []byte("old"), 0o700))
	checkInstallErr(t, os.Symlink(exe, filepath.Join(bin, ".upgrade.lock")))
	if lock, err := installLock(exe); err == nil {
		checkInstallErr(t, lock.Unlock())
		t.Fatal("accepted symlink lock")
	}
	installContent(t, exe, "old")
}

func TestInstallLockedAndModes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	checkInstallErr(t, err)
	exe, skill := filepath.Join(root, tarProgram), filepath.Join(root, tarSkill)
	for _, path := range []string{exe, skill} {
		checkInstallErr(t, os.MkdirAll(filepath.Dir(path), 0o755))
		checkInstallErr(t, os.WriteFile(path, []byte("old"), 0o600))
		checkInstallErr(t, os.Chmod(path, 0o777))
	}
	archive := installTar(t, tarProgram, tarSkill)
	lock, err := installLock(exe)
	checkInstallErr(t, err)
	_, err = install(exe, "jmdb", archive)
	checkInstallErr(t, lock.Unlock())
	var busy *lockfile.Busy
	if !errors.As(err, &busy) {
		t.Fatalf("expected busy, got %v", err)
	}
	installContent(t, exe, "old")
	installContent(t, skill, "old")
	defer syscall.Umask(syscall.Umask(0o077))
	_, err = install(exe, "jmdb", archive)
	checkInstallErr(t, err)
	for path, want := range map[string]os.FileMode{exe: 0o755, skill: 0o644} {
		info, err := os.Stat(path)
		checkInstallErr(t, err)
		if info.Mode() != want {
			t.Errorf("%s: mode %v, want %v", path, info.Mode(), want)
		}
	}
}
