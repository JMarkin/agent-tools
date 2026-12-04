package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// TestSecretAllowedFailsClosedWithoutGit covers the hole a missing git binary
// opened: no answer about the ignore rules must never read as "safe".
func TestSecretAllowedFailsClosedWithoutGit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)

	allowed, inRepo := SecretAllowed(filepath.Join(dir, "config.toml"))
	if allowed {
		t.Fatal("an unknown git state must not allow a secret")
	}
	if !inRepo {
		t.Fatal("an unknown git state must report a work tree")
	}
}

// TestSecretAllowedFailsClosedWhenRevParseFails covers a broken or unreadable
// repository, which git cannot tell apart from a plain directory.
func TestSecretAllowedFailsClosedWhenRevParseFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	replay := func(body string) {
		t.Helper()
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+body), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		if allowed, _ := SecretAllowed(path); allowed {
			t.Fatalf("git %q must not allow a secret", body)
		}
	}
	replay("exit 128\n")
	// check-ignore says "not ignored": still not safe.
	replay("if [ \"$1\" = rev-parse ]; then exit 0; fi\nexit 1\n")
}

func TestWriteAtomicReplacesAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	var tempDir string
	var tempMode os.FileMode
	prevCreate, prevRename := createTemp, renameFile
	t.Cleanup(func() { createTemp, renameFile = prevCreate, prevRename })
	createTemp = func(parent, pattern string) (*os.File, error) {
		file, err := os.CreateTemp(parent, pattern)
		if err != nil {
			return nil, err
		}
		tempDir = filepath.Dir(file.Name())
		if info, statErr := file.Stat(); statErr == nil {
			tempMode = info.Mode().Perm()
		}
		return file, nil
	}

	if err := WriteAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if tempDir != dir {
		t.Fatalf("temp file in %q, want the destination directory %q", tempDir, dir)
	}
	if tempMode != 0o600 {
		t.Errorf("temp mode = %o, want 600", tempMode)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "new" {
		t.Fatalf("content = %q, want the replacement", body)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("content mode = %o, want 600", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("write left %d entries, want only the config", len(entries))
	}
}

// TestPrepareLocalSatisfiesGit covers the ignore rule end to end: real git must
// ignore the config and the temp names a write leaves behind.
func TestPrepareLocalSatisfiesGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	dir := filepath.Join(t.TempDir(), "project")
	path := filepath.Join(dir, "config.toml")
	if _, err := PrepareLocal(path); err != nil {
		t.Fatal(err)
	}
	init := exec.Command(git, "init", "--quiet")
	init.Dir = dir
	if err := init.Run(); err != nil {
		t.Skipf("git init failed: %v", err)
	}

	allowed, inRepo := SecretAllowed(path)
	if !inRepo {
		t.Fatal("the prepared directory must read as a work tree")
	}
	if !allowed {
		t.Fatal("the ignore file PrepareLocal wrote must cover the config and its temp names")
	}
}

func TestWriteAtomicCreatesTheParentDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "deeper")
	path := filepath.Join(dir, "config.toml")

	if err := WriteAtomic(path, []byte("body")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("created dir mode = %o, want 700", got)
	}
}

func TestWriteAtomicRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "managed.toml")
	if err := os.WriteFile(target, []byte("managed"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	err := WriteAtomic(link, []byte("mine"))
	if err == nil {
		t.Fatal("a symlink destination must be refused")
	}
	if errs.CodeOf(err) != errs.Config {
		t.Errorf("code = %v, want Config", errs.CodeOf(err))
	}
	if !strings.Contains(err.Error(), link) {
		t.Errorf("error must name %s: %v", link, err)
	}
	var typed *errs.Error
	if !errors.As(err, &typed) {
		t.Fatalf("error = %T, want a typed error", err)
	}
	for _, want := range []string{"--config", "--local"} {
		if !strings.Contains(typed.Hint, want) {
			t.Errorf("hint %q must mention %s", typed.Hint, want)
		}
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "managed" {
		t.Fatalf("target content = %q, want it untouched", body)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink must survive a refused write")
	}
}

// TestWriteAtomicCleansUpAfterWriteFailure injects a closed temp file, so the
// body never lands and the destination keeps its old content.
func TestWriteAtomicCleansUpAfterWriteFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	prev := createTemp
	t.Cleanup(func() { createTemp = prev })
	var leaked string
	createTemp = func(parent, pattern string) (*os.File, error) {
		file, err := os.CreateTemp(parent, pattern)
		if err != nil {
			return nil, err
		}
		leaked = file.Name()
		if err := file.Close(); err != nil {
			return nil, err
		}
		return file, nil
	}

	if err := WriteAtomic(path, []byte("new")); err == nil {
		t.Fatal("a failed write must report an error")
	}
	if _, err := os.Stat(leaked); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp file %s left behind", leaked)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "old" {
		t.Fatalf("content = %q, want the previous file", body)
	}
}

// TestWriteAtomicCleansUpAfterRenameFailure keeps the parent directory rule: a
// directory this call created goes away again, and no partial file survives.
func TestWriteAtomicCleansUpAfterRenameFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fresh")
	path := filepath.Join(dir, "config.toml")

	prev := renameFile
	t.Cleanup(func() { renameFile = prev })
	renameFile = func(_, _ string) error { return errors.New("rename refused") }

	if err := WriteAtomic(path, []byte("body")); err == nil {
		t.Fatal("a failed rename must report an error")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory %s left behind", dir)
	}
}

func TestPrepareLocalCreatesDirAndIgnoreFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project")
	path := filepath.Join(dir, "config.toml")

	undo, err := PrepareLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("dir mode = %o, want 700", got)
	}
	body, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if want := TempNameShape(path) + "\n"; string(body) != want {
		t.Fatalf("ignore body = %q, want %q", body, want)
	}

	undo()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rollback must remove the directory it created")
	}
}

func TestPrepareLocalKeepsWhatItDidNotCreate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ignore := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(ignore, []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	undo, err := PrepareLocal(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	undo()
	body, err := os.ReadFile(ignore)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "other\n" {
		t.Fatalf("ignore body = %q, want it untouched", body)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Errorf("dir mode = %o, want 755", got)
	}
}

// TestPrepareLocalRollsBackFailedWrite walks the real order: prepare, fail the
// publish, undo — nothing this call created may survive.
func TestPrepareLocalRollsBackFailedWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project")
	path := filepath.Join(dir, "config.toml")

	undo, err := PrepareLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	prev := renameFile
	t.Cleanup(func() { renameFile = prev })
	renameFile = func(_, _ string) error { return errors.New("rename refused") }

	if err := WriteAtomic(path, []byte("body")); err == nil {
		t.Fatal("a failed rename must report an error")
	}
	undo()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory %s left behind", dir)
	}
}
