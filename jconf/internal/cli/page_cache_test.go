package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/spf13/cobra"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func getPage(t *testing.T, args ...string) string {
	t.Helper()
	code, out, diag := run(t, append([]string{"page", "get"}, args...)...)
	if code != 0 {
		t.Fatalf("get %v: exit %d %s", args, code, diag)
	}
	return out
}

func TestPageCacheRefresh(t *testing.T) {
	p := largePage(t)
	out := getPage(t, "123")
	wantContains(t, "cold", out, "tags=:miss :truncated")
	for range 10 {
		hit := getPage(t, "123", "--path")
		wantContains(t, "hit", hit, "tags=:hit", "path=")
		wantMissing(t, "path", hit, "Last line")
	}
	calls := p.requests()
	if len(calls) != 11 {
		t.Fatalf("requests %d", len(calls))
	}
	for _, call := range calls[1:] {
		if strings.Contains(call.query.Get("expand"), "body") {
			t.Fatal("body refetched")
		}
	}
	p.version.Store(8)
	wantContains(t, "changed", getPage(t, "123", "--max-bytes", "256"), ":refreshed", ":truncated", "version=8")
	p.version.Store(7)
	wantContains(t, "regression", getPage(t, "123"), "version=8", ":stale :error:upstream")
	before := len(p.requests())
	t.Setenv("JCONF_UNIT_TOKEN", "")
	out = getPage(t, "--space", "DEV", "--title", "Runbook", "--offline", "--max-bytes", "0")
	wantContains(t, "offline", out, "Last line", ":offline", "version=8")
	if len(p.requests()) != before {
		t.Fatal("offline made a request")
	}
}

func TestPageCacheStatuses(t *testing.T) {
	p := largePage(t)
	getPage(t, "123", "--path")
	for _, status := range []int32{401, 403, 404, 409, 429, 500, 503} {
		p.status.Store(status)
		out := getPage(t, "123", "--format", "jsonl", "--max-bytes", "300")
		if !json.Valid([]byte(out)) {
			t.Fatal(out)
		}
		wantContains(t, "fallback", out, ":stale", ":error:"+strconv.Itoa(int(status)), ":truncated")
	}
	for i, args := range [][]string{{"123", "--no-cache"}, {"124"}, {"123", "--offline", "--no-cache"}, {"123", "--path", "-o", "out"}, {"123", "--no-cache", "--path"}, {"123", "--max-bytes", "4"}} {
		code, out, _ := run(t, append([]string{"page", "get"}, args...)...)
		want := 2
		if i < 2 {
			want = 13
		}
		if code != want || out != "" {
			t.Errorf("%v returned %d and %d bytes", args, code, len(out))
		}
	}
	if code, _, _ := run(t, "page", "get", "124", "--offline"); code != 4 {
		t.Fatalf("offline miss %d", code)
	}
}

func TestCachePathsAndBypass(t *testing.T) {
	p := largePage(t)
	file := filepath.Join(t.TempDir(), "out")
	out := getPage(t, "123", "--no-cache", "-o", file)
	wantContains(t, "bypass", out, ":no-cache")
	if _, err := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache")); !os.IsNotExist(err) {
		t.Fatal("bypass created cache")
	}
	getPage(t, "123", "--path")
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache", "unit", "123.md")
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{path, alias} {
		if code, _, _ := run(t, "page", "get", "123", "--no-cache", "-o", dest); code != 2 {
			t.Errorf("alias exit %d", code)
		}
	}
	p.status.Store(http.StatusForbidden)
	wantContains(t, "storage", getPage(t, "123", "--body-format", "storage", "--offline", "--max-bytes", "0"), "<p>Last line</p>")
}

func TestCacheWarnings(t *testing.T) {
	newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", `<p>hi</p><ac:structured-macro ac:name="toc"/><ri:page ri:content-title="Other"/>`)}))
	for _, flag := range []string{"--path", "--offline", "--path"} {
		code, _, diag := run(t, "page", "get", "1", flag)
		if code != 0 {
			t.Fatal(diag)
		}
		wantContains(t, "warning", diag, "conversion dropped: ac:structured-macro, ri:page")
	}
}

func TestPageCacheURLAndLabels(t *testing.T) {
	var changed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		raw := pageFixture("1", "Runbook", storageBody)
		if changed.Load() {
			raw = strings.ReplaceAll(raw, "ops", "fresh")
		}
		writeJSON(w, raw)
	}))
	defer srv.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("JCONF_UNIT_TOKEN", "test")
	writeConfig(t, fmt.Sprintf("[targets.unit]\nurl=%q\n", srv.URL))
	getPage(t, srv.URL+"/pages/1/Runbook")
	changed.Store(true)
	wantContains(t, "labels", getPage(t, srv.URL+"/x/AQ", "--format", "json"), "fresh", ":hit")
	if code, _, _ := run(t, "page", "get", "https://other.example.com/pages/1", "--offline"); code != 2 {
		t.Fatal("foreign URL accepted")
	}
	srv.Close()
	wantContains(t, "disconnected", getPage(t, "1"), ":stale :error:network")
}

func TestPageCacheLaggingFetch(t *testing.T) {
	var n atomic.Int32
	newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
		v := []int{7, 9, 8}[n.Add(1)-1]
		writeJSON(w, answerPage("1", "Runbook", storageBody, v))
	})
	getPage(t, "1")
	wantContains(t, "lagging", getPage(t, "1"), ":stale :error:upstream", "version=7")
}

func TestPageCacheOfflineNotifier(t *testing.T) {
	pageServer(t)
	getPage(t, "1")
	original := notifyUpgrade
	t.Cleanup(func() { notifyUpgrade = original })
	notifyUpgrade = func(*cobra.Command) { t.Fatal("upgrade check called") }
	for _, format := range []string{"json", "jsonl"} {
		out := getPage(t, "1", "--path", "--offline", "--format", format)
		var result struct {
			Tags              []string
			Path, Body, Title string
			Version           int
		}
		if !utf8.ValidString(out) || json.Unmarshal([]byte(out), &result) != nil || strings.Join(result.Tags, " ") != ":offline" || !filepath.IsAbs(result.Path) || result.Title != "Runbook" || result.Body != "" || result.Version != 7 {
			t.Fatal(out)
		}
	}
}

func TestPageCacheTimeout(t *testing.T) {
	if remoteTag(context.DeadlineExceeded) != "timeout" {
		t.Fatal("timeout misclassified")
	}
}

func TestPageCacheLaggingTitleAfterRename(t *testing.T) {
	newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/2") {
			writeJSON(w, answerPage("2", "Original", "<p>other page</p>", 5))
			return
		}
		if r.URL.Query().Get("title") != "" {
			old := answerPage("1", "Original", "<p>obsolete</p>", 7)
			writeJSON(w, listFixture([]string{old}, 0, ""))
			return
		}
		writeJSON(w, answerPage("1", "Renamed", "<p>current</p>", 8))
	})
	getPage(t, "1")
	out := getPage(t, "--space", "DEV", "--title", "Original", "--format", "json")
	var result struct {
		Tags              []string
		Path, Body, Title string
		Version           int
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.Tags, " ") != ":stale :error:upstream" || result.Version != 8 || result.Title != "Renamed" || result.Body != string(body) || !strings.Contains(result.Body, "current") {
		t.Fatal(out)
	}
	getPage(t, "2")
	probed := getPage(t, "--space", "DEV", "--title", "Original", "--format", "json")
	if probed != out {
		t.Fatalf("title probe resolved to the wrong snapshot: %s", probed)
	}
}
