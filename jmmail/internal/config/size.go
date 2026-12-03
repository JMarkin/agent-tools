package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
)

// SyncIntervalDuration is how stale a cache may get before an auto-sync runs.
func (a *Account) SyncIntervalDuration() time.Duration {
	return a.duration(a.SyncInterval, DefaultSyncInterval)
}

// BusyTimeout is how long a command waits for the cache write lock.
func (a *Account) BusyTimeout() time.Duration {
	return a.duration(a.CacheBusyTimeout, DefaultBusyTimeout)
}

func (a *Account) duration(raw, fallback string) time.Duration {
	value, err := time.ParseDuration(raw)
	if err != nil {
		value, err = time.ParseDuration(fallback)
		if err != nil {
			return 0
		}
	}
	return value
}

// MaxCachedMIMEBytes is the raw-message size limit; 0 means "no limit".
func (a *Account) MaxCachedMIMEBytes() (int, error) {
	size, err := ParseSize(a.MaxCachedMIME)
	if err != nil {
		return 0, err
	}
	return int(size), nil
}

// validateSize refuses a limit the parser cannot read, so a failure never
// reaches the cache as the zero that means "no limit".
func (a *Account) validateSize() error {
	size, err := a.MaxCachedMIMEBytes()
	if err != nil {
		return errs.Config("account %q: max_cached_mime: %v", a.Name, err)
	}
	if size < 0 {
		return errs.Config("account %q: max_cached_mime %q must not be negative", a.Name, a.MaxCachedMIME)
	}
	return nil
}

// ParseSize reads "1MiB", "500KiB" or a plain byte count.
func ParseSize(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, errs.Config("empty size")
	}
	units := []struct {
		suffix string
		factor int64
	}{
		{"kib", 1 << 10}, {"mib", 1 << 20}, {"gib", 1 << 30},
		{"kb", 1000}, {"mb", 1000 * 1000}, {"gb", 1000 * 1000 * 1000},
		{"b", 1},
	}
	lower := strings.ToLower(trimmed)
	for _, unit := range units {
		if !strings.HasSuffix(lower, unit.suffix) {
			continue
		}
		number := strings.TrimSpace(lower[:len(lower)-len(unit.suffix)])
		value, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return 0, errs.Config("size %q: %v", raw, err)
		}
		return int64(value * float64(unit.factor)), nil
	}
	value, err := strconv.ParseInt(lower, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("size %q: %w", raw, err)
	}
	return value, nil
}
