package cache

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

func TestLockIsExclusive(t *testing.T) {
	store, writer := newCache(t)
	_ = writer.Close() // the shared session holds the lock this test needs
	first, err := store.Lock(time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	started := time.Now()
	if _, err := store.Lock(150 * time.Millisecond); err == nil {
		t.Fatal("a second writer must not get the lock")
	} else if errs.Code(err) != errs.CodeBusy {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
	if elapsed := time.Since(started); elapsed < 100*time.Millisecond {
		t.Fatalf("the lock wait was not honored: %v", elapsed)
	}
	if err := first.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	second, err := store.Lock(time.Second)
	if err != nil {
		t.Fatalf("relock: %v", err)
	}
	if err := second.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
}

func TestLockNamesTheHolder(t *testing.T) {
	store, writer := newCache(t)
	_ = writer.Close()
	held, err := store.Lock(time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer func() { _ = held.Unlock() }()

	_, err = store.Lock(50 * time.Millisecond)
	if err == nil {
		t.Fatal("expected a busy error")
	}
	if want := "pid " + strconv.Itoa(os.Getpid()); !errors.Is(err, err) || !strings.Contains(err.Error(), want) {
		t.Fatalf("busy error %q does not name %q", err.Error(), want)
	}
}

func TestWriterBusyWithinTimeout(t *testing.T) {
	store, writer := newCache(t)
	_ = writer.Close()
	held, err := store.Lock(time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer func() { _ = held.Unlock() }()

	started := time.Now()
	_, err = OpenWriter(t.Context(), store.Path, time.Second)
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("a second writer must not get the lock")
	}
	if errs.Code(err) != errs.CodeBusy {
		t.Fatalf("code = %d (%v)", errs.Code(err), err)
	}
	if want := "pid " + strconv.Itoa(os.Getpid()); !strings.Contains(err.Error(), want) {
		t.Fatalf("busy error %q does not name %q", err.Error(), want)
	}
	if elapsed < 900*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("the timeout was not honored: gave up after %v, want ~1s", elapsed)
	}
}

func TestWithLockReleasesOnFailure(t *testing.T) {
	store, writer := newCache(t)
	_ = writer.Close()
	boom := errors.New("boom")
	if err := store.WithLock(context.Background(), time.Second, func(context.Context) error {
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("work error = %v", err)
	}
	if err := store.WithLock(context.Background(), 50*time.Millisecond, func(context.Context) error {
		return nil
	}); err != nil {
		t.Fatalf("the lock leaked after a failure: %v", err)
	}
}

func TestWithWriteReleasesOnFailure(t *testing.T) {
	store, writer := newCache(t)
	_ = writer.Close()
	boom := errors.New("boom")
	if err := store.WithWrite(context.Background(), time.Second, func(*Writer) error {
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("work error = %v", err)
	}
	session, err := OpenWriter(context.Background(), store.Path, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("the write session leaked its lock: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestNilLockUnlocksQuietly(t *testing.T) {
	var lock *Lock
	if err := lock.Unlock(); err != nil {
		t.Fatalf("nil unlock = %v", err)
	}
}

func TestServerIDsListOneFolder(t *testing.T) {
	ctx := context.Background()
	store, writer := newCache(t)
	for _, msg := range []Message{sampleMessage("1", "Inbox"), sampleMessage("2", "Inbox"), sampleMessage("3", "Sent")} {
		if _, err := writer.UpsertMessage(ctx, msg); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	ids, err := store.ServerIDs(ctx, "Inbox")
	if err != nil {
		t.Fatalf("ids: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("ids = %v", ids)
	}
	_ = writer.Close() // the session holds the lock the next lines assert on
	held, err := store.Lock(time.Second)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer func() { _ = held.Unlock() }()
	if _, err := os.Stat(store.Path + ".lock"); err != nil {
		t.Fatalf("lock file must sit next to the cache: %v", err)
	}
}
