package cache

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

var errUnsafe = errors.New("unsafe page cache permissions or link")
var errGit = errors.New("page cache is not protected from Git staging")

func private(info fs.FileInfo, dir bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return false
	}
	if dir {
		return info.IsDir() && info.Mode().Perm() == 0o700
	}
	return info.Mode().IsRegular() && info.Mode().Perm() == 0o600 && st.Nlink == 1
}

func privateDir(path string, offline bool) (*os.Root, error) {
	if !offline {
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !private(info, true) {
		return nil, errUnsafe
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		_ = root.Close()
		return nil, errUnsafe
	}
	return root, nil
}

func openDirectory(base, target string, offline bool) (*os.Root, error) {
	if !offline {
		if err := os.MkdirAll(base, 0o700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errUnsafe
	}
	return openTarget(filepath.Join(base, "cache"), target, offline)
}

func openTarget(cacheDir, target string, offline bool) (*os.Root, error) {
	root, err := privateDir(cacheDir, offline)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	if !offline {
		if err := protect(root); err != nil {
			return nil, err
		}
	}
	dir, err := privateDir(filepath.Join(cacheDir, target), offline)
	if err != nil {
		return nil, err
	}
	if !offline {
		if err := checkGit(dir); err != nil {
			_ = dir.Close()
			return nil, err
		}
	}
	return dir, nil
}

func protect(root *os.Root) error {
	const name = ".gitignore"
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString("*\n")
		return errors.Join(err, f.Close())
	}
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	data, err := readPrivate(root, name)
	if err != nil || strings.TrimSpace(string(data)) != "*" {
		return errGit
	}
	return nil
}

func checkGit(dir *os.Root) error {
	if _, err := dir.Lstat(".gitignore"); !errors.Is(err, fs.ErrNotExist) {
		return errGit
	}
	for parent := dir.Name(); ; parent = filepath.Dir(parent) {
		_, err := os.Lstat(filepath.Join(parent, ".git"))
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return errGit
		}
		if parent == filepath.Dir(parent) {
			return nil
		}
	}
	// No tracked files and no nested override means the wildcard covers every temporary name.
	tracked := exec.Command("git", "ls-files", "-z", "--", ".")
	tracked.Dir = dir.Name()
	raw, err := tracked.Output()
	if err != nil || len(raw) > 0 {
		return errGit
	}
	ignored := exec.Command("git", "check-ignore", "-q", "--", "123.md")
	ignored.Dir = dir.Name()
	if ignored.Run() != nil {
		return errGit
	}
	return nil
}

func privateFile(root *os.Root, name string, flags int) (*os.File, error) {
	info, err := root.Lstat(name)
	if err == nil && !private(info, false) {
		return nil, errUnsafe
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f, err := root.OpenFile(name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !private(actual, false) || info != nil && !os.SameFile(info, actual) {
		_ = f.Close()
		return nil, errUnsafe
	}
	return f, nil
}

func readPrivate(root *os.Root, name string) ([]byte, error) {
	f, err := privateFile(root, name, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

func replace(root *os.Root, name string, body []byte) error {
	if info, err := root.Lstat(name); err == nil {
		if !private(info, false) {
			return errUnsafe
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := fmt.Sprintf(".%s.%s", name, rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	_, err = f.Write(body)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := root.Rename(tmp, name); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
