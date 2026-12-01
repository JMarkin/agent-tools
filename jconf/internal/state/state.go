// Package state owns the per-user data directory and its single-writer lock.
package state

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
)

// EnvDir overrides the data directory.
const EnvDir = "JCONF_STATE_DIR"

// Dir returns the data directory: JCONF_STATE_DIR, else $XDG_DATA_HOME/jconf.
func Dir() string {
	if env := os.Getenv(EnvDir); env != "" {
		return env
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return filepath.Join(".local", "share", "jconf")
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "jconf")
}

// Path joins the data directory and name.
func Path(name string) string { return filepath.Join(Dir(), name) }

// Ensure creates the data directory; only writers call it.
func Ensure() error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return errs.Wrap(errs.Failure, err, "create state dir %s", Dir())
	}
	return nil
}

// Lock is the one-writer guard for a state file.
type Lock struct {
	file *os.File
}

// LockFile takes path.lock exclusively, waiting up to timeout. A dead writer's
// descriptor releases it, so no stale lock survives.
func LockFile(path string, timeout time.Duration) (*Lock, error) {
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- path is our own state file.
	if err != nil {
		return nil, errs.Wrap(errs.Failure, err, "open lock for %s", path)
	}
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = file.Truncate(0)
			_, _ = file.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0)
			return &Lock{file: file}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, errs.Wrap(errs.Failure, err, "lock %s", path)
		}
		if time.Now().After(deadline) {
			pid := holder(file)
			_ = file.Close()
			return nil, errs.New(errs.Busy, "busy: pid %s holds %s.lock", pid, path).
				WithHint("retry later or raise --timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Unlock releases the lock; a nil lock is not an error.
func (l *Lock) Unlock() error {
	if l == nil || l.file == nil {
		return nil
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	return l.file.Close()
}

// holder names the writer an agent waits for; an unreadable file reads as "?".
func holder(file *os.File) string {
	raw := make([]byte, 32)
	n, _ := file.ReadAt(raw, 0)
	pid := strings.TrimSpace(string(raw[:n]))
	if pid == "" {
		return "?"
	}
	return pid
}
