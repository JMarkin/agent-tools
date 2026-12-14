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
	a.log.Debugf("sync policy: %s", a.syncMode)
	switch a.syncMode {
	case syncNever:
		a.syncNote = "skipped: sync never"
		a.log.Debugf("sync: skipped, --sync never")
		return nil
	case syncAuto:
		if !a.stale(ctx) {
			a.syncNote = "done"
			a.log.Debugf("sync: cache is fresh")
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
		a.log.Debugf("sync: no usable marker (%v)", err)
		return true
	}
	age := time.Since(last)
	a.log.Debugf("sync: cache age %s, interval %s", age.Round(time.Second), a.account.SyncIntervalDuration())
	return age > a.account.SyncIntervalDuration()
}

func (a *app) syncOptions(opts sync.Options) (sync.Options, error) {
	if len(opts.Folders) == 0 {
		opts.Folders = a.account.Folders
	}
	if opts.BodyDays == 0 {
		opts.BodyDays = a.account.BodyDays
	}
	if opts.MaxCachedMIME == 0 {
		limit, err := a.account.MaxCachedMIMEBytes()
		if err != nil {
			return sync.Options{}, errs.Config("account %q: max_cached_mime: %v", a.account.Name, err)
		}
		opts.MaxCachedMIME = limit
	}
	return opts, nil
}

// runSync performs one sync run with the account's own limits. The write session
// is opened here, so the lock covers the whole run.
func (a *app) runSync(ctx context.Context, overrides sync.Options) ([]sync.Result, error) {
	backend, err := a.requireBackend()
	if err != nil {
		return nil, err
	}
	opts, err := a.syncOptions(overrides)
	if err != nil {
		return nil, err
	}
	writer, err := cache.OpenWriter(ctx, a.cachePath(), a.account.BusyTimeout())
	if err != nil {
		return nil, err
	}
	defer func() { _ = writer.Close() }()
	if writer.Rebuilt {
		a.note("cache rebuilt (schema change)")
	}
	a.log.Infof("sync: %d folder(s), body_days=%d, max_cached_mime=%d",
		len(opts.Folders), opts.BodyDays, opts.MaxCachedMIME)
	a.log.Debugf("sync: folders=%v full=%t since=%s", opts.Folders, opts.Full, opts.Since.Format(time.RFC3339))
	results, err := sync.Run(ctx, writer, backend, opts)
	if err != nil {
		return nil, err
	}
	for _, result := range results {
		a.log.Debugf("sync %s: +%d ~%d =%d", result.Folder, result.Added, result.Updated, result.Total)
	}
	// The answer is already stored; a failed reopen must not report the sync as failed.
	if err := a.reopenRead(); err != nil {
		a.note("cache reopen: %v", err)
	}
	return results, nil
}
