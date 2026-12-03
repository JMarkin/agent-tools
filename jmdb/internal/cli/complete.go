package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/driver"
	"git.jmarkin.ru/jmarkin/agent-tools/jmdb/internal/store"
	"git.jmarkin.ru/jmarkin/agent-tools/lib/cobrahelp"
)

const (
	// tableTTL keeps a cached table list fresh; schema changes rarely.
	tableTTL = time.Hour
	// tableFetchTimeout caps one live listing so a slow server cannot freeze the shell.
	tableFetchTimeout = 2 * time.Second
)

// tableCacheEntry is one alias's table list as stored in tables.json.
type tableCacheEntry struct {
	URLDigest string    `json:"url_sha256"`
	Tables    []string  `json:"tables"`
	FetchedAt time.Time `json:"fetched_at"`
}

// listTables is the seam tests replace to avoid a real dial.
var listTables = openTables

// completeUse offers the saved connection aliases.
func completeUse(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobrahelp.NoFileComp
	}
	conns, err := store.List()
	if err != nil {
		return nil, cobrahelp.NoFileComp
	}
	aliases := make([]string, 0, len(conns))
	for alias := range conns {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	return aliases, cobrahelp.NoFileComp
}

// completeTables offers table names for a command's first positional argument.
func completeTables(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobrahelp.NoFileComp
	}
	return tableNames(), cobrahelp.NoFileComp
}

// completeFormat offers the output formats newQueryCmd accepts.
func completeFormat(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return []string{"csv", "tsv", "json", "jsonl"}, cobrahelp.NoFileComp
}

// completeNoFiles stops Tab from listing files for arguments that are never paths.
func completeNoFiles(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return nil, cobrahelp.NoFileComp
}

// tableNames serves a fresh cache entry, else a bounded live fetch, else stale names.
// Unlike active it never prompts or bootstraps: completion stays silent on a missing store.
func tableNames() []string {
	info, ok, err := store.Active()
	if err != nil || !ok {
		return nil
	}
	entries := readTableCache()
	cached := entries[info.Alias]
	// presence is the fetch timestamp: an empty list is still a real answer worth caching.
	present := !cached.FetchedAt.IsZero() && cached.URLDigest == urlDigest(info.URL)
	if present && time.Since(cached.FetchedAt) < tableTTL {
		return cached.Tables
	}
	tables, err := fetchTables(info.URL, info.ReadOnly)
	if err != nil {
		if present {
			return cached.Tables
		}
		return nil
	}
	saveTables(entries, info.Alias, info.URL, tables)
	return tables
}

// urlDigest keeps passwords out of the cache file while still detecting a changed URL.
func urlDigest(url string) string {
	sum := sha256.Sum256([]byte(store.Redact(url)))
	return hex.EncodeToString(sum[:])
}

// fetchTables lists tables under a hard deadline; the buffered channel lets the worker
// finish after a timeout instead of blocking on a receiver that is gone.
func fetchTables(url string, readOnly bool) ([]string, error) {
	type result struct {
		tables []string
		err    error
	}
	done := make(chan result, 1)
	lister := listTables // read once here so the worker never touches the seam variable
	go func() {
		tables, err := lister(url, readOnly)
		done <- result{tables: tables, err: err}
	}()
	select {
	case res := <-done:
		return res.tables, res.err
	case <-time.After(tableFetchTimeout):
		return nil, errors.New("table listing timed out")
	}
}

func openTables(url string, readOnly bool) ([]string, error) {
	d, err := driver.Open(url, driver.Options{ReadOnly: readOnly})
	if err != nil {
		return nil, err
	}
	tables, err := d.Tables()
	if closeErr := d.Close(); closeErr != nil && err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	return tables, nil
}

// readTableCache returns the cache; a missing, unreadable or corrupt file is just no cache.
func readTableCache() map[string]tableCacheEntry {
	entries := map[string]tableCacheEntry{}
	path := tableCachePath()
	if path == "" {
		return entries
	}
	raw, err := os.ReadFile(path) //nolint:gosec // path is our fixed name under the OS cache dir
	if err != nil {
		return entries
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return map[string]tableCacheEntry{}
	}
	return entries
}

// tableCachePath is the seam tests point at a temp file: on darwin the OS cache dir ignores XDG_CACHE_HOME.
var tableCachePath = defaultTableCachePath

// defaultTableCachePath is the per-user cache file; "" means the OS gave us no cache directory.
func defaultTableCachePath() string {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cacheDir, "jmdb", "tables.json")
}

// saveTables stores the new list; a lost write only costs the next completion a fetch.
func saveTables(entries map[string]tableCacheEntry, alias, url string, tables []string) {
	path := tableCachePath()
	if path == "" {
		return
	}
	entries[alias] = tableCacheEntry{URLDigest: urlDigest(url), Tables: tables, FetchedAt: time.Now().UTC()}
	writeTableCache(path, entries)
}

// writeTableCache renames over the old file so a parallel completion never reads half.
func writeTableCache(path string, entries map[string]tableCacheEntry) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // cache dir, matches the XDG default
		return
	}
	tmp, err := os.CreateTemp(dir, "tables-*.json")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename; catches the error paths
	if err := json.NewEncoder(tmp).Encode(entries); err != nil {
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return
	}
}
