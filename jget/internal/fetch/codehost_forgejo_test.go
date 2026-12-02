package fetch

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// The fixture revision triple: a commit, the tag object of an annotated tag, and
// a short id the commit route has to expand.
const (
	forgejoSHA    = "0123456789abcdef0123456789abcdef01234567"
	forgejoTagSHA = "1111111111111111111111111111111111111111"
	forgejoShort  = "abc1234"
	// forgejoSentinel is the credential the leak test looks for everywhere.
	forgejoSentinel = "sentinel-forgejo-token-7f3a"
)

// forgejoState is one fixture deployment: the routes it answers and what it saw.
type forgejoState struct {
	project  string
	record   string
	branches map[string]string   // ref -> commit
	tags     map[string]string   // ref -> answer body
	commits  map[string]string   // short id -> commit
	files    map[string]string   // path -> bytes
	dirs     map[string][]string // path -> one contents body per page
	total    int                 // when set, x-total-count of every contents answer
	refuse   int                 // when set, every request answers this status
	header   map[string]string   // headers of every refusal
	seen     []string            // request URIs, in order
	auth     []string            // Authorization header of every request
}

// ServeHTTP answers one fixture request.
func (s *forgejoState) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.seen = append(s.seen, r.URL.RequestURI())
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	w.Header().Set("Content-Type", "application/json")
	if s.refuse != 0 {
		for name, value := range s.header {
			w.Header().Set(name, value)
		}
		w.WriteHeader(s.refuse)
		fmt.Fprint(w, `{"message":"refused"}`)
		return
	}
	s.route(w, r)
}

// route answers the interface path of one repository.
func (s *forgejoState) route(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/"+s.project)
	switch {
	case path == "":
		fmt.Fprint(w, s.record)
	case strings.HasPrefix(path, "/branches/"):
		ref := strings.TrimPrefix(path, "/branches/")
		if commit, ok := s.branches[ref]; ok {
			fmt.Fprintf(w, `{"name":%q,"commit":{"id":%q}}`, ref, commit)
			return
		}
		forgejoNotFound(w)
	case strings.HasPrefix(path, "/tags/"):
		if body, ok := s.tags[strings.TrimPrefix(path, "/tags/")]; ok {
			fmt.Fprint(w, body)
			return
		}
		forgejoNotFound(w)
	case strings.HasPrefix(path, "/git/commits/"):
		if commit, ok := s.commits[strings.TrimPrefix(path, "/git/commits/")]; ok {
			fmt.Fprintf(w, `{"sha":%q}`, commit)
			return
		}
		forgejoNotFound(w)
	case strings.HasPrefix(path, "/raw/"):
		s.raw(w, strings.TrimPrefix(path, "/raw/"))
	case strings.HasPrefix(path, "/contents"):
		s.contents(w, r, strings.TrimPrefix(strings.TrimPrefix(path, "/contents"), "/"))
	default:
		forgejoNotFound(w)
	}
}

// raw answers the raw route of one file.
func (s *forgejoState) raw(w http.ResponseWriter, path string) {
	body, ok := s.files[path]
	if !ok {
		forgejoNotFound(w)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, body)
}

// contents answers one page of a contents route; a page past the end is empty.
func (s *forgejoState) contents(w http.ResponseWriter, r *http.Request, path string) {
	pages, ok := s.dirs[path]
	if !ok {
		forgejoNotFound(w)
		return
	}
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	if s.total > 0 {
		w.Header().Set("X-Total-Count", strconv.Itoa(s.total))
	}
	if page > len(pages) {
		fmt.Fprint(w, "[]")
		return
	}
	fmt.Fprint(w, pages[page-1])
}

// forgejoNotFound answers a route the fixture does not hold.
func forgejoNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprint(w, `{"message":"Not Found"}`)
}

// forgejoEntries renders one contents page of the given names.
func forgejoEntries(names ...string) string {
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
		Size int    `json:"size"`
	}
	out := make([]entry, 0, len(names))
	for _, name := range names {
		out = append(out, entry{Name: name, Path: name, Type: "file", Size: 12})
	}
	body, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// forgejoWidgets is the repository every fixture serves.
func forgejoWidgets() *forgejoState {
	return &forgejoState{
		project:  "acme/widgets",
		record:   `{"default_branch":"main","description":"Widget factory","private":false,"stars_count":3}`,
		branches: map[string]string{"main": forgejoSHA, "feature/x": forgejoSHA},
		tags: map[string]string{
			"v1": `{"name":"v1","commit":{"sha":"` + forgejoSHA + `"}}`,
			"v2": `{"name":"v2","commit":{"sha":"` + forgejoTagSHA + `","commit":{"sha":"` + forgejoSHA + `"}}}`,
		},
		commits: map[string]string{forgejoShort: forgejoSHA},
		files: map[string]string{
			"cmd/main.go": "package main\n\nfunc main() {}\r\n",
			"README.md":   "widgets\n",
		},
		dirs: map[string][]string{
			"": {`[{"name":"cmd","path":"cmd","type":"dir"},{"name":"README.md","path":"README.md","type":"file","size":8}]`},
			"cmd": {`[{"name":"main.go","path":"cmd/main.go","type":"file","size":27},
				{"name":"link","path":"cmd/link","type":"symlink","size":0},
				{"name":"sdk","path":"cmd/sdk","type":"submodule","size":0},
				{"name":"sub","path":"cmd/sub","type":"dir","size":0}]`},
			// A src link carries no shape of its own, so the contents route is what
			// tells a file from a directory.
			"cmd/main.go": {`{"name":"main.go","path":"cmd/main.go","type":"file","size":27}`},
		},
	}
}

// forgejoFixture serves one fixture deployment over TLS with a trusted cert, and
// returns the fetcher plus the entry that declares that origin.
func forgejoFixture(t *testing.T, kind Kind, token, source string, state *forgejoState) (*httptest.Server, *Fetcher, Entry) {
	t.Helper()
	srv := httptest.NewTLSServer(state)
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	guard, err := client.NewGuard(true, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Options{Timeout: 5 * time.Second, MaxBody: 1 << 20, Guard: guard, RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) }
	f := &Fetcher{Client: c, Archive: archive.New(t.TempDir()), Now: now}
	return srv, f, Entry{Kind: kind, Base: srv.URL, Token: token, Source: source}
}

// forgejoDocument reads one link through the seam, as a fetch would, but without
// the page guard, so the bytes can be compared exactly.
func forgejoDocument(t *testing.T, f *Fetcher, entry Entry, raw string) (content.Document, error) {
	t.Helper()
	h, ok := f.HostFor(entry.Kind)
	if !ok {
		t.Fatalf("%s is not a registered kind", entry.Kind)
	}
	link, ok := h.Parse(mustURL(t, raw), f.family(entry))
	if !ok {
		t.Fatalf("%s must parse as repository content", raw)
	}
	get := f.codeHostGet(h, entry)
	rev, err := h.Resolve(context.Background(), entry, link, get)
	if err != nil {
		return content.Document{}, err
	}
	doc, _, err := h.Read(context.Background(), entry, link, rev, get, 1<<20)
	return doc, err
}

func TestParseForgejoURL(t *testing.T) {
	t.Parallel()
	family := familyOf(Entry{Kind: KindForgejo, Base: "https://git.example.com"})
	cases := []struct {
		name string
		url  string
		want Link
		ok   bool
	}{
		{name: "root", url: "https://git.example.com/acme/widgets", want: Link{Project: "acme/widgets", Shape: ShapeRoot}, ok: true},
		{name: "root trailing slash", url: "https://git.example.com/acme/widgets/", want: Link{Project: "acme/widgets", Shape: ShapeRoot}, ok: true},
		{name: "clone url", url: "https://git.example.com/acme/widgets.git", want: Link{Project: "acme/widgets", Shape: ShapeRoot}, ok: true},
		{name: "src branch file", url: "https://git.example.com/acme/widgets/src/branch/main/cmd/main.go", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"main", "cmd", "main.go"}}, ok: true},
		{name: "src branch directory", url: "https://git.example.com/acme/widgets/src/branch/main/cmd", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"main", "cmd"}}, ok: true},
		{name: "src branch without a path", url: "https://git.example.com/acme/widgets/src/branch/main", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"main"}}, ok: true},
		{name: "src tag", url: "https://git.example.com/acme/widgets/src/tag/v1/a.md", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"v1", "a.md"}}, ok: true},
		{name: "src commit", url: "https://git.example.com/acme/widgets/src/commit/" + forgejoSHA, want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{forgejoSHA}}, ok: true},
		{name: "raw branch", url: "https://git.example.com/acme/widgets/raw/branch/main/a.md", want: Link{Project: "acme/widgets", Shape: ShapeRaw, RefPath: []string{"main", "a.md"}}, ok: true},
		{name: "raw tag", url: "https://git.example.com/acme/widgets/raw/tag/v1/a.md", want: Link{Project: "acme/widgets", Shape: ShapeRaw, RefPath: []string{"v1", "a.md"}}, ok: true},
		{name: "raw commit", url: "https://git.example.com/acme/widgets/raw/commit/" + forgejoSHA + "/a.md", want: Link{Project: "acme/widgets", Shape: ShapeRaw, RefPath: []string{forgejoSHA, "a.md"}}, ok: true},
		{name: "legacy raw", url: "https://git.example.com/acme/widgets/raw/main/a.md", want: Link{Project: "acme/widgets", Shape: ShapeRaw, RefPath: []string{"main", "a.md"}}, ok: true},
		{name: "slash-bearing ref stays unresolved", url: "https://git.example.com/acme/widgets/src/branch/feature/x/a.md", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"feature", "x", "a.md"}}, ok: true},
		{name: "escaped path decodes once", url: "https://git.example.com/acme/widgets/src/branch/main/dir%20name/a%2Bb.md", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"main", "dir name", "a+b.md"}}, ok: true},
		{name: "line anchor keeps the file whole", url: "https://git.example.com/acme/widgets/src/branch/main/a.md#L3-L9", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"main", "a.md"}, Anchor: "L3-L9"}, ok: true},
		{name: "one segment", url: "https://git.example.com/acme", ok: false},
		{name: "issues are pages", url: "https://git.example.com/acme/widgets/issues/42", ok: false},
		{name: "pulls are pages", url: "https://git.example.com/acme/widgets/pulls/42", ok: false},
		{name: "wiki is a page", url: "https://git.example.com/acme/widgets/wiki/Home", ok: false},
		{name: "commits are pages", url: "https://git.example.com/acme/widgets/commits/branch/main", ok: false},
		{name: "releases are pages", url: "https://git.example.com/acme/widgets/releases", ok: false},
		{name: "activity is a page", url: "https://git.example.com/acme/widgets/activity", ok: false},
		{name: "a site namespace", url: "https://git.example.com/explore/repos", ok: false},
		{name: "src without a ref space", url: "https://git.example.com/acme/widgets/src/main/a.md", ok: false},
		{name: "raw with a ref space and no path", url: "https://git.example.com/acme/widgets/raw/branch/main", ok: false},
		{name: "raw without a path", url: "https://git.example.com/acme/widgets/raw/main", ok: false},
		{name: "another scheme", url: "http://git.example.com/acme/widgets", ok: false},
		{name: "another host", url: "https://elsewhere.example.com/acme/widgets", ok: false},
		{name: "userinfo", url: "https://user:secret@git.example.com/acme/widgets", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := forgejoHost{kind: KindForgejo}.Parse(mustURL(t, tc.url), family)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			if got.Kind != KindForgejo || got.Base != family.Origin {
				t.Fatalf("link = %+v, want the forgejo origin", got)
			}
			if got.Project != tc.want.Project || got.Shape != tc.want.Shape {
				t.Fatalf("link = %+v, want %+v", got, tc.want)
			}
			if strings.Join(got.RefPath, "/") != strings.Join(tc.want.RefPath, "/") {
				t.Fatalf("refpath = %v, want %v", got.RefPath, tc.want.RefPath)
			}
			if got.Anchor != tc.want.Anchor {
				t.Fatalf("anchor = %q, want %q", got.Anchor, tc.want.Anchor)
			}
		})
	}
}

func TestForgejoFileIsVerbatim(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindForgejo, "sentinel-forgejo", "JGET_FORGEJO_TOKEN", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/branch/main/cmd/main.go")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	body := state.files["cmd/main.go"]
	if doc.Markdown != "```go\n"+body+"```" {
		t.Fatalf("markdown = %q, want one fenced go block around the bytes", doc.Markdown)
	}
	if string(doc.SourceMarkup) != body {
		t.Fatalf("source markup = %q, want the bytes as they arrived", doc.SourceMarkup)
	}
	if doc.Provider != "forgejo" || doc.Meta["commit"] != forgejoSHA || doc.Meta["kind"] != "blob" {
		t.Fatalf("document = %q %+v", doc.Provider, doc.Meta)
	}
	want := "/api/v1/repos/acme/widgets/raw/cmd/main.go?ref=" + forgejoSHA
	if !forgejoSaw(state, want) {
		t.Fatalf("the bytes must be read at the resolved commit: %v", state.seen)
	}
}

func TestForgejoDirectoryListing(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/branch/main/cmd")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{
		"# acme/widgets", "Path: `cmd`", "| `sub/` | dir |",
		"| `link` | symlink |", "| `sdk` | submodule |", "| `main.go` | file | 27 B |",
	} {
		if !strings.Contains(doc.Markdown, want) {
			t.Fatalf("listing %q misses %q", doc.Markdown, want)
		}
	}
	if strings.Index(doc.Markdown, "`sub/`") > strings.Index(doc.Markdown, "`main.go`") {
		t.Fatal("directories must come first")
	}
	if !forgejoSaw(state, "/api/v1/repos/acme/widgets/contents/cmd?limit=50&page=1&ref="+forgejoSHA) {
		t.Fatalf("the listing must address the commit: %v", state.seen)
	}
}

func TestForgejoListingFollowsEveryPage(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	page := make([]string, 0, forgejoPageSize)
	for i := range forgejoPageSize {
		page = append(page, fmt.Sprintf("f%03d", i))
	}
	state.dirs["big"] = []string{forgejoEntries(page...), forgejoEntries("f050", "f051", "f052")}
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/branch/main/big")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for i := range 53 {
		name := fmt.Sprintf("`f%03d`", i)
		if !strings.Contains(doc.Markdown, name) {
			t.Fatalf("listing misses the entry %s from page %d", name, i/forgejoPageSize+1)
		}
	}
	if pages := forgejoContentsRequests(state, "big"); pages != 2 {
		t.Fatalf("contents requests = %d, want one per page and no more", pages)
	}
}

// TestForgejoListingTrustsTotalCount covers a server that caps the page size below
// the requested one: the declared total is what ends the listing.
func TestForgejoListingTrustsTotalCount(t *testing.T) {
	t.Parallel()
	const total = 250
	state := forgejoWidgets()
	state.total = total
	var pages []string
	for start := 0; start < total; start += 20 {
		names := make([]string, 0, 20)
		for i := start; i < start+20 && i < total; i++ {
			names = append(names, fmt.Sprintf("f%03d", i))
		}
		pages = append(pages, forgejoEntries(names...))
	}
	state.dirs["big"] = pages
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/branch/main/big")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(doc.Markdown, "`f249`") {
		t.Fatalf("listing misses the last entry of %d", total)
	}
	if !strings.Contains(doc.Markdown, "`f240`") || strings.Contains(doc.Markdown, "`f250`") {
		t.Fatalf("listing is not exactly the declared %d entries", total)
	}
	if got := forgejoContentsRequests(state, "big"); got != len(pages) {
		t.Fatalf("contents requests = %d, want one per page of %d", got, len(pages))
	}
	if len(doc.Warnings) != 0 {
		t.Fatalf("warnings = %v, want none for a complete listing", doc.Warnings)
	}
}

// TestForgejoListingCapWarns covers a listing the page cap cuts short: the
// document says so instead of answering a partial listing quietly.
func TestForgejoListingCapWarns(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	names := make([]string, 0, forgejoPageSize)
	for i := range forgejoPageSize {
		names = append(names, fmt.Sprintf("f%03d", i))
	}
	pages := make([]string, forgejoMaxPages)
	for i := range pages {
		pages[i] = forgejoEntries(names...)
	}
	state.dirs["huge"] = pages
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/branch/main/huge")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got := forgejoContentsRequests(state, "huge"); got != forgejoMaxPages {
		t.Fatalf("contents requests = %d, want the %d page cap", got, forgejoMaxPages)
	}
	if !strings.Contains(strings.Join(doc.Warnings, " "), "page cap") {
		t.Fatalf("warnings = %v, want the page cap notice", doc.Warnings)
	}
}

// TestForgejoCommitIDNeedsOneRequest covers the shortcut: a link that carries a
// full commit id resolves without asking any route about the ref.
func TestForgejoCommitIDNeedsOneRequest(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/commit/"+forgejoSHA+"/cmd")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if doc.Meta["commit"] != forgejoSHA {
		t.Fatalf("commit = %q, want the commit the link named", doc.Meta["commit"])
	}
	if len(state.seen) != 1 || !forgejoSaw(state, "/api/v1/repos/acme/widgets/contents/cmd?limit=50&page=1&ref="+forgejoSHA) {
		t.Fatalf("requests = %v, want one contents request at the named commit", state.seen)
	}
}

// TestForgejoBrokenJSONNamesItsKind covers the body an interface answers with the
// wrong content: the message names forgejo, the kind the entry declared.
func TestForgejoBrokenJSONNamesItsKind(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	state.record = "{"
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	_, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets")
	if errs.CodeOf(err) != errs.Unreadable {
		t.Fatalf("code = %v, want unreadable (%v)", errs.CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "forgejo") || strings.Contains(err.Error(), "github") {
		t.Fatalf("message = %q, want forgejo and no github", err)
	}
}

func TestForgejoRoot(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindGitea, "", "anonymous", state)
	doc, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{"Widget factory", "Default branch: `main`", "| `cmd/` | dir |", "## README", "widgets"} {
		if !strings.Contains(doc.Markdown, want) {
			t.Fatalf("root %q misses %q", doc.Markdown, want)
		}
	}
	if doc.Provider != "gitea" {
		t.Fatalf("provider = %q, want the kind the entry declared", doc.Provider)
	}
	if !forgejoSaw(state, "/api/v1/repos/acme/widgets/raw/README.md?ref="+forgejoSHA) {
		t.Fatalf("the README must be read at the commit: %v", state.seen)
	}
}

func TestForgejoRefResolution(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		link string
		ref  string
		segs int
		seen string
	}{
		{
			name: "branch",
			link: "/acme/widgets/src/branch/main/cmd/main.go",
			ref:  "main", segs: 1,
			seen: "/api/v1/repos/acme/widgets/branches/main",
		},
		{
			name: "slash-bearing branch takes the longest prefix",
			link: "/acme/widgets/src/branch/feature/x/cmd/main.go",
			ref:  "feature/x", segs: 2,
			seen: "/api/v1/repos/acme/widgets/branches/feature%2Fx",
		},
		{
			name: "tag",
			link: "/acme/widgets/src/tag/v1/cmd/main.go",
			ref:  "v1", segs: 1,
			seen: "/api/v1/repos/acme/widgets/tags/v1",
		},
		{
			name: "annotated tag is dereferenced to its commit",
			link: "/acme/widgets/src/tag/v2/cmd/main.go",
			ref:  "v2", segs: 1,
			seen: "/api/v1/repos/acme/widgets/tags/v2",
		},
		{
			name: "short commit id goes to the commit route",
			link: "/acme/widgets/src/commit/" + forgejoShort + "/cmd/main.go",
			ref:  forgejoShort, segs: 1,
			seen: "/api/v1/repos/acme/widgets/git/commits/" + forgejoShort,
		},
		{
			name: "raw link keeps its legacy shape",
			link: "/acme/widgets/raw/main/cmd/main.go",
			ref:  "main", segs: 1,
			seen: "/api/v1/repos/acme/widgets/branches/main",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := forgejoWidgets()
			srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
			h, _ := f.HostFor(entry.Kind)
			link, ok := h.Parse(mustURL(t, srv.URL+tc.link), f.family(entry))
			if !ok {
				t.Fatalf("%s must parse", tc.link)
			}
			rev, err := h.Resolve(context.Background(), entry, link, f.codeHostGet(h, entry))
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if rev.Commit != forgejoSHA || rev.Ref != tc.ref || rev.Segments != tc.segs || rev.Default {
				t.Fatalf("resolved = %+v, want %s at %d segments", rev, tc.ref, tc.segs)
			}
			if !forgejoSaw(state, tc.seen) {
				t.Fatalf("resolution missed %s: %v", tc.seen, state.seen)
			}
		})
	}
}

func TestForgejoDefaultBranchWithoutARef(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	h, _ := f.HostFor(entry.Kind)
	link, ok := h.Parse(mustURL(t, srv.URL+"/acme/widgets"), f.family(entry))
	if !ok {
		t.Fatal("the root link must parse")
	}
	rev, err := h.Resolve(context.Background(), entry, link, f.codeHostGet(h, entry))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if rev.Commit != forgejoSHA || rev.Ref != "main" || !rev.Default || rev.Segments != 0 {
		t.Fatalf("resolved = %+v, want the default branch commit", rev)
	}
}

func TestForgejoUnknownRefIsNotFound(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindForgejo, "", "anonymous", state)
	_, err := forgejoDocument(t, f, entry, srv.URL+"/acme/widgets/src/branch/nope/cmd/main.go")
	if errs.CodeOf(err) != errs.NotFound {
		t.Fatalf("code = %v, want not-found (%v)", errs.CodeOf(err), err)
	}
}

func TestForgejoRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		header map[string]string
		token  string
		code   errs.Code
		want   string
	}{
		{
			name: "missing repository", status: http.StatusNotFound, token: "sentinel-forgejo",
			code: errs.NotFound, want: "or not visible to credential JGET_FORGEJO_TOKEN",
		},
		{
			name: "missing repository without a token", status: http.StatusNotFound,
			code: errs.NotFound, want: "the forgejo entry carries no token",
		},
		{
			name: "rejected credential", status: http.StatusUnauthorized, token: "sentinel-forgejo",
			code: errs.Auth, want: "JGET_FORGEJO_TOKEN",
		},
		{
			name: "credential required", status: http.StatusUnauthorized,
			code: errs.Auth, want: "anonymous",
		},
		{
			name: "quota exhausted", status: http.StatusTooManyRequests,
			header: map[string]string{"X-RateLimit-Remaining": "0", "Retry-After": "60"},
			token:  "sentinel-forgejo", code: errs.Busy, want: "forgejo quota exhausted for JGET_FORGEJO_TOKEN",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := forgejoWidgets()
			state.refuse, state.header = tc.status, tc.header
			srv, f, entry := forgejoFixture(t, KindForgejo, tc.token, forgejoSource(tc.token), state)
			_, err := f.Fetch(context.Background(), Options{
				URL: srv.URL + "/acme/widgets/src/branch/main/cmd/main.go", ArchiveOn: true, CredFP: "fp",
				CodeHosts: []Entry{entry},
			})
			if errs.CodeOf(err) != tc.code {
				t.Fatalf("code = %v, want %v (%v)", errs.CodeOf(err), tc.code, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("message = %q, want %q", err.Error(), tc.want)
			}
			if strings.Contains(err.Error(), "sentinel-forgejo") {
				t.Fatal("a refusal must never carry the token")
			}
			if entries := forgejoArchived(t, f); entries != 0 {
				t.Fatalf("archive holds %d entries, want none after a refusal", entries)
			}
		})
	}
}

func TestForgejoKindsShareImplementationNotEntry(t *testing.T) {
	t.Parallel()
	if a, b := (forgejoHost{kind: KindForgejo}), (forgejoHost{kind: KindGitea}); reflect.TypeOf(a) != reflect.TypeOf(b) {
		t.Fatalf("kinds %s and %s must share one implementation", a.Kind(), b.Kind())
	}
	alphaState, betaState := forgejoWidgets(), forgejoWidgets()
	alpha, ff, alphaEntry := forgejoFixture(t, KindForgejo, "alpha-token", "JGET_ALPHA_TOKEN", alphaState)
	beta, fg, betaEntry := forgejoFixture(t, KindGitea, "beta-token", "JGET_BETA_TOKEN", betaState)

	alphaDoc, err := ff.Fetch(context.Background(), Options{
		URL: alpha.URL + "/acme/widgets/src/branch/main/cmd/main.go", ArchiveOn: true, CredFP: "fp",
		CodeHosts: []Entry{alphaEntry},
	})
	if err != nil {
		t.Fatalf("forgejo read: %v", err)
	}
	betaDoc, err := fg.Fetch(context.Background(), Options{
		URL: beta.URL + "/acme/widgets/src/branch/main/cmd/main.go", ArchiveOn: true, CredFP: "fp",
		CodeHosts: []Entry{betaEntry},
	})
	if err != nil {
		t.Fatalf("gitea read: %v", err)
	}
	if alphaDoc.Envelope.Provider != "forgejo" || betaDoc.Envelope.Provider != "gitea" {
		t.Fatalf("providers = %q %q, want one per kind", alphaDoc.Envelope.Provider, betaDoc.Envelope.Provider)
	}
	for _, got := range alphaState.auth {
		if got != "token alpha-token" {
			t.Fatalf("forgejo Authorization = %q, want its own token", got)
		}
	}
	for _, got := range betaState.auth {
		if got != "token beta-token" {
			t.Fatalf("gitea Authorization = %q, want its own token on its own origin", got)
		}
	}
}

func TestForgejoRefusalNamesItsOwnSource(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	state.refuse = http.StatusUnauthorized
	srv, f, entry := forgejoFixture(t, KindGitea, "beta-token", "JGET_BETA_TOKEN", state)
	_, err := f.Fetch(context.Background(), Options{
		URL: srv.URL + "/acme/widgets/src/branch/main/cmd/main.go", ArchiveOn: true, CredFP: "fp",
		CodeHosts: []Entry{entry},
	})
	if err == nil {
		t.Fatal("a refused read must not answer a document")
	}
	if !strings.Contains(err.Error(), "JGET_BETA_TOKEN") || !strings.Contains(err.Error(), "gitea") {
		t.Fatalf("message = %q, want the entry's own kind and source label", err.Error())
	}
	if strings.Contains(err.Error(), "beta-token") || strings.Contains(err.Error(), "JGET_ALPHA_TOKEN") {
		t.Fatal("a refusal must carry no token and no foreign label")
	}
}

func TestForgejoTokenReachesNoOutput(t *testing.T) {
	t.Parallel()
	state := forgejoWidgets()
	srv, f, entry := forgejoFixture(t, KindForgejo, forgejoSentinel, "JGET_FORGEJO_TOKEN", state)
	res, err := f.Fetch(context.Background(), Options{
		URL: srv.URL + "/acme/widgets", ArchiveOn: true, CredFP: "fp", CodeHosts: []Entry{entry},
	})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	sent := 0
	for _, got := range state.auth {
		if got == "token "+forgejoSentinel {
			sent++
		}
	}
	if sent == 0 {
		t.Fatal("the fixture saw no token, so this test proves nothing")
	}
	envelope, err := json.Marshal(res.Envelope)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(res.Document.Meta)
	if err != nil {
		t.Fatal(err)
	}
	forgejoNoToken(t, "the envelope", envelope)
	forgejoNoToken(t, "the document", []byte(res.Document.Markdown))
	forgejoNoToken(t, "the document title", []byte(res.Document.Title))
	forgejoNoToken(t, "the document meta", meta)

	refused := forgejoWidgets()
	refused.refuse = http.StatusUnauthorized
	refusedSrv, refusedFetcher, refusedEntry := forgejoFixture(t, KindForgejo, forgejoSentinel, "JGET_FORGEJO_TOKEN", refused)
	_, err = refusedFetcher.Fetch(context.Background(), Options{
		URL: refusedSrv.URL + "/acme/widgets", ArchiveOn: true, CredFP: "fp", CodeHosts: []Entry{refusedEntry},
	})
	if err == nil {
		t.Fatal("the refused read must fail")
	}
	forgejoNoToken(t, "the error", []byte(err.Error()))

	if err := f.Archive.Walk(func(stored archive.Entry, versions []archive.Version) error {
		forgejoNoToken(t, "an archive key", []byte(stored.Dir+stored.Key+stored.URL+stored.Cred))
		for _, version := range versions {
			record, err := json.Marshal(version.Meta)
			if err != nil {
				return err
			}
			forgejoNoToken(t, "an archive record", record)
			markdown, err := f.Archive.Markdown(stored, version.Name)
			if err != nil {
				return err
			}
			forgejoNoToken(t, "an archive rendition", markdown)
			raw, err := f.Archive.Raw(stored, version.Name)
			if err != nil {
				return err
			}
			forgejoNoToken(t, "an archive body", raw)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk: %v", err)
	}
}

// forgejoNoToken fails when a payload carries the sentinel, naming the place only.
func forgejoNoToken(t *testing.T, place string, payload []byte) {
	t.Helper()
	if bytes.Contains(payload, []byte(forgejoSentinel)) {
		t.Fatalf("the token reached %s", place)
	}
}

// forgejoSource is the label an entry with this token carries: a fixture without
// a token answers anonymously, so its source label is empty.
func forgejoSource(token string) string {
	if token == "" {
		return ""
	}
	return "JGET_FORGEJO_TOKEN"
}

// forgejoSaw reports whether the fixture answered a request URI.
func forgejoSaw(state *forgejoState, uri string) bool {
	for _, seen := range state.seen {
		if seen == uri {
			return true
		}
	}
	return false
}

// forgejoContentsRequests counts the contents requests of one directory.
func forgejoContentsRequests(state *forgejoState, dir string) int {
	count := 0
	for _, seen := range state.seen {
		if strings.HasPrefix(seen, "/api/v1/repos/acme/widgets/contents/"+dir+"?") {
			count++
		}
	}
	return count
}

// forgejoArchived counts the archive entries of one fetcher.
func forgejoArchived(t *testing.T, f *Fetcher) int {
	t.Helper()
	count := 0
	if err := f.Archive.Walk(func(archive.Entry, []archive.Version) error {
		count++
		return nil
	}); err != nil {
		t.Fatalf("walk: %v", err)
	}
	return count
}
