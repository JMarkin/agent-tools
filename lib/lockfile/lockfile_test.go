package lockfile

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAcquireIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	first, err := Acquire(path, time.Second)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	defer func() { _ = first.Unlock() }()

	_, err = Acquire(path, 150*time.Millisecond)
	var busy *Busy
	if !errors.As(err, &busy) {
		t.Fatalf("second lock err = %v, want *Busy", err)
	}
	if busy.Path != path || busy.PID != strconv.Itoa(os.Getpid()) {
		t.Fatalf("busy = %+v, want %s held by this process", busy, path)
	}

	if err := first.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	again, err := Acquire(path, time.Second)
	if err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
	_ = again.Unlock()
}

func TestTimeoutHonorsTheDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	held, err := Acquire(path, time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer func() { _ = held.Unlock() }()

	started := time.Now()
	_, err = Acquire(path, 150*time.Millisecond)
	var busy *Busy
	if !errors.As(err, &busy) {
		t.Fatalf("err = %v, want *Busy", err)
	}
	if elapsed := time.Since(started); elapsed < 100*time.Millisecond {
		t.Fatalf("the wait was not honored: %v", elapsed)
	}
}

func TestHolderPIDIsReadableWhileHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	held, err := Acquire(path, time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer func() { _ = held.Unlock() }()

	raw, err := os.ReadFile(path + ".lock")
	if err != nil {
		t.Fatalf("read lock file: %v", err)
	}
	if got := strings.TrimSpace(string(raw)); got != strconv.Itoa(os.Getpid()) {
		t.Fatalf("lock file holds %q, want this pid", got)
	}
}

func TestNilLockUnlocksQuietly(t *testing.T) {
	var lock *Lock
	if err := lock.Unlock(); err != nil {
		t.Fatalf("nil unlock = %v", err)
	}
}

func TestUnlockReleasesTheFlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	held, err := Acquire(path, time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if err := held.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if _, err := Acquire(path, 50*time.Millisecond); err != nil {
		t.Fatalf("the lock outlived its unlock: %v", err)
	}
}

func TestBusyNamesPathAndHolder(t *testing.T) {
	busy := &Busy{Path: "/tmp/cache.db", PID: "42"}
	if want := "lockfile: /tmp/cache.db held by pid 42"; busy.Error() != want {
		t.Fatalf("Error = %q, want %q", busy.Error(), want)
	}
}

func TestAcquireFileOwnsDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "target")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := open()
	held, err := AcquireFile(f, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Unlock() }()
	next := open()
	start := time.Now()
	_, err = AcquireFile(next, path, 10*time.Millisecond)
	if time.Since(start) < 10*time.Millisecond {
		t.Error("timeout not observed")
	}
	var busy *Busy
	if !errors.As(err, &busy) || busy.Path != path {
		t.Fatalf("lock error: %v", err)
	}
	if _, err := next.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("leaked busy descriptor: %v", err)
	}
	if err := held.Unlock(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("leaked descriptor: %v", err)
	}
}
