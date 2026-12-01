// Package state owns the per-user data directory and its single-writer lock.
package state

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jconf/internal/errs"
	libconfig "git.jmarkin.ru/jmarkin/agent-tools/lib/config"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/lockfile"
)

// EnvDir overrides the data directory.
const EnvDir = "JCONF_STATE_DIR"

// Dir returns the data directory: JCONF_STATE_DIR, else $XDG_DATA_HOME/jconf.
func Dir() string {
	if env := os.Getenv(EnvDir); env != "" {
		return env
	}
	return filepath.Join(libconfig.DataDir(), "jconf")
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
	inner *lockfile.Lock
}

// LockFile takes path.lock exclusively, waiting up to timeout. A dead writer's
// descriptor releases it, so no stale lock survives.
func LockFile(path string, timeout time.Duration) (*Lock, error) {
	lock, err := lockfile.Acquire(path, timeout)
	if err != nil {
		var busy *lockfile.Busy
		if errors.As(err, &busy) {
			return nil, errs.New(errs.Busy, "busy: pid %s holds %s.lock", busy.PID, path).
				WithHint("retry later or raise --timeout")
		}
		return nil, err
	}
	return &Lock{inner: lock}, nil
}

// Unlock releases the lock; a nil lock is not an error.
func (l *Lock) Unlock() error {
	if l == nil {
		return nil
	}
	return l.inner.Unlock()
}
