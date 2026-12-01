package warm

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openLock(t *testing.T, dir string) *Lock {
	t.Helper()
	l, err := Open(filepath.Join(dir, "render.lock"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func TestOpenCreatesMissingStateDir(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "engine", "render.lock"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	_ = l.Close()
}

func TestTwoSharedLeasesCoexist(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	a, b := openLock(t, dir), openLock(t, dir)
	if err := a.Shared(ctx); err != nil {
		t.Fatalf("first shared: %v", err)
	}
	if err := b.Shared(ctx); err != nil {
		t.Fatalf("second shared: %v", err)
	}
}

func TestExclusiveFailsWhileSharedIsHeld(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	held, want := openLock(t, dir), openLock(t, dir)
	if err := held.Shared(ctx); err != nil {
		t.Fatalf("shared: %v", err)
	}
	ok, err := want.TryExclusive()
	if err != nil {
		t.Fatalf("TryExclusive: %v", err)
	}
	if ok {
		t.Fatal("TryExclusive succeeded while a shared lease was held")
	}
	if err := held.Unlock(); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	ok, err = want.TryExclusive()
	if err != nil || !ok {
		t.Fatalf("TryExclusive after unlock = %v, %v; want true, nil", ok, err)
	}
}

func TestExclusiveGivesUpOnTheDeadline(t *testing.T) {
	dir := t.TempDir()
	held, want := openLock(t, dir), openLock(t, dir)
	if err := held.Exclusive(context.Background()); err != nil {
		t.Fatalf("exclusive: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	if err := want.Exclusive(ctx); err == nil {
		t.Fatal("Exclusive returned nil although the lease was taken elsewhere")
	}
}
