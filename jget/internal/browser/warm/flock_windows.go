//go:build windows

package warm

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

const (
	lockShared    = 0
	lockExclusive = windows.LOCKFILE_EXCLUSIVE_LOCK
)

// flock takes the lease on byte 0 of f without waiting.
func flock(f *os.File, how int) error {
	return windows.LockFileEx(windows.Handle(f.Fd()),
		uint32(how)|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
}

// funlock releases the lease on byte 0 of f.
func funlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}

// lockBusy reports that another process holds the lease.
func lockBusy(err error) bool {
	return errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
