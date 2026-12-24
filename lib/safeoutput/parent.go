// Package safeoutput pins output directories outside managed storage.
package safeoutput

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var ErrUnsafe = errors.New("output must be outside managed storage without linked parents")

// Pin each parent before descending so a symlink swap cannot redirect creation.
func Parent(dest, archive string) (*os.Root, error) {
	for part := range strings.SplitSeq(filepath.ToSlash(dest), "/") {
		if part == ".." {
			return nil, ErrUnsafe
		}
	}
	if dest == "" || strings.HasSuffix(filepath.ToSlash(dest), "/") {
		return nil, ErrUnsafe
	}
	path, err := filepath.Abs(dest)
	if err != nil {
		return nil, err
	}
	return outside(path, archive)
}

func outside(path, archive string) (*os.Root, error) {
	root, err := filepath.Abs(archive)
	if err != nil || archive == "" {
		return nil, ErrUnsafe
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsLocal(rel) {
		return nil, ErrUnsafe
	}
	info, err := os.Stat(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, ErrUnsafe
	}
	return pinnedParent(filepath.Dir(path), info)
}

func pinnedParent(path string, info os.FileInfo) (*os.Root, error) {
	base := filepath.VolumeName(path) + string(filepath.Separator)
	dir, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for part := range strings.SplitSeq(strings.TrimPrefix(path, base), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		next, err := childDir(dir, part, info)
		_ = dir.Close()
		if err != nil {
			return nil, err
		}
		dir = next
	}
	return dir, nil
}

func childDir(dir *os.Root, part string, archive os.FileInfo) (*os.Root, error) {
	before, err := dir.Lstat(part)
	if os.IsNotExist(err) {
		return nil, err
	}
	if err != nil || !before.IsDir() || archive != nil && os.SameFile(archive, before) {
		return nil, ErrUnsafe
	}
	child, err := dir.OpenRoot(part)
	if err != nil {
		return nil, ErrUnsafe
	}
	after, err := child.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		_ = child.Close()
		return nil, ErrUnsafe
	}
	return child, nil
}
