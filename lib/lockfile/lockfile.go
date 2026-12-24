// Package lockfile is the single-writer guard the tools share: an exclusive
// flock on <path>.lock, a bounded wait for the holder, and the holder's pid
// recorded in the file so a waiting writer can name it.
package lockfile

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// pollInterval is how often a waiting writer retries the flock.
const pollInterval = 100 * time.Millisecond

// Lock is a held lock. The descriptor carries it, so a writer that dies
// releases the lock with it and no stale lock survives.
type Lock struct{ file *os.File }

// Acquire takes path.lock exclusively, waiting up to timeout. A held lock
// returns *Busy, any other failure a wrapped error; the caller renders both in
// its own words.
func Acquire(path string, timeout time.Duration) (*Lock, error) {
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- the caller's own data path
	if err != nil {
		return nil, fmt.Errorf("lockfile: open %s.lock: %w", path, err)
	}
	return AcquireFile(file, path, timeout)
}

// AcquireFile takes ownership so callers can open and validate the lock under a confined root.
func AcquireFile(file *os.File, path string, timeout time.Duration) (*Lock, error) {
	deadline := time.Now().Add(timeout)
	for {
		flockErr := lockExclusive(file)
		if flockErr == nil {
			_ = file.Truncate(0)
			_, _ = file.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0)
			return &Lock{file: file}, nil
		}
		if !lockBusy(flockErr) {
			_ = file.Close()
			return nil, fmt.Errorf("lockfile: lock %s: %w", path, flockErr)
		}
		if time.Now().After(deadline) {
			busy := &Busy{Path: path, PID: holderPID(file)}
			_ = file.Close()
			return nil, busy
		}
		time.Sleep(pollInterval)
	}
}

// Unlock releases the lock; a nil lock is not an error.
func (l *Lock) Unlock() error {
	if l == nil || l.file == nil {
		return nil
	}
	_ = unlock(l.file)
	return l.file.Close()
}

// Busy reports a lock another process holds. Callers map it to their own error
// type, so its text is a fallback, not an agent-facing message.
type Busy struct{ Path, PID string }

// Error names the lock and its holder.
func (b *Busy) Error() string {
	return "lockfile: " + b.Path + " held by pid " + b.PID
}

// holderPID names the writer an agent waits for; an unreadable file reads as "?".
func holderPID(file *os.File) string {
	raw := make([]byte, 32)
	n, _ := file.ReadAt(raw, 0)
	pid := strings.TrimSpace(string(raw[:n]))
	if pid == "" {
		return "?"
	}
	return pid
}
