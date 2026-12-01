package cli

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// cacheable serves the page with a long max-age so repeats stay fresh.
func cacheable(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=3600")
		fmt.Fprint(w, body)
	}
}

func TestCacheStatsAndList(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()

	if code, _, errOut := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("fetch exit = %d, stderr = %s", code, errOut)
	}
	code, out, errOut := runAgain(t, "cache", "stats")
	if code != int(errs.OK) {
		t.Fatalf("stats exit = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{"| Entries |", "| 1 | 1 |"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stats misses %q:\n%s", want, out)
		}
	}

	code, out, _ = runAgain(t, "cache", "list")
	if code != int(errs.OK) {
		t.Fatalf("list exit = %d", code)
	}
	if !strings.Contains(out, srv.URL) {
		t.Fatalf("list misses the URL:\n%s", out)
	}

	code, out, _ = runAgain(t, "cache", "show", srv.URL)
	if code != int(errs.OK) {
		t.Fatalf("show exit = %d", code)
	}
	if !strings.Contains(out, "| Version |") || !strings.Contains(out, "static") {
		t.Fatalf("show output:\n%s", out)
	}
}

func TestCacheStatsJSON(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("fetch exit = %d", code)
	}
	code, out, _ := runAgain(t, "cache", "stats", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("stats exit = %d", code)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if payload["entries"] != float64(1) {
		t.Fatalf("payload = %v", payload)
	}
}

func TestCacheForgetNeedsConfirmation(t *testing.T) {
	inTempHome(t)
	first := httptest.NewServer(cacheable(pageHTML))
	defer first.Close()
	second := httptest.NewServer(cacheable(strings.Replace(pageHTML, "Garden tools", "Kitchen tools", 1)))
	defer second.Close()
	if code, _, _ := runAgain(t, "fetch", first.URL); code != int(errs.OK) {
		t.Fatalf("fetch exit = %d", code)
	}
	if code, _, _ := runAgain(t, "fetch", second.URL); code != int(errs.OK) {
		t.Fatalf("fetch exit = %d", code)
	}
	code, _, errOut := runAgain(t, "cache", "forget", "--all")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "without --yes") {
		t.Fatalf("stderr = %q", errOut)
	}
	code, out, _ := runAgain(t, "cache", "forget", "--all", "--yes")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "removed 2 entries") {
		t.Fatalf("output = %q", out)
	}
	code, out, _ = runAgain(t, "cache", "stats")
	if code != int(errs.OK) || !strings.Contains(out, "| 0 | 0 |") {
		t.Fatalf("stats after forget: %q", out)
	}
}

func TestCacheForgetOneURL(t *testing.T) {
	inTempHome(t)
	first := httptest.NewServer(cacheable(pageHTML))
	defer first.Close()
	second := httptest.NewServer(cacheable(strings.Replace(pageHTML, "Garden tools", "Kitchen tools", 1)))
	defer second.Close()
	runAgain(t, "fetch", first.URL)
	runAgain(t, "fetch", second.URL)

	code, out, _ := runAgain(t, "cache", "forget", first.URL)
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "removed 1 entries") {
		t.Fatalf("output = %q", out)
	}
	code, out, _ = runAgain(t, "cache", "list")
	if code != int(errs.OK) {
		t.Fatalf("list exit = %d", code)
	}
	if strings.Contains(out, first.URL) || !strings.Contains(out, second.URL) {
		t.Fatalf("wrong entry removed:\n%s", out)
	}
}

func TestCacheForgetRequiresATarget(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "cache", "forget")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "needs a URL or --all") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestFetchOfflineMissExitsCacheMiss(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()
	code, _, errOut := runAgain(t, "fetch", srv.URL, "--offline")
	if code != int(errs.CacheMiss) {
		t.Fatalf("exit = %d, want 11, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "no usable stored version of "+srv.URL) {
		t.Fatalf("stderr = %q, want the miss message for %s", errOut, srv.URL)
	}
	if !strings.Contains(errOut, "drop --offline") {
		t.Fatalf("stderr = %q, want the drop-offline hint", errOut)
	}
	if strings.Contains(errOut, "--max-stale") {
		t.Fatalf("a never-fetched URL was refused over the window: %q", errOut)
	}
}

func TestFetchOfflineDistinguishesStaleFromMiss(t *testing.T) {
	inTempHome(t)
	hits := &atomic.Int32{}
	srv := httptest.NewServer(revalidating(hits))
	defer srv.Close()
	if code, _, errOut := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("fetch exit = %d, stderr = %s", code, errOut)
	}
	code, _, errOut := runAgain(t, "fetch", srv.URL, "--offline")
	if code != int(errs.CacheMiss) {
		t.Fatalf("exit = %d, want 11, stderr = %s", code, errOut)
	}
	for _, want := range []string{"stored version of " + srv.URL, "older than --max-stale", "JGET_MAX_STALE"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr = %q, want %q", errOut, want)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("offline touched the network: hits = %d", hits.Load())
	}

	code, _, errOut = runAgain(t, "fetch", srv.URL+"/never-fetched", "--offline")
	if code != int(errs.CacheMiss) {
		t.Fatalf("exit = %d, want 11, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "no usable stored version of") || !strings.Contains(errOut, "drop --offline") {
		t.Fatalf("stderr = %q, want the unchanged miss message", errOut)
	}
	if strings.Contains(errOut, "--max-stale") {
		t.Fatalf("the miss message names the window: %q", errOut)
	}
}

func TestFetchOfflineHit(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("first fetch failed")
	}
	code, out, errOut := runAgain(t, "fetch", srv.URL, "--offline", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, `"cache": "offline"`) {
		t.Fatalf("envelope = %s", out)
	}
}

func TestFetchNoCacheReportsBypass(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()
	code, out, _ := runAgain(t, "fetch", srv.URL, "--no-cache", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, `"cache": "bypass"`) {
		t.Fatalf("envelope = %s", out)
	}
}

// revalidating serves the page with GitHub's always-revalidate header.
func revalidating(hits *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=0, private, must-revalidate")
		fmt.Fprint(w, pageHTML)
	}
}

func TestFetchMaxStaleServesFromDisk(t *testing.T) {
	inTempHome(t)
	hits := &atomic.Int32{}
	srv := httptest.NewServer(revalidating(hits))
	defer srv.Close()
	if code, _, errOut := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("first fetch exit = %d, stderr = %s", code, errOut)
	}
	code, out, errOut := runAgain(t, "fetch", srv.URL, "--max-stale=1h", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hits = %d, want 1", hits.Load())
	}
	if !strings.Contains(out, `"cache": "stale"`) || !strings.Contains(out, "Garden tools") {
		t.Fatalf("envelope = %s", out)
	}
}

func TestFetchMaxStaleOutsideWindowRevalidates(t *testing.T) {
	inTempHome(t)
	hits := &atomic.Int32{}
	srv := httptest.NewServer(revalidating(hits))
	defer srv.Close()
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("first fetch failed")
	}
	code, out, errOut := runAgain(t, "fetch", srv.URL, "--max-stale=1ns", "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if hits.Load() != 2 {
		t.Fatalf("server hits = %d, want 2", hits.Load())
	}
	if !strings.Contains(out, `"cache": "revalidated"`) {
		t.Fatalf("envelope = %s", out)
	}
}

func TestFetchMaxStaleOfflineWindow(t *testing.T) {
	inTempHome(t)
	hits := &atomic.Int32{}
	srv := httptest.NewServer(revalidating(hits))
	defer srv.Close()
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("first fetch failed")
	}
	if code, _, errOut := runAgain(t, "fetch", srv.URL, "--offline", "--max-stale=1h"); code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	code, _, errOut := runAgain(t, "fetch", srv.URL, "--offline", "--max-stale=1ns")
	if code != int(errs.CacheMiss) {
		t.Fatalf("exit = %d, want 11, stderr = %s", code, errOut)
	}
	if hits.Load() != 1 {
		t.Fatalf("offline touched the network: hits = %d", hits.Load())
	}
}

func TestFetchMaxStaleRejectsBadValue(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "fetch", "https://example.com/", "--max-stale", "nope")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "max-stale") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestFetchDiff(t *testing.T) {
	inTempHome(t)
	body := pageHTML
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "max-age=0")
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("first fetch failed")
	}
	body = strings.Replace(pageHTML, "A spade, a fork", "A spade, a fork, and a rake", 1)
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("second fetch failed")
	}
	code, out, errOut := runAgain(t, "fetch", srv.URL, "--diff")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "--- previous") || !strings.Contains(out, "+") {
		t.Fatalf("diff output:\n%s", out)
	}
}

func TestFetchAt(t *testing.T) {
	inTempHome(t)
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()
	if code, _, _ := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("fetch failed")
	}
	code, out, errOut := runAgain(t, "fetch", srv.URL, "--at", "2026-11-14T21:38:00Z")
	if code != int(errs.OK) {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "Garden tools") {
		t.Fatalf("output = %q", out)
	}
}

func TestFetchAtRejectsBadTime(t *testing.T) {
	inTempHome(t)
	code, _, errOut := runAgain(t, "fetch", "https://example.com/", "--at", "yesterday")
	if code != int(errs.Usage) {
		t.Fatalf("exit = %d, want usage", code)
	}
	if !strings.Contains(errOut, "--at") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// runAgain executes the tree against the home the test already prepared.
func runAgain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut strings.Builder
	code = Main(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestArchiveRawOffSkipsRawBodies(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_ARCHIVE_RAW", "0")
	srv := httptest.NewServer(cacheable(pageHTML))
	defer srv.Close()

	if code, _, errOut := runAgain(t, "fetch", srv.URL); code != int(errs.OK) {
		t.Fatalf("fetch exit = %d, stderr = %s", code, errOut)
	}
	code, out, errOut := runAgain(t, "cache", "show", srv.URL, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("show exit = %d, stderr = %s", code, errOut)
	}
	if strings.Contains(out, `"has_raw_body": true`) {
		t.Fatalf("JGET_ARCHIVE_RAW=0 still stored a raw body:\n%s", out)
	}
}

// storeVersion appends one version of rawURL under credFP and returns it.
func storeVersion(t *testing.T, rawURL, credFP, body string, at time.Time) archive.Version {
	t.Helper()
	store := archive.New(os.Getenv("JGET_ARCHIVE_DIR"))
	entry, err := archive.Derive(store.Root, rawURL, credFP)
	if err != nil {
		t.Fatalf("derive %s: %v", rawURL, err)
	}
	creds := credFP
	if creds == "" {
		creds = "anon"
	}
	version, err := store.Append(entry, archive.Fetch{
		Meta: archive.Meta{
			Schema: 1, URL: entry.URL, FinalURL: entry.URL,
			FetchedAt: at, ValidatedAt: at, Status: 200,
			ContentType: "text/html", ResolvedMode: "static", Classification: "article",
			Credentials: creds, Freshness: archive.Freshness{CacheControl: "max-age=0"},
			MarkdownBytes: len(body), Tokens: len(strings.Fields(body)),
		},
		Markdown: []byte(body),
	})
	if err != nil {
		t.Fatalf("append %s: %v", rawURL, err)
	}
	return version
}

// treeStamp records path and mtime of everything below root, sorted.
func treeStamp(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, fmt.Sprintf("%s %d", path, info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	sort.Strings(out)
	return out
}

func TestCacheShowSeesCredentialedEntry(t *testing.T) {
	inTempHome(t)
	dir := t.TempDir()
	t.Setenv("JGET_ARCHIVE_DIR", dir)
	hits := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		cacheable(pageHTML)(w, r)
	}))
	defer srv.Close()
	url := srv.URL + "/"
	anon := storeVersion(t, url, "", "anon body", time.Now().Add(-2*time.Hour))
	cookie := storeVersion(t, url, "fp-cookie-set", "cookie body", time.Now().Add(-time.Hour))

	before := treeStamp(t, dir)
	code, out, errOut := runAgain(t, "cache", "show", url)
	if code != int(errs.OK) {
		t.Fatalf("show exit = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{anon.Name, cookie.Name, "| Credentials |", "fp-cookie-set"} {
		if !strings.Contains(out, want) {
			t.Fatalf("show misses %q:\n%s", want, out)
		}
	}
	if strings.Index(out, anon.Name) > strings.Index(out, cookie.Name) {
		t.Fatalf("versions are not oldest first:\n%s", out)
	}
	if after := treeStamp(t, dir); !slices.Equal(before, after) {
		t.Fatalf("cache show wrote to the archive:\nbefore %v\nafter  %v", before, after)
	}

	code, out, errOut = runAgain(t, "fetch", url, "--format=json")
	if code != int(errs.OK) {
		t.Fatalf("fetch exit = %d, stderr = %s", code, errOut)
	}
	if strings.Contains(out, "cookie body") {
		t.Fatalf("fetch served a version stored under another credential set:\n%s", out)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hits = %d, want 1", hits.Load())
	}
}

func TestCacheShowMissExitsCacheMiss(t *testing.T) {
	inTempHome(t)
	t.Setenv("JGET_ARCHIVE_DIR", t.TempDir())
	code, _, errOut := runAgain(t, "cache", "show", "https://example.com/never-fetched")
	if code != int(errs.CacheMiss) {
		t.Fatalf("exit = %d, want 11, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "nothing stored for") {
		t.Fatalf("stderr = %q", errOut)
	}
}
