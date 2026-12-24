package cli

import (
	"bytes"
	"errors"
	"golang.org/x/sys/unix"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCachePostPublish(t *testing.T) {
	for _, mode := range []string{"current", "behind", "bad-response", "newer", "equal"} {
		t.Run(mode, func(t *testing.T) {
			var changed atomic.Bool
			c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					changed.Store(true)
					writeJSON(w, answerPage("1", "Runbook", "", 8))
					return
				}
				switch {
				case changed.Load():
					switch mode {
					case "bad-response":
						_, _ = w.Write([]byte("private body canary"))
						return
					case "current":
						writeJSON(w, answerPage("1", "Runbook", "<p>new</p>", 8))
						return
					}
				case mode == "equal":
					writeJSON(w, answerPage("1", "Runbook", "<p>equal</p>", 8))
					return
				case mode == "newer":
					writeJSON(w, answerPage("1", "Runbook", "<p>more</p>", 9))
					return
				}
				writeJSON(w, answerPage("1", "Runbook", "<p>old</p>", 7))
			})
			getPage(t, "1")
			args := []string{"page", "update", "1", "--body", "new"}
			code, _, diag := run(t, args...)
			if code != 0 || len(writes(c, "PUT")) != 1 {
				t.Fatalf("exit %d: %s", code, diag)
			}
			wantMissing(t, "diagnostics", diag, "private body canary")
			code, out, _ := run(t, "page", "get", "1", "--offline")
			switch mode {
			case "current":
				wantContains(t, "refresh", out, "version=8", "new")
			case "equal":
				wantContains(t, "equal", out, "version=8", "equal")
			case "newer":
				wantContains(t, "preserved", out, "version=9", "more")
			default:
				if code != 4 {
					t.Fatal("stale snapshot survived")
				}
				wantContains(t, "diag", diag, "cache")
			}
		})
	}
}

func TestCacheWriteLifecycle(t *testing.T) {
	for _, args := range [][]string{
		{"create", "--space", "DEV", "--title", "New", "--body", "x"},
		{"copy", "1", "--space", "DEV", "--title", "New"},
		{"move", "1", "--parent", "2"},
		{"update", "1", "--section", "Deploy", "--body", "new"},
		{"delete", "1", "--force"},
	} {
		t.Run(args[0], func(t *testing.T) {
			var updated atomic.Bool
			handler := writeServer(storageBody)
			c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/content/2") {
					writeJSON(w, answerPage("2", "New", storageBody, 1))
					return
				}
				if r.Method == "PUT" {
					updated.Store(true)
				}
				if r.Method == "GET" && updated.Load() {
					writeJSON(w, answerPage("1", "Runbook", "<p>reloaded</p>", 8))
					return
				}
				handler(w, r)
			})
			getPage(t, "1")
			code, _, diag := run(t, append([]string{"page"}, args...)...)
			if code != 0 {
				t.Fatal(diag)
			}
			calls := c.requests()
			last := calls[len(calls)-1]
			switch {
			case args[0] == "delete":
				if code, _, _ := run(t, "page", "get", "1", "--offline"); code != 4 {
					t.Fatal("deleted snapshot retained")
				}
			case last.method != "GET":
				t.Fatal("missing reload")
			case args[0] == "create" || args[0] == "copy":
				wantContains(t, "destination", getPage(t, "2", "--offline"), "# Deploy")
			default:
				wantContains(t, "changed", getPage(t, "1", "--offline"), "reloaded")
			}
		})
	}
}

func TestCachePreviewAndIncidentalRead(t *testing.T) {
	newCanned(t, fixture(map[string]string{"/content/1": pageFixture("1", "Runbook", storageBody), "/content/1/child/page": listFixture([]string{rowFixture("2", "Child")}, 0, ""), "/content/2": pageFixture("2", "Child", storageBody)}))
	code, _, diag := run(t, "page", "update", "1", "--body", "new", "--dry-run")
	if code != 0 {
		t.Fatal(diag)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache")); !os.IsNotExist(err) {
		t.Fatal("preview mutated cache")
	}
	code, _, diag = run(t, "page", "children", "1", "--content")
	if code != 0 {
		t.Fatal(diag)
	}
	for _, id := range []string{"1", "2"} {
		wantContains(t, "incidental", getPage(t, id, "--offline"), "# Deploy")
	}
}

func TestCachePartialCopy(t *testing.T) {
	c := newCanned(t, writeServer(storageBody))
	getPage(t, "1")
	meta := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache", "unit", "1.meta.json")
	before, err := os.ReadFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	code, _, _ := run(t, "page", "copy", "1", "--space", "DEV", "--title", "New", "--with-attachments")
	after, err := os.ReadFile(meta)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("source snapshot changed")
	}
	if code != 4 || len(writes(c, "POST")) != 1 {
		t.Fatal("expected a partial copy")
	}
	if code, _, _ := run(t, "page", "get", "2", "--offline"); code != 4 {
		t.Fatal("copied page cached after failed attachments")
	}
}

func TestCacheAttachmentReads(t *testing.T) {
	for _, args := range [][]string{{"download", "1", "--all"}, {"images", "1"}} {
		attachmentsServer(t)
		args = append(append([]string{"attachment"}, args...), "-o", t.TempDir())
		code, _, diag := run(t, args...)
		if code != 0 {
			t.Fatal(diag)
		}
		wantContains(t, "downloaded page", getPage(t, "1", "--offline"), ":offline")
	}
}

func TestCacheHistoryIsSeparate(t *testing.T) {
	newCanned(t, fixture(map[string]string{
		"/content/1":           pageFixture("1", "Runbook", storageBody),
		"/content/1/version/3": `{"number":3,"content":{"id":"1","body":{"storage":{"value":"<p>old</p>"}}}}`,
	}))
	if code, _, diag := run(t, "page", "history", "1", "--version", "3"); code != 0 {
		t.Fatal(diag)
	}
	wantContains(t, "current", getPage(t, "1", "--offline"), "version=7", "Deploy")
}

func TestCacheFailedWriteAndDeleteWarning(t *testing.T) {
	c := newCanned(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			failJSON(w, 403, "forbidden")
			return
		}
		writeServer(storageBody)(w, r)
	})
	getPage(t, "1")
	if code, _, _ := run(t, "page", "update", "1", "--body", "bad"); code != 5 {
		t.Fatal(code)
	}
	wantContains(t, "unchanged", getPage(t, "1", "--offline"), "Deploy")
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache", "unit")
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, diag := run(t, "page", "delete", "1", "--force")
	if code != 0 || len(writes(c, "DELETE")) != 1 {
		t.Fatal(code, diag)
	}
	wantContains(t, "diag", diag, "cache")
}

func TestIncidentalGETExcludesDelete(t *testing.T) {
	newCanned(t, func(w http.ResponseWriter, _ *http.Request) {
		lock, err := os.Open(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "jconf", "cache", "unit", ".lock"))
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = lock.Close() }()
		if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); !errors.Is(err, unix.EWOULDBLOCK) {
			t.Errorf("delete could invalidate before save: %v", err)
		}
		writeJSON(w, pageFixture("1", "Runbook", storageBody))
	})
	if code, _, diag := run(t, "page", "history", "1"); code != 0 {
		t.Fatal(diag)
	}
}
