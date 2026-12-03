// Package sync keeps the cache close to the server: incremental, then full rebuild.
package sync

import (
	"context"
	"fmt"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mime"
)

// Options is one sync run; the zero value syncs the account's folders incrementally.
type Options struct {
	Folders       []string
	Full          bool      // --resync: ignore the marker
	Since         time.Time // --since: window start for the first pass
	BodyDays      int
	MaxCachedMIME int
	Progress      func(folder string) // called before each folder when non-nil
}

// Result reports what one folder gained, for the per-folder stdout line.
type Result struct {
	Folder  string
	Added   int
	Updated int
	Total   int
}

// fullSyncReporter is implemented by backends whose last Sync ignored the marker.
type fullSyncReporter interface {
	TookFullSync(folder string) bool
}

// Run syncs every configured folder and reports per-folder counts. The caller
// owns store: it holds the cache lock, so Run takes no lock of its own.
func Run(ctx context.Context, store *cache.Writer, backend mailbox.Backend, opts Options) ([]Result, error) {
	results := make([]Result, 0, len(opts.Folders))
	for _, folder := range opts.Folders {
		if opts.Progress != nil {
			opts.Progress(folder)
		}
		result, err := syncFolder(ctx, store, backend, folder, opts)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func syncFolder(ctx context.Context, store *cache.Writer, backend mailbox.Backend,
	folder string, opts Options) (Result, error) {
	state, present, err := store.Folder(ctx, folder)
	if err != nil {
		return Result{}, err
	}
	full, marker := plan(state, present, opts)
	summaries, err := backend.Sync(ctx, folder, marker)
	if err != nil {
		return Result{}, err
	}
	// A backend that ignored the marker started a new epoch: drop the dead ids.
	if tookFullSync(backend, folder) {
		full = true
	}
	after := nextMarker(backend, folder, marker, summaries)
	if err := clearStaleEpoch(ctx, store, state, present, after); err != nil {
		return Result{}, err
	}
	added, updated, seen, err := storeSummaries(ctx, store, folder, summaries)
	if err != nil {
		return Result{}, err
	}
	result := Result{Folder: folder, Added: added, Updated: updated}
	if full {
		if err := dropVanished(ctx, store, folder, seen); err != nil {
			return Result{}, err
		}
	}
	if err := fetchBodies(ctx, store, backend, folder, opts.BodyDays, opts.MaxCachedMIME); err != nil {
		return Result{}, err
	}
	// The marker is written last, so an interrupted pass keeps the old epoch.
	total, err := finish(ctx, store, folder, after)
	if err != nil {
		return Result{}, err
	}
	result.Total = total
	return result, nil
}

// tookFullSync reports whether the backend ignored the marker on this pass.
func tookFullSync(backend mailbox.Backend, folder string) bool {
	reporter, ok := backend.(fullSyncReporter)
	return ok && reporter.TookFullSync(folder)
}

// clearStaleEpoch drops the folder's rows when the server renumbered its mail, so
// content cached under a reused UID cannot be served for the new epoch.
func clearStaleEpoch(ctx context.Context, store *cache.Writer, state cache.FolderState,
	present bool, after mailbox.Marker) error {
	if !present || state.Marker.UIDValidity == after.UIDValidity {
		return nil
	}
	return store.ClearFolder(ctx, state.Name)
}

// plan decides between an incremental pass and a rebuild, and where it starts.
func plan(state cache.FolderState, present bool, opts Options) (bool, mailbox.Marker) {
	full := opts.Full || !present || !state.FullSyncDone
	if full {
		return true, mailbox.Marker{LastSync: opts.Since}
	}
	return false, state.Marker
}

// finish records the reached position and returns the folder's cached total.
func finish(ctx context.Context, store *cache.Writer, folder string, marker mailbox.Marker) (int, error) {
	total, err := store.CountMessages(ctx, folder)
	if err != nil {
		return 0, err
	}
	if err := store.SaveFolder(ctx, cache.FolderState{
		Name:         folder,
		Marker:       marker,
		FullSyncDone: true,
	}); err != nil {
		return 0, err
	}
	return total, nil
}

// storeSummaries writes the headers and counts new versus changed ones.
func storeSummaries(ctx context.Context, store *cache.Writer, folder string,
	summaries []mailbox.Summary) (added, updated int, seen map[string]bool, err error) {
	seen = make(map[string]bool, len(summaries))
	for _, summary := range summaries {
		seen[summary.ServerID] = true
		existing, err := store.Message(ctx, folder, summary.ServerID)
		if err != nil {
			return 0, 0, nil, err
		}
		if _, err := store.UpsertMessage(ctx, cache.Message{
			ServerID:       summary.ServerID,
			Folder:         folder,
			Subject:        summary.Subject,
			Sender:         summary.Sender,
			Recipients:     summary.Recipients,
			Date:           summary.Date,
			IsRead:         summary.IsRead,
			Size:           summary.Size,
			HasAttachments: summary.HasAttachments,
			ConversationID: summary.ConversationID,
			MessageID:      summary.MessageID,
			InReplyTo:      summary.InReplyTo,
		}); err != nil {
			return 0, 0, nil, err
		}
		if existing == nil {
			added++
		} else {
			updated++
		}
	}
	return added, updated, seen, nil
}

// nextMarker prefers what the backend reports and falls back to the newest
// header, so an EWS account still advances without a server clock.
func nextMarker(backend mailbox.Backend, folder string, current mailbox.Marker,
	summaries []mailbox.Summary) mailbox.Marker {
	if reporter, ok := backend.(mailbox.MarkerReporter); ok {
		if marker, ok := reporter.Marker(folder); ok {
			return marker
		}
	}
	marker := current
	for _, summary := range summaries {
		if summary.Date.After(marker.LastSync) {
			marker.LastSync = summary.Date
		}
	}
	return marker
}

func dropVanished(ctx context.Context, store *cache.Writer, folder string, seen map[string]bool) error {
	ids, err := store.ServerIDs(ctx, folder)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !seen[id] {
			if err := store.DeleteMessage(ctx, folder, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// fetchBodies caches the raw message for headers inside the body window; the
// rest are fetched on demand by `read` when the server answers.
func fetchBodies(ctx context.Context, store *cache.Writer, backend mailbox.Backend,
	folder string, bodyDays, maxCachedMIME int) error {
	if bodyDays <= 0 {
		return nil
	}
	cutoff := time.Now().AddDate(0, 0, -bodyDays)
	messages, err := store.List(ctx, cache.ListFilter{Folder: folder, Since: cutoff})
	if err != nil {
		return err
	}
	for _, msg := range messages {
		if msg.MIME != nil || (maxCachedMIME > 0 && msg.Size > maxCachedMIME) {
			continue
		}
		if err := fetchOne(ctx, store, backend, msg); err != nil {
			return err
		}
	}
	return nil
}

func fetchOne(ctx context.Context, store *cache.Writer, backend mailbox.Backend, msg cache.Message) error {
	raw, err := backend.FetchMIME(ctx, msg.Folder, msg.ServerID)
	if err != nil {
		if errs.Code(err) == errs.CodeNotFound {
			return nil // gone from the server; the next full pass drops it
		}
		return fmt.Errorf("fetch body %s: %w", msg.ShortID, err)
	}
	parsed, err := mime.Parse(msg.ServerID, raw)
	if err != nil {
		return nil // a parser that cannot read this message must not stop the sync
	}
	if err := store.SetBody(ctx, msg.Folder, msg.ServerID, parsed.BodyText, parsed.Converted); err != nil {
		return err
	}
	if err := store.SetMIME(ctx, msg.Folder, msg.ServerID, raw); err != nil {
		return err
	}
	for _, file := range parsed.Attachments {
		if err := store.PutAttachment(ctx, cache.Attachment{
			MessageID:   msg.ServerID,
			FileName:    file.FileName,
			ContentType: file.ContentType,
			Size:        file.Size,
		}); err != nil {
			return err
		}
	}
	return nil
}
