package warm

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// retryEvery is the gap between lock attempts while a lease is held elsewhere.
const retryEvery = 50 * time.Millisecond

// Lock is one flock lease on a state file. The kernel releases it when the
// process dies, so a killed jget never leaves a stale lock behind.
type Lock struct {
	f *os.File
}

// Open creates or opens the lock file. The file holds no content.
func Open(path string) (*Lock, error) {
	// The lock is taken before any Save, so the state dir may not exist yet.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, errs.Wrap(errs.Failure, err, "create the engine state directory")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // a path under the resolved state dir
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "open the engine lock")
	}
	return &Lock{f: f}, nil
}

// Shared takes a shared lease, retrying until the context deadline.
func (l *Lock) Shared(ctx context.Context) error {
	return l.acquire(ctx, syscall.LOCK_SH)
}

// Exclusive takes an exclusive lease, retrying until the context deadline.
func (l *Lock) Exclusive(ctx context.Context) error {
	return l.acquire(ctx, syscall.LOCK_EX)
}

// TryExclusive takes an exclusive lease once and reports whether it got it.
func (l *Lock) TryExclusive() (bool, error) {
	err := syscall.Flock(int(l.f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch err {
	case nil:
		return true, nil
	case syscall.EWOULDBLOCK:
		return false, nil
	default:
		return false, errs.Wrap(errs.Failure, err, "lock the engine state")
	}
}

// acquire loops on a non-blocking flock so a canceled context wins over a lease.
func (l *Lock) acquire(ctx context.Context, how int) error {
	for {
		err := syscall.Flock(int(l.f.Fd()), how|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if err != syscall.EWOULDBLOCK {
			return errs.Wrap(errs.Failure, err, "lock the engine state")
		}
		select {
		case <-ctx.Done():
			return errs.Wrap(errs.Failure, ctx.Err(), "wait for the engine lock")
		case <-time.After(retryEvery):
		}
	}
}

// Unlock releases the lease. The file stays open for a later lease.
func (l *Lock) Unlock() error {
	if err := syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN); err != nil {
		return errs.Wrap(errs.Failure, err, "unlock the engine state")
	}
	return nil
}

// Close unlocks and closes the file.
func (l *Lock) Close() error {
	if l.f == nil {
		return nil
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	return l.f.Close()
}
