package sync

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/cache"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jmmail/internal/mailbox"
)

type fakeBackend struct {
	data      map[string][]mailbox.Summary
	raw       map[string][]byte
	markers   map[string]mailbox.Marker
	fullSync  map[string]bool
	gotMarker []mailbox.Marker
	fetchErr  error
	syncErr   error
}

func (f *fakeBackend) Folders(context.Context) ([]mailbox.Folder, error) {
	out := make([]mailbox.Folder, 0, len(f.data))
	for name := range f.data {
		out = append(out, mailbox.Folder{Name: name})
	}
	return out, nil
}

func (f *fakeBackend) Sync(_ context.Context, folder string, marker mailbox.Marker) ([]mailbox.Summary, error) {
	f.gotMarker = append(f.gotMarker, marker)
	if f.syncErr != nil {
		return nil, f.syncErr
	}
	return f.data[folder], nil
}

func (f *fakeBackend) FetchMIME(_ context.Context, _, serverID string) ([]byte, error) {
	if f.fetchErr != nil {
		return nil, f.fetchErr
	}
	return f.raw[serverID], nil
}

func (f *fakeBackend) Marker(folder string) (mailbox.Marker, bool) {
	marker, ok := f.markers[folder]
	return marker, ok
}

func (f *fakeBackend) TookFullSync(folder string) bool { return f.fullSync[folder] }

// renumber plays the IMAP layer after a UIDVALIDITY change: the folder keeps
// only the messages in kept and the validity identifier moves to epoch.
func (f *fakeBackend) renumber(folder string, epoch uint32, kept int) {
	f.data[folder] = f.data[folder][:kept]
	f.markers[folder] = mailbox.Marker{UIDValidity: epoch, UIDNext: uint32(kept + 1)}
	f.fullSync[folder] = true
}

// openStore opens one temp cache as a write session, which also serves the reads.
func openStore(t *testing.T) *cache.Writer {
	t.Helper()
	store, err := cache.OpenWriter(t.Context(), filepath.Join(t.TempDir(), "mail.db"), time.Second)
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func summary(id string, date time.Time) mailbox.Summary {
	return mailbox.Summary{
		ServerID: id,
		Subject:  "subject " + id,
		Sender:   "Ivan <ip@example.com>",
		Date:     date,
		Size:     100,
	}
}

func newFake() *fakeBackend {
	now := time.Now()
	return &fakeBackend{
		data: map[string][]mailbox.Summary{
			"Inbox": {summary("1", now.Add(-time.Hour)), summary("2", now.Add(-48*time.Hour))},
		},
		raw:      map[string][]byte{"1": []byte("Subject: s\r\nDate: Mon, 2 Jan 2006 15:04:05 -0700\r\n\r\nbody")},
		markers:  map[string]mailbox.Marker{"Inbox": {UIDValidity: 10, UIDNext: 3}},
		fullSync: map[string]bool{},
	}
}

func TestRunFirstPassCachesHeadersAndRecentBodies(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()

	results, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 30, MaxCachedMIME: 1 << 20})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(results) != 1 || results[0].Added != 2 || results[0].Total != 2 {
		t.Fatalf("results = %+v", results)
	}
	fresh, err := store.Message(ctx, "Inbox", "1")
	if err != nil || fresh == nil {
		t.Fatalf("header missing: %v", err)
	}
	if fresh.BodyText != "body" || fresh.MIME == nil {
		t.Fatalf("body window must cache recent mail: %+v", fresh)
	}
	old, err := store.Message(ctx, "Inbox", "2")
	if err != nil || old == nil {
		t.Fatalf("header missing: %v", err)
	}
	if old.MIME != nil {
		t.Fatal("mail outside the body window must stay header-only")
	}
	state, ok, err := store.Folder(ctx, "Inbox")
	if err != nil || !ok || !state.FullSyncDone {
		t.Fatalf("folder = %+v ok=%v err=%v", state, ok, err)
	}
	if state.Marker.UIDValidity != 10 || state.Marker.UIDNext != 3 {
		t.Fatalf("backend marker not persisted: %+v", state.Marker)
	}
}

func TestRunSecondPassIsIncremental(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	opts := Options{Folders: []string{"Inbox"}, BodyDays: 0}
	if _, err := Run(ctx, store, backend, opts); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	backend.gotMarker = nil
	results, err := Run(ctx, store, backend, opts)
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if len(backend.gotMarker) != 1 || backend.gotMarker[0].UIDValidity != 10 {
		t.Fatalf("incremental pass must reuse the marker: %+v", backend.gotMarker)
	}
	if results[0].Added != 0 || results[0].Updated != 2 {
		t.Fatalf("results = %+v", results[0])
	}
}

func TestRunResyncDropsVanishedMessages(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	opts := Options{Folders: []string{"Inbox"}, BodyDays: 0}
	if _, err := Run(ctx, store, backend, opts); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	backend.data["Inbox"] = backend.data["Inbox"][:1]
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, Full: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	gone, err := store.Message(ctx, "Inbox", "2")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if gone != nil {
		t.Fatalf("message removed on the server survived the resync: %+v", gone)
	}
}

func TestRunDropsVanishedMessagesAfterAValidityChange(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	opts := Options{Folders: []string{"Inbox"}, BodyDays: 0}
	if _, err := Run(ctx, store, backend, opts); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	backend.renumber("Inbox", 20, 1)

	results, err := Run(ctx, store, backend, opts)
	if err != nil {
		t.Fatalf("pass after the validity change: %v", err)
	}
	gone, err := store.Message(ctx, "Inbox", "2")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if gone != nil {
		t.Fatalf("message of the old epoch survived: %+v", gone)
	}
	if results[0].Total != 1 {
		t.Fatalf("total = %d, want the one message the server reports", results[0].Total)
	}
	state, ok, err := store.Folder(ctx, "Inbox")
	if err != nil || !ok {
		t.Fatalf("folder = %+v ok=%v err=%v", state, ok, err)
	}
	if !state.FullSyncDone || state.Marker.UIDValidity != 20 {
		t.Fatalf("marker must carry the new epoch: %+v", state)
	}
}

func TestRunDoesNotAttributeTheOldEpochContentToAReusedUID(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	backend.raw["1"] = multipartRaw("first body", "old.pdf")
	opts := Options{Folders: []string{"Inbox"}, BodyDays: 30, MaxCachedMIME: 1 << 20}
	if _, err := Run(ctx, store, backend, opts); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	if list, err := store.Attachments(ctx, "1"); err != nil || len(list) != 1 {
		t.Fatalf("first epoch attachments = %+v (%v)", list, err)
	}

	// The new epoch reuses UID 1 for a different message with a different attachment.
	backend.data["Inbox"] = []mailbox.Summary{summary("1", time.Now().Add(-time.Hour))}
	backend.raw["1"] = multipartRaw("second body", "new.pdf")
	backend.renumber("Inbox", 20, 1)
	if _, err := Run(ctx, store, backend, opts); err != nil {
		t.Fatalf("pass after the validity change: %v", err)
	}

	msg, err := store.Message(ctx, "Inbox", "1")
	if err != nil || msg == nil {
		t.Fatalf("message missing: %v", err)
	}
	if got := strings.TrimSpace(msg.BodyText); got != "second body" {
		t.Fatalf("body = %q, want the new epoch's body", got)
	}
	list, err := store.Attachments(ctx, "1")
	if err != nil {
		t.Fatalf("attachments: %v", err)
	}
	if len(list) != 1 || list[0].FileName != "new.pdf" {
		t.Fatalf("attachments = %+v, want only new.pdf", list)
	}
}

func multipartRaw(body, fileName string) []byte {
	return []byte("Subject: s\r\nDate: Mon, 2 Jan 2006 15:04:05 -0700\r\n" +
		"Content-Type: multipart/mixed; boundary=\"sep\"\r\n\r\n" +
		"--sep\r\nContent-Type: text/plain\r\n\r\n" + body + "\r\n" +
		"--sep\r\nContent-Type: application/pdf; name=\"" + fileName + "\"\r\n" +
		"Content-Disposition: attachment; filename=\"" + fileName + "\"\r\n\r\nPDF\r\n--sep--\r\n")
}

func TestRunInterruptedValidityChangeKeepsTheOldEpoch(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 0}); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	backend.renumber("Inbox", 20, 1)
	// A body fetch fails after the drop, so the pass never reaches the marker write.
	backend.fetchErr = errors.New("boom")
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 30}); err == nil {
		t.Fatal("expected the interrupted pass to report its failure")
	}
	state, _, err := store.Folder(ctx, "Inbox")
	if err != nil {
		t.Fatalf("folder: %v", err)
	}
	if state.Marker.UIDValidity != 10 {
		t.Fatalf("an interrupted pass must not record the new epoch: %+v", state.Marker)
	}

	backend.fetchErr = nil
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 0}); err != nil {
		t.Fatalf("pass after the interruption: %v", err)
	}
	state, _, err = store.Folder(ctx, "Inbox")
	if err != nil {
		t.Fatalf("folder: %v", err)
	}
	if state.Marker.UIDValidity != 20 || state.Total != 1 {
		t.Fatalf("the next pass must converge on the server: %+v", state)
	}
}

func TestRunBodyWindowIgnoresOversizeMail(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	if _, err := Run(ctx, store, backend, Options{
		Folders: []string{"Inbox"}, BodyDays: 30, MaxCachedMIME: 10,
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	fresh, err := store.Message(ctx, "Inbox", "1")
	if err != nil || fresh == nil {
		t.Fatalf("header missing: %v", err)
	}
	if fresh.MIME != nil {
		t.Fatal("oversize mail must not be cached as MIME")
	}
}

func TestRunToleratesMissingMIME(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	backend.fetchErr = errs.NotFound("message gone")
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 30}); err != nil {
		t.Fatalf("a vanished message must not fail the sync: %v", err)
	}
}

func TestRunReportsServerFailures(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	backend.syncErr = errs.Unreachable("dial: no route")
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}}); err == nil {
		t.Fatal("expected the backend failure to stop the sync")
	}
}

func TestRunSkipsUnparsableMIME(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	backend.raw["1"] = []byte("not a message")
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 30}); err != nil {
		t.Fatalf("an unreadable body must not stop the sync: %v", err)
	}
}

func TestRunReportsBodyFetchFailure(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	backend.fetchErr = errors.New("boom")
	if _, err := Run(ctx, store, backend, Options{Folders: []string{"Inbox"}, BodyDays: 30}); err == nil {
		t.Fatal("expected a body fetch failure to stop the sync")
	}
}

func TestRunEmptyFolderMarksFullSyncDone(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	backend.data["Sent"] = nil
	results, err := Run(ctx, store, backend, Options{Folders: []string{"Sent"}})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if results[0].Total != 0 {
		t.Fatalf("results = %+v", results[0])
	}
	state, ok, err := store.Folder(ctx, "Sent")
	if err != nil || !ok || !state.FullSyncDone {
		t.Fatalf("folder = %+v ok=%v err=%v", state, ok, err)
	}
}

func TestRunKeepsTheWriteSessionExclusive(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	if _, err := Run(ctx, store, newFake(), Options{Folders: []string{"Inbox"}}); err != nil {
		t.Fatalf("run: %v", err)
	}
	started := time.Now()
	_, err := cache.OpenWriter(ctx, store.Path, 150*time.Millisecond)
	if err == nil {
		t.Fatal("a held cache lock must fail the second writer")
	}
	if code := errs.Code(err); code != errs.CodeBusy {
		t.Fatalf("exit code = %d, want %d (%v)", code, errs.CodeBusy, err)
	}
	if err.Error() == "" {
		t.Fatal("busy error must name the holder")
	}
	if elapsed := time.Since(started); elapsed < 100*time.Millisecond {
		t.Fatalf("the lock wait was not honored: %v", elapsed)
	}
}

func TestRunCallsProgressPerFolder(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	backend := newFake()
	var seen []string
	_, err := Run(ctx, store, backend, Options{
		Folders:  []string{"Inbox", "Inbox"},
		BodyDays: 30, MaxCachedMIME: 1 << 20,
		Progress: func(folder string) { seen = append(seen, folder) },
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(seen) != 2 || seen[0] != "Inbox" || seen[1] != "Inbox" {
		t.Fatalf("progress = %v, want Inbox twice", seen)
	}
}

func TestRunProgressNilIsOff(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	if _, err := Run(ctx, store, newFake(), Options{Folders: []string{"Inbox"}}); err != nil {
		t.Fatalf("run: %v", err)
	}
}
