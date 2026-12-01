package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/lockfile"
)

// Lock is the one-writer guard for a cache file.
type Lock struct {
	inner *lockfile.Lock
}

// Lock takes the cache's exclusive lock, waiting up to timeout. A writer that
// dies releases it with its file descriptor, so no stale lock survives.
func (c *Cache) Lock(timeout time.Duration) (*Lock, error) { return lockFile(c.Path, timeout) }

// lockFile is the same guard without a handle, for the write session that needs
// the lock before any database exists.
func lockFile(path string, timeout time.Duration) (*Lock, error) {
	lock, err := lockfile.Acquire(path, timeout)
	if err != nil {
		var busy *lockfile.Busy
		if errors.As(err, &busy) {
			return nil, errs.Busy("cache busy: pid %s", busy.PID)
		}
		return nil, err
	}
	return &Lock{inner: lock}, nil
}

// Unlock releases the cache lock.
func (l *Lock) Unlock() error {
	if l == nil {
		return nil
	}
	return l.inner.Unlock()
}

// WithLock runs write work under the cache lock.
func (c *Cache) WithLock(ctx context.Context, timeout time.Duration, work func(context.Context) error) error {
	lock, err := c.Lock(timeout)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()
	return work(ctx)
}

// ServerIDs lists the cached server ids of a folder, for the full-pass diff.
func (c *Cache) ServerIDs(ctx context.Context, folder string) ([]string, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT id FROM messages WHERE folder = ?`, folder)
	if err != nil {
		return nil, fmt.Errorf("list server ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan server id: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan server ids: %w", err)
	}
	return out, nil
}
