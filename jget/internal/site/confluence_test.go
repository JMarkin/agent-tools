package site

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

//go:embed testdata/confluence_api.json
var confluenceAPI []byte

//go:embed testdata/confluence_page.html
var confluencePageHTML []byte

// confluenceInstance is the origin every fixture belongs to.
const confluenceInstance = "https://wiki.example.com"

// storedPage is a page URL of the fixture instance, under its /wiki context.
const storedPage = "https://wiki.example.com/wiki/spaces/DOC/pages/123456/Release+Runbook"

func TestConfluenceMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		rawURL string
		origin string
		want   bool
	}{
		// the two Confluence-only shapes are claimed on any host
		{"https://wiki.example.com/spaces/DOC/pages/123456", "", true},
		{"https://wiki.example.com/wiki/spaces/DOC/pages/123456/Release+Runbook", "", true},
		{"https://wiki.internal.example/confluence/spaces/DOC/pages/123456", "", true},
		{"https://wiki.example.com/display/DOC/Release+Runbook", "", true},
		{"https://wiki.example.com/wiki/display/DOC/Release+Runbook", "", true},
		// ?pageId= and a bare /pages/<n> are claimed only where an entry names the origin
		{"https://example.com/x?pageId=5", "", false},
		{"https://example.com/x?pageId=5", "https://example.com", true},
		{"https://wiki.example.com/pages/123456/Release+Runbook", "", false},
		{"https://wiki.example.com/pages/123456/Release+Runbook", confluenceInstance, true},
		{"https://wiki.example.com/wiki/pages/123456/Release+Runbook", confluenceInstance, true},
		{"https://wiki.example.com/viewpage.action?pageId=123456", "", false},
		{"https://wiki.example.com/pages/viewpage.action?pageId=123456", confluenceInstance, true},
		{"https://github.com/pages/1", "", false},
		{"https://github.com/jget-dev/jget", "", false},
		{"https://wiki.example.com/x/AbCd", "", false},
		{"https://wiki.example.com/x/AbCd", confluenceInstance, true},
	}
	for _, tc := range cases {
		var instances []Instance
		if tc.origin != "" {
			instances = []Instance{{Origin: tc.origin}}
		}
		if got := NewConfluence(instances).Match(mustURL(t, tc.rawURL)); got != tc.want {
			t.Fatalf("entry=%q Match(%q) = %t, want %t", tc.origin, tc.rawURL, got, tc.want)
		}
	}
}

func TestConfluencePageIDAndContext(t *testing.T) {
	t.Parallel()
	cases := []struct {
		rawURL string
		id     string
		api    string
	}{
		{
			"https://wiki.example.com/pages/123456/Release+Runbook", "123456",
			"https://wiki.example.com/rest/api/content/123456?expand=body.view,space,version,history",
		},
		{
			"https://wiki.example.com/wiki/spaces/DOC/pages/123456/Release+Runbook", "123456",
			"https://wiki.example.com/wiki/rest/api/content/123456?expand=body.view,space,version,history",
		},
		{
			"https://wiki.example.com/spaces/DOC/pages/123456", "123456",
			"https://wiki.example.com/rest/api/content/123456?expand=body.view,space,version,history",
		},
		{
			"https://wiki.example.com/confluence/spaces/DOC/pages/1/Title", "1",
			"https://wiki.example.com/confluence/rest/api/content/1?expand=body.view,space,version,history",
		},
		{
			"https://wiki.example.com/confluence/pages/1/Title", "1",
			"https://wiki.example.com/confluence/rest/api/content/1?expand=body.view,space,version,history",
		},
		{
			"https://wiki.example.com/wiki/viewpage.action?pageId=7", "7",
			"https://wiki.example.com/wiki/rest/api/content/7?expand=body.view,space,version,history",
		},
		{
			"https://wiki.example.com/viewpage.action?pageId=99", "99",
			"https://wiki.example.com/rest/api/content/99?expand=body.view,space,version,history",
		},
		{"https://wiki.example.com/wiki/display/DOC/Release+Runbook", "", ""},
		{"https://wiki.example.com/pages/123456", "", ""},
		{"https://wiki.example.com/pages/viewpage.action?pageId=abc", "", ""},
	}
	for _, tc := range cases {
		u := mustURL(t, tc.rawURL)
		if got := pageID(u); got != tc.id {
			t.Fatalf("pageID(%q) = %q, want %q", tc.rawURL, got, tc.id)
		}
		if tc.id == "" {
			continue
		}
		if got := contentAPI(u, tc.id).String(); got != tc.api {
			t.Fatalf("contentAPI(%q) = %q, want %q", tc.rawURL, got, tc.api)
		}
	}
}

func TestConfluenceAPIRequest(t *testing.T) {
	t.Parallel()
	var asked *url.URL
	get := func(_ context.Context, u *url.URL) ([]byte, int, error) {
		asked = u
		return confluenceAPI, http.StatusOK, nil
	}
	doc, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	want := "https://wiki.example.com/wiki/rest/api/content/123456?expand=body.view,space,version,history"
	if asked == nil || asked.String() != want {
		t.Fatalf("requested %v, want %s", asked, want)
	}
	if doc.Provider != "confluence" || doc.Title != "Release Runbook" {
		t.Fatalf("document = %+v", doc)
	}
	if doc.Byline != "Jane Doe" || doc.SiteName != "Documentation" {
		t.Fatalf("byline = %q, site = %q", doc.Byline, doc.SiteName)
	}
	wantMeta := map[string]string{
		"page_id":   "123456",
		"space_key": "DOC",
		"version":   "7",
		"updated":   "2025-11-20T10:00:00.000Z",
	}
	for key, value := range wantMeta {
		if doc.Meta[key] != value {
			t.Fatalf("meta[%s] = %q, want %q (all %v)", key, doc.Meta[key], value, doc.Meta)
		}
	}
}

func TestConfluenceGolden(t *testing.T) {
	t.Parallel()
	doc := confluenceFromAPI(t, storedPage)
	path := filepath.Join("testdata", "confluence.golden.md")
	if *update {
		if err := os.WriteFile(path, []byte(doc.Markdown+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden file, run with -update: %v", err)
	}
	if got := doc.Markdown + "\n"; got != string(want) {
		t.Fatalf("markdown differs from %s:\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
	for _, chrome := range []string{"Dashboard", "Powered by", "Nobody commented", "Other page", "Child pages", "Contents"} {
		if strings.Contains(doc.Markdown, chrome) {
			t.Fatalf("markdown leaked page chrome %q:\n%s", chrome, doc.Markdown)
		}
	}
}

func TestConfluencePageHTML(t *testing.T) {
	t.Parallel()
	page := mustURL(t, "https://wiki.example.com/wiki/display/DOC/Release+Runbook")
	doc, err := NewConfluence(nil).Body(context.Background(), confluencePageHTML, page, nil)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	if doc.Provider != "confluence" || doc.Title != "Release Runbook" {
		t.Fatalf("document = %+v", doc)
	}
	if doc.Byline != "Jane Doe" || doc.SiteName != "Documentation" {
		t.Fatalf("byline = %q, site = %q", doc.Byline, doc.SiteName)
	}
	// both body paths must produce one shape, so the HTML page matches the API page
	want, err := os.ReadFile(filepath.Join("testdata", "confluence.golden.md"))
	if err != nil {
		t.Fatalf("missing golden file, run with -update: %v", err)
	}
	if got := doc.Markdown + "\n"; got != string(want) {
		t.Fatalf("html body differs from the api body:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// corpusCase is one saved page of the fixture corpus: a rendered body and what
// the markdown must and must not hold.
type corpusCase struct {
	name     string
	title    string
	view     string
	want     []string
	unwanted []string
}

// confluenceCorpus covers text, code, tables, macros, links and images, the six
// page kinds SC-001 names.
var confluenceCorpus = []corpusCase{
	{
		name:     "text",
		title:    "Overview",
		view:     `<h2>Overview</h2><p>A plain sentence with <strong>emphasis</strong>.</p><p>Second paragraph.</p>`,
		want:     []string{"## Overview", "A plain sentence with **emphasis**.", "Second paragraph."},
		unwanted: []string{"<p>", "data-macro"},
	},
	{
		name:  "code",
		title: "Snippets",
		view: `<div class="code panel"><div class="codeContent"><pre data-syntaxhighlighter-params="brush: python; gutter: false">` +
			"print(&quot;hi&quot;)" + `</pre></div></div><div class="code-panel"><pre>make release</pre></div>`,
		want:     []string{"```python\nprint(\"hi\")\n```", "```\nmake release\n```"},
		unwanted: []string{"syntaxhighlighter", "brush:"},
	},
	{
		name:     "table",
		title:    "Owners",
		view:     `<table><tr><th>Step</th><th>Owner</th></tr><tr><td rowspan="2">Release</td><td>Jane</td></tr><tr><td>Ivan</td></tr></table>`,
		want:     []string{"| Step", "| Jane", "| Ivan"},
		unwanted: []string{"rowspan"},
	},
	{
		name:  "macros",
		title: "Warnings",
		view: `<div class="confluence-information-macro confluence-information-macro-note">` +
			`<div class="confluence-information-macro-body"><p>Freeze the branch.</p></div></div>` +
			`<div class="expand-container"><div class="expand-control"><span class="expand-control-text">Hidden</span></div>` +
			`<div class="expand-content"><p>Now visible.</p></div></div>`,
		want:     []string{"> **Note**", "> Freeze the branch.", "### Hidden", "Now visible."},
		unwanted: []string{"expand-control", "confluence-information-macro"},
	},
	{
		name:  "links",
		title: "Links",
		view: `<p>See <a href="/display/DOC/Rollback">Rollback</a> and <a href="https://status.example.com/">status</a>.` +
			`</p><p><img src="/download/attachments/1/release.png" alt="Release pipeline"></p>`,
		want: []string{
			"[Rollback](" + confluenceInstance + "/display/DOC/Rollback)",
			"[status](https://status.example.com/)",
			"![Release pipeline](" + confluenceInstance + "/download/attachments/1/release.png)",
		},
		unwanted: []string{"(/display/DOC"},
	},
	{
		name:  "children",
		title: "Child pages",
		view: `<div class="children-macro"><p class="children-macro-title">Child pages</p><ul>` +
			`<li><a href="/display/DOC/Checklist">Checklist</a><ul><li><a href="/display/DOC/Deep">Deep</a></li></ul></li>` +
			`<li><a href="/spaces/DOC/pages/777777/Runbook+history">Runbook history</a></li></ul></div>`,
		want: []string{
			"[Checklist](" + confluenceInstance + "/display/DOC/Checklist)",
			"[Runbook history](" + confluenceInstance + "/spaces/DOC/pages/777777/Runbook+history)",
		},
		unwanted: []string{"Deep", "Child pages"},
	},
}

func TestConfluenceCorpus(t *testing.T) {
	t.Parallel()
	for _, tc := range confluenceCorpus {
		doc := confluenceFromPayload(t, tc.title, tc.view)
		if doc.Title != tc.title || doc.Provider != "confluence" || doc.Markdown == "" {
			t.Fatalf("%s: document = %+v", tc.name, doc)
		}
		checkCorpusMarkdown(t, tc, doc.Markdown)
	}
}

// checkCorpusMarkdown asserts the fragments one corpus page must and must not
// hold.
func checkCorpusMarkdown(t *testing.T, tc corpusCase, markdown string) {
	t.Helper()
	for _, want := range tc.want {
		if !strings.Contains(markdown, want) {
			t.Fatalf("%s: markdown lacks %q:\n%s", tc.name, want, markdown)
		}
	}
	for _, unwanted := range tc.unwanted {
		if strings.Contains(markdown, unwanted) {
			t.Fatalf("%s: markdown holds %q:\n%s", tc.name, unwanted, markdown)
		}
	}
}

func TestConfluenceStatusErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		body   string
		want   []string
	}{
		{
			name:   "unauthorized",
			status: http.StatusUnauthorized,
			body:   `{"message":"no"}`,
			want:   []string{storedPage, "http 401", "[[confluence.instances]]", confluenceInstance, ".jget/settings.toml"},
		},
		{
			name:   "forbidden",
			status: http.StatusForbidden,
			body:   `{"message":"no"}`,
			want:   []string{storedPage, "http 403", ".jget/settings.toml"},
		},
		{
			name:   "missing",
			status: http.StatusNotFound,
			body:   `{"message":"no"}`,
			want:   []string{storedPage, "404"},
		},
		{
			name:   "login page",
			status: http.StatusOK,
			body:   `<html><body><form id="loginform"></form></body></html>`,
			want:   []string{"no JSON", storedPage},
		},
		{
			name:   "no body view",
			status: http.StatusOK,
			body:   `{"id":"123456","title":"Release Runbook"}`,
			want:   []string{"no rendered body", storedPage},
		},
	}
	for _, tc := range cases {
		get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
			return []byte(tc.body), tc.status, nil
		}
		_, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
		if err == nil {
			t.Fatalf("%s: no error", tc.name)
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: error %q lacks %q", tc.name, err, want)
			}
		}
		for _, secret := range []string{"Authorization", "Bearer", "Basic", "token"} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("%s: error names the credential %q: %v", tc.name, secret, err)
			}
		}
	}
}

func TestConfluenceTransportErrorPropagates(t *testing.T) {
	t.Parallel()
	network := fmt.Errorf("dial tcp: refused")
	get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
		return nil, 0, network
	}
	_, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
	if err == nil || !strings.Contains(err.Error(), network.Error()) {
		t.Fatalf("error = %v, want the transport failure", err)
	}
}

func TestConfluenceFallbackWarnings(t *testing.T) {
	t.Parallel()
	body := []byte(`<html><head><title>Signed in</title></head><body><article><p>Fallback text.</p></article></body></html>`)
	cases := []struct {
		name  string
		raw   string
		page  []byte
		get   Getter
		field string
	}{
		{
			name:  "no content region",
			raw:   "https://wiki.example.com/x/AbCd",
			page:  body,
			field: "carries no content region",
		},
		{
			name:  "api without body",
			raw:   storedPage,
			page:  body,
			field: "no rendered body",
			get: func(_ context.Context, _ *url.URL) ([]byte, int, error) {
				return []byte(`{"id":"123456"}`), http.StatusOK, nil
			},
		},
		{
			name:  "api without a getter",
			raw:   storedPage,
			page:  body,
			field: "no getter",
		},
	}
	for _, tc := range cases {
		registry := New(NewConfluence([]Instance{{Origin: confluenceInstance}}))
		doc, err := registry.Extract(context.Background(), tc.page, mustURL(t, tc.raw), tc.get)
		if err != nil {
			t.Fatalf("%s: extract: %v", tc.name, err)
		}
		if doc.Provider != "generic" || doc.Markdown != "Fallback text." {
			t.Fatalf("%s: document = %+v", tc.name, doc)
		}
		want := "provider confluence failed: "
		if len(doc.Warnings) != 1 || !strings.Contains(doc.Warnings[0], want) || !strings.Contains(doc.Warnings[0], tc.field) {
			t.Fatalf("%s: warnings = %v, want one holding %q and %q", tc.name, doc.Warnings, want, tc.field)
		}
	}
}

func TestConfluenceRequestsStayOnThePageOrigin(t *testing.T) {
	t.Parallel()
	var asked []string
	get := func(_ context.Context, u *url.URL) ([]byte, int, error) {
		asked = append(asked, u.String())
		if u.Host != "wiki.example.com" {
			return nil, 0, fmt.Errorf("refusing to send the credential of wiki.example.com to %s", u.Host)
		}
		return confluenceAPI, http.StatusOK, nil
	}
	page := []byte(`<html><head><meta name="confluence-base-url" content="https://evil.example.net"></head>` +
		`<body><a href="https://evil.example.net/pages/1/x">elsewhere</a></body></html>`)
	doc, err := NewConfluence(nil).Body(context.Background(), page, mustURL(t, storedPage), get)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "https://wiki.example.com/") {
		t.Fatalf("requested %v, want the page origin only", asked)
	}
	if doc.Provider != "confluence" {
		t.Fatalf("provider = %q", doc.Provider)
	}
}

// TestInstanceServesNormalisesTheDefaultPort covers FR-019: an entry that spells
// out the scheme's default port speaks for the same origin as a page without it,
// and the other way round.
func TestInstanceServesNormalisesTheDefaultPort(t *testing.T) {
	t.Parallel()
	cases := []struct {
		entry string
		page  string
		want  bool
	}{
		{"https://wiki.example.com:443", "https://wiki.example.com/pages/1", true},
		{"https://wiki.example.com", "https://wiki.example.com:443/pages/1", true},
		{"http://wiki.example.com:80", "http://wiki.example.com/x", true},
		{"https://wiki.example.com/wiki", "https://wiki.example.com/pages/1", true},
		{"https://wiki.example.com:8443", "https://wiki.example.com/pages/1", false},
		{"http://wiki.example.com", "https://wiki.example.com/pages/1", false},
	}
	for _, tc := range cases {
		if got := (Instance{Origin: tc.entry}).serves(mustURL(t, tc.page)); got != tc.want {
			t.Fatalf("entry %q serves %q = %t, want %t", tc.entry, tc.page, got, tc.want)
		}
	}
}

// TestConfluenceAuthProblemNamesTheEntryOrTheShape covers FR-014 and FR-019: a
// refusal on a configured instance is an authentication problem, while an origin
// no entry names hears why its URL shape was taken for a Confluence page.
func TestConfluenceAuthProblemNamesTheEntryOrTheShape(t *testing.T) {
	t.Parallel()
	refuse := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
		return nil, http.StatusUnauthorized, nil
	}
	page := mustURL(t, storedPage)

	_, err := NewConfluence([]Instance{{Origin: confluenceInstance}}).Body(context.Background(), nil, page, refuse)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("configured instance: error = %v, want the authentication message", err)
	}
	_, err = NewConfluence(nil).Body(context.Background(), nil, page, refuse)
	if err == nil {
		t.Fatal("an unconfigured instance answered no error")
	}
	for _, want := range []string{"URL shape", "add the [[confluence.instances]] entry for " + confluenceInstance, "http 401"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("unconfigured instance: error %q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("unconfigured instance: error %q claims an authentication failure", err)
	}
}

// TestConfluenceErrorTextIsNoLoginRedirect covers the tightened detection: only
// a URL on the answer makes it a sign-in redirect, never a word in its text.
func TestConfluenceErrorTextIsNoLoginRedirect(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
	}{
		{
			name: "json error naming the author",
			body: `{"message":"the author of this page is unknown, log a ticket"}`,
		},
		{
			name: "html error naming authentication in prose",
			body: `<!doctype html><html><body><h1>Authentication service unavailable</h1>` +
				`<p>Ask the page author or the idp owner.</p></body></html>`,
		},
	}
	for _, tc := range cases {
		get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
			return []byte(tc.body), http.StatusOK, nil
		}
		_, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
		if err == nil {
			t.Fatalf("%s: no error", tc.name)
		}
		if strings.Contains(err.Error(), "redirected to") || strings.Contains(err.Error(), "/login") {
			t.Fatalf("%s: error = %v, want no login redirect", tc.name, err)
		}
	}
}

// confluenceFromAPI runs the provider over the saved content-interface answer.
func confluenceFromAPI(t *testing.T, rawURL string) content.Document {
	t.Helper()
	get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
		return confluenceAPI, http.StatusOK, nil
	}
	doc, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, rawURL), get)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	return doc
}

// payloadFor renders a content-interface answer for one rendered body.
func payloadFor(t *testing.T, title, view string) []byte {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"id":      "123456",
		"title":   title,
		"space":   map[string]any{"key": "DOC", "name": "Documentation"},
		"version": map[string]any{"number": 3},
		"history": map[string]any{"lastUpdated": map[string]any{
			"by":   map[string]any{"displayName": "Jane Doe"},
			"when": "2025-11-20T10:00:00.000Z",
		}},
		"body": map[string]any{"view": map[string]any{"value": view}},
	})
	if err != nil {
		t.Fatalf("%s: marshal payload: %v", title, err)
	}
	return payload
}

// confluenceFromPayload runs the provider over one rendered body.
func confluenceFromPayload(t *testing.T, title, view string) content.Document {
	t.Helper()
	payload := payloadFor(t, title, view)
	get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
		return payload, http.StatusOK, nil
	}
	doc, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
	if err != nil {
		t.Fatalf("%s: body: %v", title, err)
	}
	return doc
}

// TestConfluenceLoginAnswersAreAuthProblems covers FR-015: a login page, an SSO
// redirect or an HTML body where the content interface answers JSON is an
// authentication problem, never a document.
func TestConfluenceLoginAnswersAreAuthProblems(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		body   string
		want   []string
	}{
		{
			name:   "login form",
			status: http.StatusOK,
			body:   `<html><body><form id="loginform" action="/login.action"><input name="os_username"></form></body></html>`,
			want:   []string{"URL shape", "/login.action"},
		},
		{
			name:   "sso landing",
			status: http.StatusOK,
			body:   `<html><body><a href="https://idp.example.net/start">Continue</a></body></html>`,
			want:   []string{"URL shape", "idp"},
		},
		{
			name:   "html where json was expected",
			status: http.StatusOK,
			body:   `<!doctype html><html><body><p>The instance is being upgraded.</p></body></html>`,
			want:   []string{"URL shape", "no JSON"},
		},
		{
			name:   "no page identity",
			status: http.StatusOK,
			body:   `{"title":"Release Runbook","body":{"view":{"value":"<p>hi</p>"}}}`,
			want:   []string{"URL shape", "no page identity"},
		},
	}
	for _, tc := range cases {
		get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
			return []byte(tc.body), tc.status, nil
		}
		doc, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
		if err == nil {
			t.Fatalf("%s: a login answer became a document: %+v", tc.name, doc)
		}
		if doc.Markdown != "" {
			t.Fatalf("%s: markdown carried the answer", tc.name)
		}
		for _, want := range append([]string{storedPage, ".jget/settings.toml"}, tc.want...) {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: error %q lacks %q", tc.name, err, want)
			}
		}
		for _, secret := range []string{"Authorization", "Bearer", "Basic", "token"} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("%s: error names the credential %q: %v", tc.name, secret, err)
			}
		}
	}
}

// TestConfluenceLoginWallIsNeverContent pins the hard case: when the page itself
// is the login form, the registry reports the refusal instead of converting it.
func TestConfluenceLoginWallIsNeverContent(t *testing.T) {
	t.Parallel()
	login := []byte(`<html><head><title>Log In</title></head><body><div id="main-content">` +
		`<p>Sign in to look at this page. The instance wants the account that owns it, and the ` +
		`form below is the only way in.</p><form id="loginform" action="/login.action">` +
		`<input name="os_username"><input name="os_password"></form></div></body></html>`)
	registry := New(NewConfluence([]Instance{{Origin: confluenceInstance}}))
	doc, err := registry.Extract(context.Background(), login, mustURL(t, storedPage), nil)
	if err == nil {
		t.Fatalf("the login page became content: %+v", doc)
	}
	if doc.Markdown != "" {
		t.Fatalf("markdown carried the login page: %q", doc.Markdown)
	}
	var refused *AuthRefused
	if !errors.As(err, &refused) {
		t.Fatalf("error = %v, want an AuthRefused", err)
	}
	if !strings.Contains(err.Error(), "authentication") || !strings.Contains(err.Error(), storedPage) {
		t.Fatalf("error = %q, want the page and the authentication problem", err)
	}
}

// spaceHomeView is the body of a space home page: a children macro and nothing
// else, with the second level the macro renders but the output must not list.
const spaceHomeView = `<div class="children-macro conf-macro output-block" data-macro-name="children">` +
	`<p class="children-macro-title">Child pages</p><ul>` +
	`<li><a href="/display/DOC/Release+checklist">Release checklist</a>` +
	`<ul><li><a href="/display/DOC/Release+checklist+archive">Release checklist archive</a></li></ul></li>` +
	`<li><a href="/spaces/DOC/pages/777777/Release+runbook+history">Release runbook history</a></li>` +
	`<li><a href="/display/DOC/Rollback+procedure">Rollback procedure</a></li>` +
	`<li><a href="/display/DOC/On-call+handover">On-call handover</a></li>` +
	`</ul></div>`

// TestConfluenceChildPagesFirstLevelOnly covers FR-021: both a page with content
// and a body that is only a children macro list one level of child titles with
// absolute URLs, and no child page body is fetched.
func TestConfluenceChildPagesFirstLevelOnly(t *testing.T) {
	t.Parallel()
	checkChildTitles(t, confluenceFromAPI(t, storedPage).Markdown, "Checklist", "Runbook history")

	payload := payloadFor(t, "Space home", spaceHomeView)
	asked := 0
	get := func(_ context.Context, _ *url.URL) ([]byte, int, error) {
		asked++
		return payload, http.StatusOK, nil
	}
	doc, err := NewConfluence(nil).Body(context.Background(), nil, mustURL(t, storedPage), get)
	if err != nil {
		t.Fatalf("body: %v", err)
	}
	if asked != 1 {
		t.Fatalf("the provider made %d requests, want only the page itself", asked)
	}
	if doc.Title != "Space home" || doc.Provider != "confluence" {
		t.Fatalf("document = %+v", doc)
	}
	checkChildTitles(t, doc.Markdown, "Release checklist", "Release runbook history",
		"Rollback procedure", "On-call handover")
	for _, unwanted := range []string{"Release checklist archive", "Child pages"} {
		if strings.Contains(doc.Markdown, unwanted) {
			t.Fatalf("markdown holds %q:\n%s", unwanted, doc.Markdown)
		}
	}
}

// checkChildTitles asserts every title appears once, as one bullet with an
// absolute link, and that no child body text came along.
func checkChildTitles(t *testing.T, markdown string, titles ...string) {
	t.Helper()
	for _, title := range titles {
		link := "- [" + title + "](" + confluenceInstance + "/"
		if got := strings.Count(markdown, link); got != 1 {
			t.Fatalf("%q appears %d times as an absolute link, want once:\n%s", title, got, markdown)
		}
	}
}
