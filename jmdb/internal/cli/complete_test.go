package cli

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
)

// isolateCompletionTest gives the test its own store and cache directories.
func isolateCompletionTest(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("JMDB_URL", "")
	// The seam beats XDG_CACHE_HOME: darwin's cache dir ignores it and sandbox HOME is read-only.
	dir := t.TempDir()
	tableCachePath = func() string { return filepath.Join(dir, "tables.json") }
	t.Cleanup(func() { tableCachePath = defaultTableCachePath })
	if err := os.Mkdir(".jmdb", 0o755); err != nil {
		t.Fatalf("mkdir .jmdb: %v", err)
	}
}

// stubListTables replaces the live lister and counts calls, so a test proves a dial did or did not happen.
func stubListTables(t *testing.T, fn func(url string) ([]string, error)) *atomic.Int64 {
	t.Helper()
	var calls atomic.Int64
	listTables = func(url string, _ bool) ([]string, error) {
		calls.Add(1)
		return fn(url)
	}
	t.Cleanup(func() { listTables = openTables })
	return &calls
}

// seedTableCache writes one alias's entry so a test starts from a known cache state.
func seedTableCache(t *testing.T, alias, url string, tables []string, age time.Duration) {
	t.Helper()
	entries := map[string]tableCacheEntry{
		alias: {URLDigest: urlDigest(url), Tables: tables, FetchedAt: time.Now().UTC().Add(-age)},
	}
	writeTableCache(tableCachePath(), entries)
}

func TestCompleteUseListsAliases(t *testing.T) {
	isolateCompletionTest(t)
	if err := store.Save("alpha", "sqlite://a.db", "sqlite"); err != nil {
		t.Fatalf("save alpha: %v", err)
	}
	if err := store.Save("beta", "sqlite://b.db", "sqlite"); err != nil {
		t.Fatalf("save beta: %v", err)
	}

	got, directive := completeUse(nil, nil, "")
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive = %v, want NoFileComp", directive)
	}
	if len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Errorf("completions = %v, want [alpha beta]", got)
	}
}

func TestCompleteTablesFreshCacheSkipsDatabase(t *testing.T) {
	isolateCompletionTest(t)
	const url = "postgres://127.0.0.1:1/none"
	if err := store.Save("remote", url, "postgres"); err != nil {
		t.Fatalf("save remote: %v", err)
	}
	seedTableCache(t, "remote", url, []string{"orders", "users"}, 0)
	calls := stubListTables(t, func(string) ([]string, error) {
		t.Error("cache hit dialed the database")
		return nil, nil
	})

	got := tableNames()
	if n := calls.Load(); n != 0 {
		t.Errorf("live lister calls = %d, want 0", n)
	}
	if len(got) != 2 || got[0] != "orders" || got[1] != "users" {
		t.Errorf("tables = %v, want the cached [orders users]", got)
	}
}

func TestCompleteTablesStaleCacheFallsBack(t *testing.T) {
	isolateCompletionTest(t)
	const url = "postgres://127.0.0.1:1/none"
	if err := store.Save("remote", url, "postgres"); err != nil {
		t.Fatalf("save remote: %v", err)
	}
	seedTableCache(t, "remote", url, []string{"stale_table"}, 2*tableTTL)
	stubListTables(t, func(string) ([]string, error) {
		return nil, errors.New("unreachable")
	})

	got := tableNames()
	if len(got) != 1 || got[0] != "stale_table" {
		t.Errorf("tables = %v, want the stale [stale_table]", got)
	}
}

func TestCompleteTablesCachesEmptySchema(t *testing.T) {
	isolateCompletionTest(t)
	const url = "sqlite://empty.db"
	if err := store.Save("empty", url, "sqlite"); err != nil {
		t.Fatalf("save empty: %v", err)
	}
	calls := stubListTables(t, func(string) ([]string, error) { return nil, nil })

	if got := tableNames(); len(got) != 0 {
		t.Errorf("tables = %v, want none", got)
	}
	if got := tableNames(); len(got) != 0 {
		t.Errorf("tables = %v, want none", got)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("live lister calls = %d, want 1: an empty schema must be cached", n)
	}
}

func TestCompleteTablesDeadlineReturnsStale(t *testing.T) {
	isolateCompletionTest(t)
	const url = "postgres://127.0.0.1:1/none"
	if err := store.Save("slow", url, "postgres"); err != nil {
		t.Fatalf("save slow: %v", err)
	}
	seedTableCache(t, "slow", url, []string{"stale_table"}, 2*tableTTL)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	stubListTables(t, func(string) ([]string, error) {
		<-release
		return []string{"dialed_table"}, nil
	})

	start := time.Now()
	got := tableNames()
	elapsed := time.Since(start)
	if len(got) != 1 || got[0] != "stale_table" {
		t.Errorf("tables = %v, want the stale [stale_table]", got)
	}
	if elapsed > 2500*time.Millisecond {
		t.Errorf("timed out after %v, want about %v", elapsed, tableFetchTimeout)
	}
}

func TestCompleteTablesURLCacheInvalidated(t *testing.T) {
	isolateCompletionTest(t)
	const (
		oldURL = "sqlite://old.db"
		newURL = "sqlite://new.db"
	)
	if err := store.Save("a", newURL, "sqlite"); err != nil {
		t.Fatalf("save a: %v", err)
	}
	seedTableCache(t, "a", oldURL, []string{"old_table"}, 0)
	calls := stubListTables(t, func(string) ([]string, error) { return nil, nil })

	got := tableNames()
	for _, name := range got {
		if name == "old_table" {
			t.Errorf("tables = %v, want no tables from the previous URL", got)
		}
	}
	if calls.Load() == 0 {
		t.Error("live lister calls = 0, want a dial after the URL changed")
	}
}

func TestCompleteTablesCorruptCacheIgnored(t *testing.T) {
	isolateCompletionTest(t)
	if err := store.Save("remote", "sqlite://r.db", "sqlite"); err != nil {
		t.Fatalf("save remote: %v", err)
	}
	path := tableCachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir cache dir: %v", err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	stubListTables(t, func(string) ([]string, error) { return nil, errors.New("unreachable") })

	if got := tableNames(); len(got) != 0 {
		t.Errorf("tables = %v, want none", got)
	}
}

// TestCompleteTablesForwardsReadOnly proves the lister opens the connection the way the
// alias is configured: a protected connection must not be probed writable.
func TestCompleteTablesForwardsReadOnly(t *testing.T) {
	isolateCompletionTest(t)
	const url = "postgres://127.0.0.1:1/prod"
	if err := store.SaveReadOnly("prod", url, "postgres", true); err != nil {
		t.Fatalf("save prod: %v", err)
	}
	var got bool
	listTables = func(_ string, readOnly bool) ([]string, error) {
		got = readOnly
		return []string{"orders"}, nil
	}
	t.Cleanup(func() { listTables = openTables })

	if tables := tableNames(); len(tables) != 1 {
		t.Errorf("tables = %v, want [orders]", tables)
	}
	if !got {
		t.Error("lister got readOnly = false, want true for a read-only alias")
	}
}

func TestTableCacheRoundTrip(t *testing.T) {
	isolateCompletionTest(t)
	want := tableCacheEntry{
		URLDigest: urlDigest("sqlite://shop.db"),
		Tables:    []string{"orders", "users"},
		FetchedAt: time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC),
	}
	writeTableCache(tableCachePath(), map[string]tableCacheEntry{"shop": want})

	entry, ok := readTableCache()["shop"]
	if !ok {
		t.Fatalf("cache has no shop entry")
	}
	if entry.URLDigest != want.URLDigest || len(entry.Tables) != 2 || entry.Tables[1] != "users" {
		t.Errorf("entry = %+v, want %+v", entry, want)
	}
	if !entry.FetchedAt.Equal(want.FetchedAt) {
		t.Errorf("fetched_at = %v, want %v", entry.FetchedAt, want.FetchedAt)
	}
}

func TestCompleteFormatListsFourFormats(t *testing.T) {
	got, directive := completeFormat(nil, nil, "")
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive = %v, want NoFileComp", directive)
	}
	want := []string{"csv", "tsv", "json", "jsonl"}
	if len(got) != len(want) {
		t.Fatalf("formats = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("formats = %v, want %v", got, want)
			break
		}
	}
}
