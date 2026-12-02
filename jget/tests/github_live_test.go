//go:build live

package tests

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch"
)

// liveFetcher builds the static client: a repository read needs no engine.
func liveFetcher(t *testing.T) *fetch.Fetcher {
	t.Helper()
	g, err := client.NewGuard(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Options{Timeout: 30 * time.Second, Guard: g})
	if err != nil {
		t.Fatal(err)
	}
	return &fetch.Fetcher{Client: c}
}

// liveOptions is one live repository read, with the token when the owner set one.
func liveOptions(raw string) fetch.Options {
	o := fetch.Options{URL: raw, NoCache: true}
	if token := strings.TrimSpace(os.Getenv("JGET_GITHUB_TOKEN")); token != "" {
		o.GitHub = &fetch.GitHubCredential{Token: token, Source: "env:JGET_GITHUB_TOKEN"}
		o.CredFP = "live"
	}
	return o
}

// TestLiveGitHubRead reads the root, a file and a listing of a real repository.
func TestLiveGitHubRead(t *testing.T) {
	repo := strings.TrimSpace(os.Getenv("JGET_LIVE_GITHUB_REPO"))
	if repo == "" {
		t.Skip("JGET_LIVE_GITHUB_REPO is unset")
	}
	f := liveFetcher(t)
	base := "https://github.com/" + repo
	for name, link := range map[string]string{
		"root":    base,
		"file":    base + "/blob/HEAD/README.md",
		"listing": base + "/tree/HEAD",
	} {
		t.Run(name, func(t *testing.T) {
			res, err := f.Fetch(context.Background(), liveOptions(link))
			if err != nil {
				t.Fatalf("fetch %s: %v", link, err)
			}
			if res.Document.Provider != "github" || strings.TrimSpace(res.Document.Markdown) == "" {
				t.Fatalf("fetch %s answered provider %q with %d bytes", link, res.Document.Provider, len(res.Document.Markdown))
			}
		})
	}
}

// TestLiveGitHubPrivate reads a repository only a token can see.
func TestLiveGitHubPrivate(t *testing.T) {
	repo := strings.TrimSpace(os.Getenv("JGET_LIVE_GITHUB_PRIVATE"))
	if repo == "" {
		t.Skip("JGET_LIVE_GITHUB_PRIVATE is unset")
	}
	if strings.TrimSpace(os.Getenv("JGET_GITHUB_TOKEN")) == "" {
		t.Skip("JGET_GITHUB_TOKEN is unset")
	}
	res, err := liveFetcher(t).Fetch(context.Background(), liveOptions("https://github.com/"+repo))
	if err != nil {
		t.Fatalf("fetch private repository: %v", err)
	}
	if res.Document.Provider != "github" {
		t.Fatalf("provider = %q, want github", res.Document.Provider)
	}
}
