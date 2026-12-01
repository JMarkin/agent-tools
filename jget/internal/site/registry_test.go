package site

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

func TestMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		provider Provider
		rawURL   string
		want     bool
	}{
		{X{}, "https://x.com/janedoe/status/1", true},
		{X{}, "https://mobile.twitter.com/janedoe/status/1", true},
		{X{}, "https://example.com/@jane/1", false},
		{Reddit{}, "https://old.reddit.com/r/golang/comments/1", true},
		{Reddit{}, "https://reddit.com/r/golang", true},
		{Reddit{}, "https://notreddit.com/r/golang", false},
		{HackerNews{}, "https://news.ycombinator.com/item?id=1", true},
		{HackerNews{}, "https://news.ycombinator.com/news", false},
		{GitHub{}, "https://gist.github.com/jget-dev/1", true},
		{GitHub{}, "https://gitlab.com/jget-dev/jget", false},
		{Wikipedia{}, "https://en.m.wikipedia.org/wiki/Markdown", true},
		{Wikipedia{}, "https://en.wikipedia.org/wiki/Markdown", true},
		{Wikipedia{}, "https://wikimedia.org/wiki/Markdown", false},
		{StackOverflow{}, "https://stackoverflow.com/questions/1", true},
		{StackOverflow{}, "https://golang.stackexchange.com/questions/1", true},
		{StackOverflow{}, "https://stackoverflow.blog/2024", false},
		{Mastodon{}, "https://example.social/@jane/113000000000000001", true},
		{Mastodon{}, "https://example.social/@jane", false},
		{Substack{}, "https://janedoe.substack.com/p/why-markdown-wins", true},
		{Substack{}, "https://substack.com/@janedoe", true},
		{Substack{}, "https://notsubstack.com/p/1", false},
		{LinkedIn{}, "https://www.linkedin.com/in/janedoe", true},
		{LinkedIn{}, "https://linkedin.example.com/in/janedoe", false},
		{Instagram{}, "https://www.instagram.com/p/Cabc123/", true},
		{Instagram{}, "https://instagram.example.com/p/Cabc123/", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.rawURL)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.rawURL, err)
		}
		if got := tc.provider.Match(u); got != tc.want {
			t.Fatalf("%s.Match(%q) = %t, want %t", tc.provider.Name(), tc.rawURL, got, tc.want)
		}
	}
}

func TestLookup(t *testing.T) {
	t.Parallel()
	registry := New(X{}, Reddit{})
	if got := registry.Lookup(mustURL(t, "https://www.reddit.com/r/golang")); got == nil || got.Name() != "reddit" {
		t.Fatalf("lookup = %v, want reddit", got)
	}
	if got := registry.Lookup(mustURL(t, "https://example.com/")); got != nil {
		t.Fatalf("lookup = %v, want nil", got.Name())
	}
}

func TestExtractUnmatchedUsesGeneric(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Example</title></head><body><article><p>Plain text.</p></article></body></html>`)
	doc, err := New(GitHub{}).Extract(context.Background(), body, mustURL(t, "https://example.com/post"), nil)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Provider != "generic" {
		t.Fatalf("provider = %q, want generic", doc.Provider)
	}
	if len(doc.Warnings) != 0 {
		t.Fatalf("warnings = %v, want none", doc.Warnings)
	}
	if doc.Markdown != "Plain text." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
}

func TestExtractProviderWins(t *testing.T) {
	t.Parallel()
	registry := New(stubProvider{name: "stub", match: true})
	doc, err := registry.Extract(context.Background(), []byte("<html></html>"), mustURL(t, "https://example.com/"), nil)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Provider != "stub" || doc.Markdown != "stub body" {
		t.Fatalf("document = %+v", doc)
	}
}

func TestExtractProviderFailureFallsBack(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Example</title></head><body><article><p>Fallback text.</p></article></body></html>`)
	registry := New(stubProvider{name: "stub", match: true, err: errs.New(errs.Unreadable, "no known element")})
	doc, err := registry.Extract(context.Background(), body, mustURL(t, "https://example.com/"), nil)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Provider != "generic" {
		t.Fatalf("provider = %q, want generic", doc.Provider)
	}
	if doc.Markdown != "Fallback text." {
		t.Fatalf("markdown = %q", doc.Markdown)
	}
	want := "provider stub failed: no known element"
	if len(doc.Warnings) != 1 || !strings.HasPrefix(doc.Warnings[0], want) {
		t.Fatalf("warnings = %v, want %q", doc.Warnings, want)
	}
}

func TestExtractProviderWithoutAnyContractFallsBack(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Example</title></head><body><article><p>Fallback text.</p></article></body></html>`)
	doc, err := New(matcherProvider{name: "stub"}).Extract(context.Background(), body, mustURL(t, "https://example.com/"), nil)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	want := "provider stub failed: provider stub offers no extraction"
	if doc.Provider != "generic" || len(doc.Warnings) != 1 || !strings.HasPrefix(doc.Warnings[0], want) {
		t.Fatalf("document = %+v, want the generic path and %q", doc, want)
	}
}

// matcherProvider matches every URL and offers no body contract at all.
type matcherProvider struct {
	name string
}

func (m matcherProvider) Name() string { return m.name }

func (matcherProvider) Match(*url.URL) bool { return true }

// stubProvider is a provider with a fixed answer.
type stubProvider struct {
	name  string
	match bool
	err   error
}

func (s stubProvider) Name() string { return s.name }

func (s stubProvider) Match(*url.URL) bool { return s.match }

func (s stubProvider) Extract([]byte, *url.URL) (content.Document, error) {
	if s.err != nil {
		return content.Document{}, s.err
	}
	return content.Document{Provider: s.name, Markdown: "stub body"}, nil
}

func TestExtractRequesterGetsTheGetter(t *testing.T) {
	t.Parallel()
	registry := New(requesterProvider{name: "stub"})
	var gotURL string
	get := func(_ context.Context, u *url.URL) ([]byte, int, error) {
		gotURL = u.String()
		return []byte(`{"title":"from the second request"}`), http.StatusOK, nil
	}
	doc, err := registry.Extract(context.Background(), []byte("<html></html>"), mustURL(t, "https://example.com/page"), get)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Provider != "stub" || doc.Title != "from the second request" {
		t.Fatalf("document = %+v, want the requester body", doc)
	}
	if !strings.HasPrefix(gotURL, "https://example.com/rest/") {
		t.Fatalf("getter called with %q", gotURL)
	}
}

func TestExtractRequesterFailureFallsBack(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Example</title></head><body><article><p>Fallback text.</p></article></body></html>`)
	registry := New(requesterProvider{name: "stub", err: errs.New(errs.Unreadable, "no body view")})
	doc, err := registry.Extract(context.Background(), body, mustURL(t, "https://example.com/"), nil)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if doc.Provider != "generic" || doc.Markdown != "Fallback text." {
		t.Fatalf("document = %+v, want the generic path", doc)
	}
	want := "provider stub failed: no body view"
	if len(doc.Warnings) != 1 || !strings.HasPrefix(doc.Warnings[0], want) {
		t.Fatalf("warnings = %v, want %q", doc.Warnings, want)
	}
}

// requesterProvider answers through Body instead of Extract.
type requesterProvider struct {
	name string
	err  error
}

func (r requesterProvider) Name() string { return r.name }

func (r requesterProvider) Match(*url.URL) bool { return true }

func (r requesterProvider) Body(ctx context.Context, _ []byte, u *url.URL, get Getter) (content.Document, error) {
	if r.err != nil {
		return content.Document{}, r.err
	}
	target := u.ResolveReference(&url.URL{Path: "/rest/api/content/1"})
	body, status, err := get(ctx, target)
	if err != nil {
		return content.Document{}, err
	}
	if status != http.StatusOK {
		return content.Document{}, errs.New(errs.Unreadable, "http %d from the content interface", status)
	}
	var payload struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return content.Document{}, err
	}
	return content.Document{Provider: r.name, Title: payload.Title}, nil
}

// Extract is what a provider without Requester offers; this one must not be used.
func (r requesterProvider) Extract([]byte, *url.URL) (content.Document, error) {
	return content.Document{}, errs.New(errs.Unreadable, "Extract must not run for a Requester")
}
