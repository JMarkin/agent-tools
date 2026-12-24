package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func patchForms() map[string][]string {
	return map[string][]string{
		"lines":   {"--lines", "3", "--body", "replacement"},
		"literal": {"--old-text", "old", "--new-text", "replacement"},
	}
}

func TestPagePatchOrigin(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{"XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, t.TempDir())
	}
	t.Setenv("JCONF_UNIT_TOKEN", "fixture")
	c := &canned{respond: func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, pageFixture("1", "Runbook", "<p>head</p><p>old</p>"))
	}}
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	base := server.URL + "/wiki"
	writeConfig(t, fmt.Sprintf("[targets.unit]\nurl=%q\n", base))
	const suffix = "/pages/1/Runbook"
	bad := []string{
		"http://other.example.com/wiki" + suffix, "http://127.0.0.1:1/wiki" + suffix,
		strings.Replace(base, "http:", "https:", 1) + suffix, strings.Replace(base, "//", "//user@", 1) + suffix,
		base + "2" + suffix, server.URL + "/other" + suffix, base + "/.." + suffix,
		base + "/%2e%2e" + suffix, base + "/%2Foutside" + suffix, base + "/pages/123/Runbook?pageId=456",
	}
	for _, flags := range patchForms() {
		for _, mode := range []string{"--dry-run=true", "--dry-run=false"} {
			for _, origin := range bad {
				args := append([]string{"page", "update", origin, mode, "--version=7"}, flags...)
				code, _, diag := run(t, args...)
				if code != 2 || len(c.requests()) != 0 {
					t.Fatalf("%v: exit %d, requests %d: %s", args, code, len(c.requests()), diag)
				}
			}
		}
	}
	for _, flags := range patchForms() {
		args := append([]string{"page", "update", base + "/pages/1/Runbook", "--dry-run", "--version=7"}, flags...)
		code, out, diag := run(t, args...)
		if code != 0 {
			t.Fatalf("valid context URL: exit %d: %s", code, diag)
		}
		wantContains(t, "preview", out, "replacement")
	}
	if len(writes(c, "PUT")) != 0 {
		t.Fatal("preview published")
	}
}

func TestPagePatchInvalidFlags(t *testing.T) {
	c := newCanned(t, writeServer("<p>head</p><p>old</p>"))
	cases := [][]string{
		{"--lines=3"}, {"--lines=3", "--body="}, {"--lines=0", "--body=x"}, {"--lines=1", "--lines=3", "--body=x"},
		{"--lines=3", "--body=x", "--body-file=x"}, {"--old-text=old"}, {"--new-text=x"}, {"--old-text=", "--new-text=x"},
		{"--old-text=old", "--new-text=x", "--body=x"}, {"--old-text=old", "--new-text=x", "--body-file=x"},
		{"--lines=3", "--body=x", "--old-text=old", "--new-text=x"},
	}
	for _, flags := range cases {
		checkPatchUsage(t, c, append([]string{"1", "--version=7"}, flags...))
	}
	for _, flags := range patchForms() {
		for _, prefix := range [][]string{
			{"1"}, {"1", "--version=0"}, {"1", "--version=-1"}, {"--space=DEV", "--title=Runbook", "--version=7"},
			{"1", "--version=7", "--offline"}, {"1", "--version=7", "--title=rename"}, {"1", "--version=7", "--parent=2"},
			{"1", "--version=7", "--section=Deploy"}, {"1", "--version=7", "--body-format=storage"},
		} {
			checkPatchUsage(t, c, append(prefix, flags...))
		}
	}
}

func checkPatchUsage(t *testing.T, c *canned, args []string) {
	t.Helper()
	for _, mode := range []string{"--dry-run=true", "--dry-run=false"} {
		code, _, diag := run(t, append([]string{"page", "update", mode}, args...)...)
		if code != 2 || len(c.requests()) != 0 {
			t.Fatalf("%v: exit %d, requests %d: %s", args, code, len(c.requests()), diag)
		}
	}
}

func TestPagePatchBodySources(t *testing.T) {
	c := newCanned(t, writeServer("<p>head</p><p>old tail</p>"))
	path := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(path, []byte("from file"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--lines=3", "--body-file", path}, "from file"},
		{[]string{"--old-text", "old ", "--new-text="}, "tail"},
	} {
		args := append([]string{"page", "update", "1", "--version=7", "--dry-run"}, tc.flags...)
		code, out, diag := run(t, args...)
		if code != 0 || len(writes(c, "PUT")) != 0 {
			t.Fatalf("exit %d: %s", code, diag)
		}
		wantContains(t, "preview", out, "head", tc.want)
		wantMissing(t, "preview", out, "old tail")
	}
}

func TestPagePatchLifecycle(t *testing.T) {
	for name, flags := range patchForms() {
		for _, mode := range []string{"preview", "publish", "stale", "conflict", "wrong-id", "unavailable", "redirect", "lagging"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				c := patchFixture(t, mode)
				getPage(t, "1")
				args := append([]string{"page", "update", "1", "--version=7", "--max-bytes=0"}, flags...)
				if mode == "preview" {
					args = append(args, "--dry-run")
				}
				code, out, diag := run(t, args...)
				puts := writes(c, "PUT")
				switch mode {
				case "preview":
					if code != 0 {
						t.Fatalf("exit %d: %s", code, diag)
					}
					wantContains(t, "preview", out, "PUT /rest/api/content/1", "live-prefix", "replacement")
					wantMissing(t, "preview", out, "old tail", "cached")
				case "publish", "lagging":
					if code != 0 || len(puts) != 1 {
						t.Fatalf("exit %d, puts %d: %s", code, len(puts), diag)
					}
					sent := decodeSentTo(t, c, "PUT", "/content/1")
					wantContains(t, "storage", sent.Body.Storage.Value, "live-prefix", "replacement")
					if sent.Version.Number != 8 {
						t.Fatalf("version %d", sent.Version.Number)
					}
					if mode == "publish" {
						wantContains(t, "reload", getPage(t, "1", "--offline"), "version=8", "server-rendered")
						return
					}
					wantContains(t, "warning", diag, "cache")
					if exit, _, _ := run(t, "page", "get", "1", "--offline"); exit != 4 {
						t.Fatalf("offline exit %d", exit)
					}
					return
				case "stale", "conflict":
					if code != 7 {
						t.Fatalf("exit %d: %s", code, diag)
					}
				default:
					if code == 0 {
						t.Fatalf("%s succeeded", mode)
					}
				}
				if mode == "conflict" || mode == "redirect" {
					calls := c.requests()
					if len(puts) != 1 || calls[len(calls)-1].method != "PUT" {
						t.Fatal("retry, refresh or missing PUT")
					}
				} else if len(puts) != 0 || len(c.requests()) < 2 {
					t.Fatal("expected live validation without publication")
				}
				wantContains(t, "preserved", getPage(t, "1", "--offline"), "version=6", "cached")
			})
		}
	}
}

func patchFixture(t *testing.T, mode string) *canned {
	t.Helper()
	var seeded, published atomic.Bool
	live := "<p>live-prefix" + strings.Repeat("a", 25000) + "</p><p>old tail</p>"
	return newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !seeded.Swap(true):
			writeJSON(w, answerPage("1", "Runbook", "<p>cached</p>", 6))
		case r.Method == "PUT":
			switch mode {
			case "conflict":
				w.WriteHeader(409)
			case "redirect":
				w.Header().Set("Location", "/rest/api/content/2")
				w.WriteHeader(307)
			default:
				published.Store(true)
				writeJSON(w, answerPage("1", "Runbook", "", 8))
			}
		case published.Load() && mode != "lagging":
			writeJSON(w, answerPage("1", "Runbook", "<p>server-rendered</p>", 8))
		case mode == "wrong-id":
			writeJSON(w, answerPage("2", "Runbook", live, 7))
		case mode == "unavailable":
			w.WriteHeader(503)
		case mode == "stale":
			writeJSON(w, answerPage("1", "Runbook", live, 8))
		default:
			writeJSON(w, answerPage("1", "Runbook", live, 7))
		}
	})
}
