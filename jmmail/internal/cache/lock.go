package cache

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// Lock is the one-writer guard for a cache file.
type Lock struct {
	file *os.File
}

// Lock takes the cache's exclusive lock, waiting up to timeout. A writer that
// dies releases it with its file descriptor, so no stale lock survives.
func (c *Cache) Lock(timeout time.Duration) (*Lock, error) { return lockFile(c.Path, timeout) }

// lockFile is the same guard without a handle, for the write session that needs
// the lock before any database exists.
func lockFile(path string, timeout time.Duration) (*Lock, error) {
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 — path is our own cache path
	if err != nil {
		return nil, fmt.Errorf("open cache lock: %w", err)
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
			return nil, fmt.Errorf("lock cache: %w", err)
		}
		if time.Now().After(deadline) {
			return nil, errs.Busy("cache busy: pid %s", holderPID(file))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Unlock releases the cache lock.
func (l *Lock) Unlock() error {
	if l == nil || l.file == nil {
		return nil
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	return l.file.Close()
}

// holderPID names the writer an agent is waiting for; unknown reads as "?".
func holderPID(file *os.File) string {
	buf := make([]byte, 16)
	n, err := file.ReadAt(buf, 0)
	if n == 0 && err != nil {
		return "?"
	}
	pid := strings.TrimSpace(string(buf[:n]))
	if pid == "" {
		return "?"
	}
	return pid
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
