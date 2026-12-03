package cli

import (
	"context"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/sync"
)

// requireBackend connects on demand: cache-only answers must not need a password.
func (a *app) requireBackend() (mailbox.Backend, error) {
	if a.backend != nil {
		return a.backend, nil
	}
	backend, err := a.connect()
	if err != nil {
		return nil, err
	}
	a.backend = backend
	return backend, nil
}

// ensureFresh runs the auto-sync decision: fresh cache, skipped, or a sync.
func (a *app) ensureFresh(ctx context.Context) error {
	switch a.syncMode {
	case syncNever:
		a.syncNote = "skipped: sync never"
		return nil
	case syncAuto:
		if !a.stale(ctx) {
			a.syncNote = "done"
			return nil
		}
	}
	if _, err := a.runSync(ctx, sync.Options{}); err != nil {
		if a.syncMode == syncForce {
			return err
		}
		// A busy or unreachable cache must not cost the agent the cached answer.
		switch errs.Code(err) {
		case errs.CodeUnreachable:
			a.syncNote = "skipped: unreachable " + endpoint(a.account)
		case errs.CodeBusy:
			a.syncNote = "skipped: cache busy"
		default:
			return err
		}
		a.warning("%s", a.syncNote)
		return nil
	}
	a.syncNote = "done"
	return nil
}

// stale reports whether the cache is older than sync_interval.
func (a *app) stale(ctx context.Context) bool {
	if a.store == nil {
		return true // no cache yet: the sync is what creates it
	}
	last, err := a.store.LastSync(ctx)
	if err != nil || last.IsZero() {
		return true
	}
	return time.Since(last) > a.account.SyncIntervalDuration()
}

// runSync performs one sync run with the account's own limits. The write session
// is opened here, so the lock covers the whole run.
func (a *app) runSync(ctx context.Context, overrides sync.Options) ([]sync.Result, error) {
	backend, err := a.requireBackend()
	if err != nil {
		return nil, err
	}
	opts := overrides
	if len(opts.Folders) == 0 {
		opts.Folders = a.account.Folders
	}
	if opts.BodyDays == 0 {
		opts.BodyDays = a.account.BodyDays
	}
	if opts.MaxCachedMIME == 0 {
		limit, err := a.account.MaxCachedMIMEBytes()
		if err != nil {
			return nil, errs.Config("account %q: max_cached_mime: %v", a.account.Name, err)
		}
		opts.MaxCachedMIME = limit
	}
	writer, err := cache.OpenWriter(ctx, a.cachePath(), a.account.BusyTimeout())
	if err != nil {
		return nil, err
	}
	defer func() { _ = writer.Close() }()
	if writer.Rebuilt {
		a.note("cache rebuilt (schema change)")
	}
	results, err := sync.Run(ctx, writer, backend, opts)
	if err != nil {
		return nil, err
	}
	// The answer is already stored; a failed reopen must not report the sync as failed.
	if err := a.reopenRead(); err != nil {
		a.note("cache reopen: %v", err)
	}
	return results, nil
}
