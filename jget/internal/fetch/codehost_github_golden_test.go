package fetch

import (
	"context"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// updateGoldens rewrites the snapshots instead of comparing them.
var updateGoldens = flag.Bool("update", false, "rewrite the golden files")

// checkGolden compares one rendition with its snapshot.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "codehost", "github", name)
	if *updateGoldens {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run go test ./internal/fetch -update)", path, err)
	}
	if string(want) != got {
		t.Fatalf("golden %s differs:\n--- want ---\n%s\n--- got ---\n%s", path, want, got)
	}
}

// goldenRepo is the fixture the three snapshots render.
func goldenRepo() *fakeRepo {
	return &fakeRepo{
		branches: map[string]string{"main": sha, "trunk": sha},
		dirs: map[string]string{
			"": `[{"name":"cmd","type":"dir"},{"name":"docs","type":"dir"},` +
				`{"name":".gitmodules","type":"file","size":12},{"name":"main.go","type":"file","size":2048},` +
				`{"name":"README.md","type":"file","size":13}]`,
			"cmd": `[{"name":"main.go","type":"file","size":2048},` +
				`{"name":"vendor","type":"submodule"},{"name":"link","type":"symlink","size":9}]`,
		},
		files: map[string]string{
			"README.md":   "Widget factory.\n",
			"cmd/main.go": "package main\n\nfunc main() {}\n",
		},
		meta: `{"default_branch":"trunk","description":"A widget factory"}`,
	}
}

// TestGoldens pins the three document shapes an agent reads.
func TestGoldens(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		url  string
		file string
	}{
		{name: "file", url: "https://github.com/acme/widgets/blob/main/cmd/main.go", file: "file.golden.md"},
		{name: "listing", url: "https://github.com/acme/widgets/tree/main/cmd", file: "listing.golden.md"},
		{name: "root", url: "https://github.com/acme/widgets", file: "root.golden.md"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, _, err := testFetcher().readRepository(context.Background(), readLink(t, tc.url), goldenRepo().get, 1<<20)
			if err != nil {
				t.Fatalf("readRepository: %v", err)
			}
			checkGolden(t, tc.file, doc.Markdown)
		})
	}
}

// TestRepositoryPagesKeepTheirConversion covers FR-013 and FR-014: an issue page,
// a raw-html request and a POST keep the page path and never the repository one.
func TestRepositoryPagesKeepTheirConversion(t *testing.T) {
	t.Parallel()
	var paths []string
	srv, f := githubTLSFixture(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html><body><article><h1>Issue</h1><p>" + strings.Repeat("body text ", 40) + "</p></article></body></html>"))
	})
	cases := []struct {
		name string
		o    Options
	}{
		{name: "issue page", o: Options{URL: srv.URL + "/acme/widgets/issues/12"}},
		{name: "pull page", o: Options{URL: srv.URL + "/acme/widgets/pull/7"}},
		{name: "post", o: Options{URL: srv.URL + "/acme/widgets/blob/main/a.md", Method: "POST", Body: []byte("x=1")}},
		{name: "raw html", o: Options{URL: srv.URL + "/acme/widgets/blob/main/a.md", RawHTML: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paths = nil
			res, err := f.Fetch(context.Background(), tc.o)
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if res.Envelope.Provider == "github" {
				t.Fatalf("%s took the repository path: %+v", tc.name, res.Envelope)
			}
			if len(paths) != 1 {
				t.Fatalf("%s made %d requests (%v), want the single page request", tc.name, len(paths), paths)
			}
		})
	}
}

// TestRefusalMessageCarriesNoSecret covers FR-007 and FR-015: the endpoint a
// refusal names is a host and a shape, never a query, a token or userinfo.
func TestRefusalMessageCarriesNoSecret(t *testing.T) {
	t.Parallel()
	final := mustURL(t, "https://api.github.com/repos/acme/widgets?access_token=sentinel-token")
	resp := &client.Response{Status: 404, Header: map[string][]string{}, FinalURL: final}
	refusal := classifyRefusal(resp, familyFor(defaultGitHubHost), &GitHubCredential{Token: "sentinel-token", Source: "env:JGET_GITHUB_TOKEN"})
	if refusal == nil {
		t.Fatal("want a refusal")
	}
	message := refusal.AsError().Error()
	for _, forbidden := range []string{"sentinel-token", "access_token", "@", "?"} {
		if strings.Contains(message, forbidden) {
			t.Fatalf("message %q carries %q", message, forbidden)
		}
	}
	if errs.CodeOf(refusal.AsError()) != errs.NotFound {
		t.Fatalf("code = %v, want not found", errs.CodeOf(refusal.AsError()))
	}
}
