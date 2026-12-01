package state

import (
	"path/filepath"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

func TestDirFollowsEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvDir, dir)
	if got := Dir(); got != dir {
		t.Fatalf("Dir = %q, want %q", got, dir)
	}
	if got := Path("cache.db"); got != filepath.Join(dir, "cache.db") {
		t.Fatalf("Path = %q", got)
	}
}

func TestLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	first, err := LockFile(path, time.Second)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	defer func() { _ = first.Unlock() }()

	_, err = LockFile(path, 150*time.Millisecond)
	if code := errs.CodeOf(err); code != errs.Busy {
		t.Fatalf("second lock code = %d, want %d (%v)", code, errs.Busy, err)
	}

	if err := first.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	again, err := LockFile(path, time.Second)
	if err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
	_ = again.Unlock()
}
