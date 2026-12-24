package cli

import (
	"context"
	"crypto/x509"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// cliGitHubFixture serves one GitHub deployment over TLS with a trusted cert.
func cliGitHubFixture(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *fetch.Fetcher) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	g, err := client.NewGuard(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Options{Timeout: 5 * time.Second, Guard: g, RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	f := &fetch.Fetcher{
		Client: c,
		Now:    func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) },
		FamilyMap: func(host string) fetch.GitHubFamily {
			return fetch.GitHubFamily{Site: host, API: host, Raw: host, Archive: host}
		},
	}
	return srv, f
}

// TestBatchKeepsOneGitHubRefusal covers FR-010: a refused repository read keeps
// its own exit class and leaves the other URLs of the batch alone.
func TestBatchKeepsOneGitHubRefusal(t *testing.T) {
	t.Parallel()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	srv, f := cliGitHubFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repos/acme/bad/") {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"Not Found"}`)
			return
		}
		switch {
		case strings.Contains(r.URL.Path, "/git/matching-refs/"):
			fmt.Fprint(w, `[{"ref":"refs/heads/main","object":{"sha":"`+sha+`","type":"commit"}}]`)
		case strings.HasSuffix(r.URL.Path, "/"+sha+"/a.md"):
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "ok\n")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"Not Found"}`)
		}
	})
	a := newTestApp(Config{Cookies: "none"}, ProjectSettings{})
	urls := []string{
		srv.URL + "/acme/good/blob/main/a.md",
		srv.URL + "/acme/bad/blob/main/a.md",
		srv.URL + "/acme/good/tree/main",
	}
	var opts fetchOptions
	if err := opts.selection.Lines("1"); err != nil {
		t.Fatal(err)
	}
	selected, _, err := a.fetchOne(t.Context(), f, urls[0], &opts, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := opts.selectBody(&selected.Envelope, "refuse"); err != nil || selected.Envelope.Git == nil || selected.Envelope.Markdown == "" {
		t.Fatal(err)
	}
	results := a.fetchAll(context.Background(), f, urls, 2, 0)
	if len(results) != len(urls) {
		t.Fatalf("results = %d, want %d", len(results), len(urls))
	}
	if results[0].code != 0 || results[0].fail != "" {
		t.Fatalf("first read failed: %+v", results[0])
	}
	if results[1].code != int(errs.NotFound) {
		t.Fatalf("refused read code = %d (%q), want %d", results[1].code, results[1].fail, errs.NotFound)
	}
	if !strings.Contains(results[1].fail, "not found") {
		t.Fatalf("refusal message = %q, want the class in words", results[1].fail)
	}
	if results[2].code != int(errs.NotFound) {
		// the fixture serves no listing, so this one is refused too; what matters
		// is that each URL keeps its own verdict.
		t.Fatalf("third read code = %d (%q)", results[2].code, results[2].fail)
	}
}
