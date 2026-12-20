package fetch

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// gitlabTestEntry is the declaration the fixture host stands for.
var gitlabTestEntry = Entry{Kind: KindGitLab, Base: "https://gitlab.test"}

// gitlabTestFamily is the origin set of the fixture deployment.
func gitlabTestFamily() Family { return familyOf(gitlabTestEntry) }

// gitlabLink parses one fixture URL of the fixture deployment.
func gitlabLink(t *testing.T, raw string) Link {
	t.Helper()
	link, ok := gitlabHost{}.Parse(mustURL(t, raw), gitlabTestFamily())
	if !ok {
		t.Fatalf("%s must parse as gitlab repository content", raw)
	}
	return link
}

// gitlabAnswer is one fixture reply.
func gitlabAnswer(body string, status int) *client.Response {
	return &client.Response{
		Status: status,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   []byte(body),
	}
}

// gitlabJSON answers one JSON body, or 404 when the fixture holds none.
func gitlabJSON(body string) *client.Response {
	if body == "" {
		return gitlabAnswer(`{"message":"404 Not Found"}`, http.StatusNotFound)
	}
	return gitlabAnswer(body, http.StatusOK)
}

// gitlabFixtureEntry is one entry a fixture tree page holds.
type gitlabFixtureEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size,omitempty"`
}

// gitlabTreeJSON renders one tree page.
func gitlabTreeJSON(entries []gitlabFixtureEntry) string {
	body, err := json.Marshal(entries)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// gitlabSite answers one repository read without a network.
type gitlabSite struct {
	projects map[string]string            // full project path -> project JSON
	commits  map[string]string            // ref name -> commit id
	tree     map[string]map[string]string // path -> page -> one tree page
	next     map[string]map[string]string // path -> page -> the page that follows
	files    map[string]string            // path inside the repository -> bytes
	calls    []string
}

// get is the Get the read runs against.
func (s *gitlabSite) get(_ context.Context, u *url.URL, _ string) (*client.Response, error) {
	s.calls = append(s.calls, u.EscapedPath()+"?"+u.RawQuery)
	resp := s.route(u)
	resp.FinalURL = u
	if refusal := classifyRefusal(resp, gitlabTestEntry); refusal != nil {
		return nil, refusal.AsError()
	}
	return resp, nil
}

// serve is the fixture as an HTTP handler, so a read can run through a client.
func (s *gitlabSite) serve(w http.ResponseWriter, r *http.Request) {
	s.calls = append(s.calls, r.URL.EscapedPath()+"?"+r.URL.RawQuery)
	resp := s.route(r.URL)
	for name, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(resp.Status)
	_, _ = w.Write(resp.Body)
}

// route answers one request, addresses it the way the interface does.
func (s *gitlabSite) route(u *url.URL) *client.Response {
	segs := pathSegments(u.EscapedPath())
	if len(segs) < 4 || segs[2] != "projects" {
		return gitlabJSON("")
	}
	project := segs[3]
	switch {
	case len(segs) == 4:
		return gitlabJSON(s.projects[project])
	case len(segs) == 6 && segs[5] == "tree":
		return s.treePage(u)
	case len(segs) == 7 && segs[5] == "commits":
		if commit, ok := s.commits[segs[6]]; ok {
			return gitlabJSON(`{"id":"` + commit + `"}`)
		}
	case len(segs) > 7 && segs[5] == "files" && segs[len(segs)-1] == "raw":
		if body, ok := s.files[strings.Join(segs[6:len(segs)-1], "/")]; ok {
			return &client.Response{
				Status: http.StatusOK,
				Header: http.Header{"Content-Type": {"text/plain"}},
				Body:   []byte(body),
			}
		}
	}
	return gitlabJSON("")
}

// treePage answers one page of a listing, naming the page that follows it.
func (s *gitlabSite) treePage(u *url.URL) *client.Response {
	path, page := u.Query().Get("path"), u.Query().Get("page")
	body, ok := s.tree[path][page]
	if !ok {
		return gitlabJSON("")
	}
	resp := gitlabAnswer(body, http.StatusOK)
	if next := s.next[path][page]; next != "" {
		resp.Header.Set("x-next-page", next)
	}
	return resp
}

// gitlabFixture is the repository the read table reads.
func gitlabFixture() *gitlabSite {
	return &gitlabSite{
		projects: map[string]string{
			"group/proj":     `{"path_with_namespace":"group/proj","default_branch":"trunk","description":"A widget factory"}`,
			"group/sub/proj": `{"path_with_namespace":"group/sub/proj","default_branch":"trunk","description":"A subgroup factory"}`,
		},
		commits: map[string]string{"main": sha, "trunk": sha, "feature/x": sha, "v1.0": sha},
		tree: map[string]map[string]string{
			"": {"": gitlabTreeJSON([]gitlabFixtureEntry{
				{Name: "cmd", Type: "tree"},
				{Name: "docs", Type: "tree"},
				{Name: ".gitmodules", Type: "blob", Size: 12},
				{Name: "main.go", Type: "blob", Size: 2048},
				{Name: "README.md", Type: "blob", Size: 16},
				{Name: "vendor", Type: "commit"},
			})},
			"cmd": {"": gitlabTreeJSON([]gitlabFixtureEntry{
				{Name: "main.go", Type: "blob", Size: 34},
				{Name: "vendor", Type: "commit"},
				{Name: "link", Type: "blob", Size: 9},
			})},
			"cmd/main.go": {"": gitlabTreeJSON([]gitlabFixtureEntry{
				{Name: "main.go", Type: "blob", Size: 34},
			})},
		},
		next: map[string]map[string]string{},
		files: map[string]string{
			"README.md":   "Widget factory.\n",
			"cmd/main.go": "package main\n\nfunc main() {}\n",
		},
	}
}

// gitlabReadFixture parses, resolves and reads one fixture URL.
func gitlabReadFixture(t *testing.T, site *gitlabSite, raw string, limit int64) (content.Document, error) {
	t.Helper()
	r := gitlabReadOf(gitlabTestFamily(), gitlabLink(t, raw), site.get)
	rev, err := r.resolve(context.Background())
	if err != nil {
		return content.Document{}, err
	}
	doc, _, err := r.read(context.Background(), rev, limit)
	return doc, err
}

// gitlabRows counts the table rows of a listing document.
func gitlabRows(markdown string) int {
	rows := 0
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "| `") {
			rows++
		}
	}
	return rows
}

// TestParseGitLabRepo covers the URL grammar: the marked shapes, the legacy ones,
// and every page shape the parser must leave to the page path.
func TestParseGitLabRepo(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		url     string
		project string
		shape   Shape
		refPath string
		tail    string
		anchor  string
		ok      bool
	}{
		{name: "root without a marker", url: "https://gitlab.test/group/proj", shape: ShapeRoot, tail: "group/proj", ok: true},
		{name: "subgroup root without a marker", url: "https://gitlab.test/group/sub/proj", shape: ShapeRoot, tail: "group/sub/proj", ok: true},
		{name: "root with the marker", url: "https://gitlab.test/group/sub/proj/-/", project: "group/sub/proj", shape: ShapeRoot, ok: true},
		{name: "file", url: "https://gitlab.test/group/proj/-/blob/main/docs/a.md", project: "group/proj", shape: ShapeFile, refPath: "main/docs/a.md", ok: true},
		{name: "tree", url: "https://gitlab.test/group/proj/-/tree/main/docs", project: "group/proj", shape: ShapeTree, refPath: "main/docs", ok: true},
		{name: "raw", url: "https://gitlab.test/group/proj/-/raw/main/a.md", project: "group/proj", shape: ShapeRaw, refPath: "main/a.md", ok: true},
		{name: "subgroup file", url: "https://gitlab.test/group/sub/proj/-/blob/main/a.md", project: "group/sub/proj", shape: ShapeFile, refPath: "main/a.md", ok: true},
		{name: "a tail that ends on the ref is a tree", url: "https://gitlab.test/group/proj/-/blob/main", project: "group/proj", shape: ShapeTree, refPath: "main", ok: true},
		{name: "legacy tree", url: "https://gitlab.test/group/proj/tree/main/docs", project: "group/proj", shape: ShapeTree, refPath: "main/docs", ok: true},
		{name: "legacy raw", url: "https://gitlab.test/group/proj/raw/main/a.md", project: "group/proj", shape: ShapeRaw, refPath: "main/a.md", ok: true},
		{name: "legacy subgroup is left to the probe", url: "https://gitlab.test/group/sub/proj/tree/main/x", shape: ShapeRoot, tail: "group/sub/proj/tree/main/x", ok: true},
		{name: "escaped path decodes once", url: "https://gitlab.test/group/proj/-/blob/main/dir%20name/a%2Bb.md", project: "group/proj", shape: ShapeFile, refPath: "main/dir name/a+b.md", ok: true},
		{name: "trailing slash", url: "https://gitlab.test/group/proj/-/tree/main/docs/", project: "group/proj", shape: ShapeTree, refPath: "main/docs", ok: true},
		{name: "line anchor keeps the file whole", url: "https://gitlab.test/group/proj/-/blob/main/a.md#L10-L20", project: "group/proj", shape: ShapeFile, refPath: "main/a.md", anchor: "L10-L20", ok: true},
		{name: "issues are pages", url: "https://gitlab.test/group/proj/-/issues/12"},
		{name: "a markerless issue is a page", url: "https://gitlab.test/group/proj/issues/12"},
		{name: "a markerless issue list is a page", url: "https://gitlab.test/group/proj/issues"},
		{name: "markerless merge requests are pages", url: "https://gitlab.test/group/proj/merge_requests/7"},
		{name: "markerless wikis are pages", url: "https://gitlab.test/group/proj/wikis/home"},
		{name: "markerless commits are pages", url: "https://gitlab.test/group/proj/commits/main"},
		{name: "markerless tags are pages", url: "https://gitlab.test/group/proj/tags/v1.0"},
		{name: "markerless activity is a page", url: "https://gitlab.test/group/proj/activity"},
		{name: "markerless snippets are pages", url: "https://gitlab.test/group/proj/snippets/3"},
		{name: "markerless boards are pages", url: "https://gitlab.test/group/proj/boards/1"},
		{name: "markerless pipelines are pages", url: "https://gitlab.test/group/proj/pipelines"},
		{name: "markerless releases are pages", url: "https://gitlab.test/group/proj/releases"},
		{name: "markerless branches are pages", url: "https://gitlab.test/group/proj/branches"},
		{name: "markerless settings are pages", url: "https://gitlab.test/group/proj/settings/ci_cd"},
		{name: "a subgroup page is a page", url: "https://gitlab.test/group/sub/proj/issues/12"},
		{name: "explore is a site namespace", url: "https://gitlab.test/explore/projects"},
		{name: "users is a site namespace", url: "https://gitlab.test/users/alice"},
		{name: "groups is a site namespace", url: "https://gitlab.test/groups/team/proj"},
		{name: "admin is a site namespace", url: "https://gitlab.test/admin/users"},
		{name: "dashboard is a site namespace", url: "https://gitlab.test/dashboard/projects"},
		{name: "help is a site namespace", url: "https://gitlab.test/help/user/index"},
		{name: "a clone url of a subgroup is a page", url: "https://gitlab.test/group/sub/proj.git"},
		{name: "merge requests are pages", url: "https://gitlab.test/group/proj/-/merge_requests/7"},
		{name: "wikis are pages", url: "https://gitlab.test/group/proj/-/wikis/home"},
		{name: "commits are pages", url: "https://gitlab.test/group/proj/-/commits/main"},
		{name: "tags are pages", url: "https://gitlab.test/group/proj/-/tags/v1.0"},
		{name: "blame is a page", url: "https://gitlab.test/group/proj/-/blame/main/a.md"},
		{name: "a clone url is a page", url: "https://gitlab.test/group/proj.git"},
		{name: "a marker before the project", url: "https://gitlab.test/-/tree/main"},
		{name: "one segment", url: "https://gitlab.test/group"},
		{name: "another scheme", url: "http://gitlab.test/group/proj"},
		{name: "another host", url: "https://example.com/group/proj"},
		{name: "userinfo", url: "https://user:secret@gitlab.test/group/proj"},
		{name: "another port", url: "https://gitlab.test:8443/group/proj"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := gitlabHost{}.Parse(mustURL(t, tc.url), gitlabTestFamily())
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (%+v)", ok, tc.ok, got)
			}
			if !ok {
				return
			}
			if got.Kind != KindGitLab || got.Project != tc.project || got.Shape != tc.shape {
				t.Fatalf("link = %+v, want project %q shape %q", got, tc.project, tc.shape)
			}
			if join := strings.Join(got.RefPath, "/"); join != tc.refPath {
				t.Fatalf("refpath = %q, want %q", join, tc.refPath)
			}
			if join := strings.Join(got.Tail, "/"); join != tc.tail {
				t.Fatalf("tail = %q, want %q", join, tc.tail)
			}
			if got.Anchor != tc.anchor {
				t.Fatalf("anchor = %q, want %q", got.Anchor, tc.anchor)
			}
		})
	}
}

// TestResolveGitLabRevision covers ref resolution: a branch, a tag, a slash in a
// branch name, a commit id, the default branch and the markerless probe.
func TestResolveGitLabRevision(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		url     string
		want    Revision
		calls   int
		code    errs.Code
		wantMsg string
	}{
		{
			name:  "named branch",
			url:   "https://gitlab.test/group/proj/-/blob/main/a.md",
			want:  Revision{Commit: sha, Ref: "main", Segments: 1},
			calls: 2, // main/a.md, then main
		},
		{
			name:  "slash-bearing branch takes the longest prefix",
			url:   "https://gitlab.test/group/proj/-/blob/feature/x/a.md",
			want:  Revision{Commit: sha, Ref: "feature/x", Segments: 2},
			calls: 2,
		},
		{
			name:  "tag answers the same lookup",
			url:   "https://gitlab.test/group/proj/-/blob/v1.0/a.md",
			want:  Revision{Commit: sha, Ref: "v1.0", Segments: 1},
			calls: 2,
		},
		{
			name: "full commit id needs no request",
			url:  "https://gitlab.test/group/proj/-/blob/" + sha + "/a.md",
			want: Revision{Commit: sha, Ref: sha, Segments: 1},
		},
		{
			name:  "default branch of a marked root",
			url:   "https://gitlab.test/group/sub/proj/-/",
			want:  Revision{Commit: sha, Ref: "trunk", Default: true},
			calls: 2, // project record, then the commit of its default branch
		},
		{
			name:  "subgroup project is one encoded path",
			url:   "https://gitlab.test/group/sub/proj/-/blob/main/a.md",
			want:  Revision{Commit: sha, Ref: "main", Segments: 1},
			calls: 2,
		},
		{
			name:  "markerless root probes once",
			url:   "https://gitlab.test/group/sub/proj",
			want:  Revision{Commit: sha, Ref: "trunk", Default: true},
			calls: 2, // the probe answers the project and its default branch
		},
		{
			name:  "markerless path probes per candidate",
			url:   "https://gitlab.test/group/sub/proj/tree/main/cmd",
			want:  Revision{Commit: sha, Ref: "main", Segments: 1},
			calls: 6, // four split candidates, then main/cmd and main
		},
		{
			name:    "markerless unknown project is missing",
			url:     "https://gitlab.test/nope/nothing",
			calls:   1,
			code:    errs.NotFound,
			wantMsg: "no project",
		},
		{
			name:  "unknown ref is not found",
			url:   "https://gitlab.test/group/proj/-/blob/nope/a.md",
			calls: 2,
			code:  errs.NotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			site := gitlabFixture()
			r := gitlabReadOf(gitlabTestFamily(), gitlabLink(t, tc.url), site.get)
			got, err := r.resolve(context.Background())
			switch {
			case tc.code != 0:
				if errs.CodeOf(err) != tc.code {
					t.Fatalf("code = %v, want %v (%v)", errs.CodeOf(err), tc.code, err)
				}
				if tc.wantMsg != "" && !strings.Contains(err.Error(), tc.wantMsg) {
					t.Fatalf("message = %q, want it to name %q", err, tc.wantMsg)
				}
			case err != nil:
				t.Fatalf("resolve: %v", err)
			case got != tc.want:
				t.Fatalf("resolved = %+v, want %+v", got, tc.want)
			}
			if len(site.calls) != tc.calls {
				t.Fatalf("calls = %d %v, want %d", len(site.calls), site.calls, tc.calls)
			}
		})
	}
}

// TestResolveGitLabEncodesTheProject proves a subgroup reaches the interface as
// one URL-encoded path.
func TestResolveGitLabEncodesTheProject(t *testing.T) {
	t.Parallel()
	site := gitlabFixture()
	r := gitlabReadOf(gitlabTestFamily(), gitlabLink(t, "https://gitlab.test/group/sub/proj/-/blob/main/a.md"), site.get)
	if _, err := r.resolve(context.Background()); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !strings.Contains(site.calls[len(site.calls)-1], "/projects/group%2Fsub%2Fproj/repository/commits/main") {
		t.Fatalf("calls = %v, want one encoded subgroup project", site.calls)
	}
}

// TestGitLabBrokenJSONNamesItsKind covers the body an interface answers with the
// wrong content: the message names gitlab, the kind the entry declared.
func TestGitLabBrokenJSONNamesItsKind(t *testing.T) {
	t.Parallel()
	site := gitlabFixture()
	site.projects["group/proj"] = "{"
	_, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-", 1<<20)
	if errs.CodeOf(err) != errs.Unreadable {
		t.Fatalf("code = %v, want unreadable (%v)", errs.CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "gitlab") || strings.Contains(err.Error(), "github") {
		t.Fatalf("message = %q, want gitlab and no github", err)
	}
}

// TestGitLabReadFileIsVerbatim covers FR-002: the bytes come from the file route,
// fenced, and address the resolved commit.
func TestGitLabReadFileIsVerbatim(t *testing.T) {
	t.Parallel()
	body := "package main\n\nfunc main() {}\r\n"
	site := gitlabFixture()
	site.files["cmd/main.go"] = body
	doc, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/blob/main/cmd/main.go", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if doc.Markdown != "```go\n"+body+"```" {
		t.Fatalf("markdown = %q, want one fenced go block around the bytes", doc.Markdown)
	}
	if string(doc.SourceMarkup) != body {
		t.Fatal("the guard must read the file bytes")
	}
	if doc.Provider != "gitlab" || doc.SiteName != "GitLab" {
		t.Fatalf("document identity = %q %q, want gitlab", doc.Provider, doc.SiteName)
	}
	if doc.Meta["commit"] != sha || doc.Meta["kind"] != "blob" || doc.Meta["repo"] != "group/proj" {
		t.Fatalf("meta = %+v", doc.Meta)
	}
	last := site.calls[len(site.calls)-1]
	if !strings.Contains(last, "/files/cmd%2Fmain.go/raw?ref="+sha) {
		t.Fatalf("file request = %q, want the file route at the resolved commit", last)
	}
}

// TestGitLabReadListingFollowsPages covers FR-003: a directory answers in full by
// following x-next-page until the header is empty.
func TestGitLabReadListingFollowsPages(t *testing.T) {
	t.Parallel()
	first := make([]gitlabFixtureEntry, 0, 100)
	for i := 0; i < 100; i++ {
		first = append(first, gitlabFixtureEntry{Name: fmt.Sprintf("file%03d.go", i), Type: "blob", Size: 16})
	}
	second := make([]gitlabFixtureEntry, 0, 5)
	for i := 100; i < 105; i++ {
		second = append(second, gitlabFixtureEntry{Name: fmt.Sprintf("file%03d.go", i), Type: "blob", Size: 16})
	}
	site := gitlabFixture()
	site.tree["docs"] = map[string]string{"": gitlabTreeJSON(first), "2": gitlabTreeJSON(second)}
	site.next["docs"] = map[string]string{"": "2"}

	doc, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/tree/main/docs", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if rows := gitlabRows(doc.Markdown); rows != 105 {
		t.Fatalf("rows = %d, want the 105 entries of both pages", rows)
	}
	if !strings.Contains(doc.Markdown, "Path: `docs`") {
		t.Fatalf("listing = %q, want the path it lists", doc.Markdown)
	}
	var pages []string
	for _, call := range site.calls {
		if strings.Contains(call, "/repository/tree?") {
			pages = append(pages, call)
		}
	}
	if len(pages) != 2 || !strings.Contains(pages[1], "page=2") {
		t.Fatalf("listing requests = %v, want the first page and page 2", pages)
	}
}

// TestGitLabEntryTypes covers the normalisation: GitLab says blob, tree and
// commit where the renderer says file, dir and submodule.
func TestGitLabEntryTypes(t *testing.T) {
	t.Parallel()
	site := gitlabFixture()
	tree, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/tree/main/cmd", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{
		"| `vendor` | submodule |  |",
		"| `link` | file | 9 B |",
		"| `main.go` | file | 34 B |",
	} {
		if !strings.Contains(tree.Markdown, want) {
			t.Fatalf("listing %q misses %q", tree.Markdown, want)
		}
	}
	root, err := gitlabReadFixture(t, gitlabFixture(), "https://gitlab.test/group/proj/-/", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{"| `cmd/` | dir |  |", "| `main.go` | file | 2 KB |", "| `vendor` | submodule |  |"} {
		if !strings.Contains(root.Markdown, want) {
			t.Fatalf("root %q misses %q", root.Markdown, want)
		}
	}
	if strings.Index(root.Markdown, "`cmd/`") > strings.Index(root.Markdown, "`main.go`") {
		t.Fatal("directories must come first")
	}
}

// TestGitLabReadRoot covers FR-003 for the root shape on both the marked and the
// markerless link.
func TestGitLabReadRoot(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"https://gitlab.test/group/sub/proj/-/",
		"https://gitlab.test/group/sub/proj",
	} {
		doc, err := gitlabReadFixture(t, gitlabFixture(), raw, 1<<20)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		for _, want := range []string{
			"# group/sub/proj", "A subgroup factory", "Default branch: `trunk`", "## README", "Widget factory.",
		} {
			if !strings.Contains(doc.Markdown, want) {
				t.Fatalf("root %q misses %q", doc.Markdown, want)
			}
		}
	}
}

// TestGitLabReadRootWithoutREADME covers the documented README fallback: a
// deployment whose listing names no README still answers one.
func TestGitLabReadRootWithoutREADME(t *testing.T) {
	t.Parallel()
	site := gitlabFixture()
	site.tree[""] = map[string]string{"": gitlabTreeJSON([]gitlabFixtureEntry{
		{Name: "main.go", Type: "blob", Size: 16},
	})}
	doc, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(doc.Markdown, "## README") || !strings.Contains(doc.Markdown, "Widget factory.") {
		t.Fatalf("root %q misses the README fallback", doc.Markdown)
	}

	site.files = map[string]string{"main.go": "package main\n"}
	plain, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(plain.Markdown, "## README") {
		t.Fatalf("root %q must not carry an empty README heading", plain.Markdown)
	}
}

// TestGitLabFetchOverTLS reads a file and a directory through a real client, with
// the entry declaring the origin the fixture answers on.
func TestGitLabFetchOverTLS(t *testing.T) {
	t.Parallel()
	srv, f := gitlabTLSFixture(t, gitlabFixture().serve)
	entry := Entry{Kind: KindGitLab, Base: srv.URL}
	cases := map[string][]string{
		srv.URL + "/group/sub/proj/-/blob/main/cmd/main.go": {"```go", "package main"},
		srv.URL + "/group/proj/-/tree/main/cmd":             {"| `vendor` | submodule |  |", "| `main.go` | file | 34 B |"},
	}
	for raw, want := range cases {
		res, err := f.Fetch(context.Background(), Options{URL: raw, CodeHosts: []Entry{entry}})
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if res.Envelope.Provider != "gitlab" || res.Envelope.ResolvedMode != "provider" {
			t.Fatalf("%s: envelope = %+v", raw, res.Envelope)
		}
		for _, mark := range want {
			if !strings.Contains(res.Document.Markdown, mark) {
				t.Fatalf("%s: markdown %q misses %q", raw, res.Document.Markdown, mark)
			}
		}
	}
}

func TestGitLabSingleFileDirectory(t *testing.T) {
	site := gitlabFixture()
	site.tree["docs"] = map[string]string{"": gitlabTreeJSON([]gitlabFixtureEntry{{Name: "one.md", Type: "blob"}})}
	doc, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/tree/main/docs", 1<<20)
	if err != nil || doc.Meta["kind"] != "tree" || !strings.Contains(doc.Markdown, "one.md") {
		t.Fatalf("directory: %v %v", doc, err)
	}
}

// TestGitLabReadTreeAtFile covers a directory link that names a file: the tree
// endpoint answers the file as one entry and the read answers its bytes.
func TestGitLabReadTreeAtFile(t *testing.T) {
	t.Parallel()
	doc, err := gitlabReadFixture(t, gitlabFixture(), "https://gitlab.test/group/proj/-/tree/main/cmd/main.go", 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.HasPrefix(doc.Markdown, "```go") {
		t.Fatalf("markdown = %q, want the file bytes", doc.Markdown)
	}
}

// TestGitLabReadRefusesNonText covers the text guard the shared renderer's file
// shape relies on.
func TestGitLabReadRefusesNonText(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		body  string
		limit int64
	}{
		"nul byte":     {body: "abc\x00def", limit: 1 << 20},
		"invalid utf8": {body: "abc\xffdef", limit: 1 << 20},
		"over the cap": {body: strings.Repeat("a", 64), limit: 8},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			site := gitlabFixture()
			site.files["a.bin"] = tc.body
			_, err := gitlabReadFixture(t, site, "https://gitlab.test/group/proj/-/blob/main/a.bin", tc.limit)
			if errs.CodeOf(err) != errs.Unreadable {
				t.Fatalf("code = %v, want unreadable (%v)", errs.CodeOf(err), err)
			}
		})
	}
}

// TestGitLabGoldens pins the three document shapes an agent reads.
func TestGitLabGoldens(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		url  string
		file string
	}{
		{name: "file", url: "https://gitlab.test/group/proj/-/blob/main/cmd/main.go", file: "file.golden.md"},
		{name: "listing", url: "https://gitlab.test/group/proj/-/tree/main/cmd", file: "listing.golden.md"},
		{name: "root", url: "https://gitlab.test/group/sub/proj/-/", file: "root.golden.md"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, err := gitlabReadFixture(t, gitlabFixture(), tc.url, 1<<20)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			gitlabGolden(t, tc.file, doc.Markdown)
		})
	}
}

// gitlabGolden compares one rendition with its snapshot.
func gitlabGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "codehost", "gitlab", name)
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

// gitlabTLSFixture serves one GitLab deployment over TLS with a trusted cert.
func gitlabTLSFixture(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *Fetcher) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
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
	return srv, &Fetcher{Client: c, Archive: archive.New(t.TempDir()), Now: now}
}

// TestGitLabRefusals covers FR-009: one class and one exit per refusal, whatever
// credential answered.
func TestGitLabRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		header map[string]string
		token  string
		source string
		class  RefusalClass
		code   errs.Code
		want   []string
	}{
		{
			name: "missing repository", status: http.StatusNotFound,
			class: RefusalNotFound, code: errs.NotFound, want: []string{"not found", "carries no token"},
		},
		{
			name: "rejected token", status: http.StatusUnauthorized, token: "sentinel-token", source: "JGET_WORK_TOKEN",
			class: RefusalCredential, code: errs.Auth, want: []string{"rejected", "JGET_WORK_TOKEN"},
		},
		{
			name: "token required", status: http.StatusUnauthorized,
			class: RefusalCredential, code: errs.Auth, want: []string{"anonymous"},
		},
		{
			name: "quota exhausted", status: http.StatusTooManyRequests,
			header: map[string]string{"RateLimit-Remaining": "0", "RateLimit-Reset": "1700000000"},
			source: "JGET_WORK_TOKEN", class: RefusalQuota, code: errs.Busy,
			want: []string{"quota exhausted", "JGET_WORK_TOKEN", "resets at 2023-11-14T22:13:20Z"},
		},
		{
			name: "quota with a retry-after reset", status: http.StatusTooManyRequests,
			header: map[string]string{"RateLimit-Remaining": "0", "Retry-After": "60"},
			class:  RefusalQuota, code: errs.Busy, want: []string{"resets at"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, f := gitlabTLSFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				for name, value := range tc.header {
					w.Header().Set(name, value)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{"message":"refused"}`)
			})
			entry := gitlabTestEntry
			entry.Base, entry.Token, entry.Source = srv.URL, tc.token, tc.source
			get := f.codeHostGet(gitlabHost{f: f}, entry)
			_, err := get(context.Background(), mustURL(t, srv.URL+"/api/v4/projects/group%2Fproj"), gitlabAccept)
			if errs.CodeOf(err) != tc.code {
				t.Fatalf("code = %v, want %v (%v)", errs.CodeOf(err), tc.code, err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("message = %q, want it to name %q", err, want)
				}
			}
			gitlabNoSecret(t, "the refusal message", err.Error(), tc.token)

			header := http.Header{}
			for name, value := range tc.header {
				header.Set(name, value)
			}
			answer := &client.Response{Status: tc.status, Header: header, FinalURL: mustURL(t, srv.URL+"/api/v4/projects/group%2Fproj")}
			if refusal := classifyRefusal(answer, entry); refusal == nil || refusal.Class != tc.class || refusal.Kind != KindGitLab {
				t.Fatalf("refusal = %+v, want class %s of gitlab", refusal, tc.class)
			}
		})
	}
}

// TestGitLabRefusalIsNotArchived covers FR-010: a refusal stores nothing, so the
// next offline read of the same link is a miss.
func TestGitLabRefusalIsNotArchived(t *testing.T) {
	t.Parallel()
	srv, f := gitlabTLSFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"404 Project Not Found"}`)
	})
	o := Options{
		URL:       srv.URL + "/group/proj/-/blob/main/a.md",
		ArchiveOn: true,
		CredFP:    "fp",
		CodeHosts: []Entry{{Kind: KindGitLab, Base: srv.URL}},
	}
	if _, err := f.Fetch(context.Background(), o); errs.CodeOf(err) != errs.NotFound {
		t.Fatalf("code = %v, want not found (%v)", errs.CodeOf(err), err)
	}
	gitlabNoArchive(t, f)
	o.Offline = true
	if _, err := f.Fetch(context.Background(), o); errs.CodeOf(err) != errs.CacheMiss {
		t.Fatalf("offline read after a refusal = %v, want a cache miss", err)
	}
}

// gitlabNoArchive asserts the archive holds nothing to read.
func gitlabNoArchive(t *testing.T, f *Fetcher) {
	t.Helper()
	names, err := os.ReadDir(f.Archive.Root)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("archive holds %d entries after a refusal", len(names))
	}
}

// TestGitLabTokenStaysOutOfEveryArtifact covers FR-007: the token travels as
// PRIVATE-TOKEN and reaches no document, no message and no archive entry. The
// failure names a fingerprint, never the value.
func TestGitLabTokenStaysOutOfEveryArtifact(t *testing.T) {
	t.Parallel()
	const token = "glpat-sentinelTokenValue"
	var sent []string
	srv, f := gitlabTLSFixture(t, func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.Header.Get("PRIVATE-TOKEN"))
		segs := pathSegments(r.URL.EscapedPath())
		switch {
		case len(segs) == 4:
			fmt.Fprint(w, `{"path_with_namespace":"group/proj","default_branch":"trunk","description":"A widget factory"}`)
		case len(segs) == 7 && segs[5] == "commits":
			fmt.Fprint(w, `{"id":"`+sha+`"}`)
		case len(segs) == 6 && segs[5] == "tree":
			fmt.Fprint(w, `[{"name":"README.md","type":"blob","size":16}]`)
		case len(segs) > 7 && segs[5] == "files":
			fmt.Fprint(w, "Widget factory.\n")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"404 Not Found"}`)
		}
	})
	entry := Entry{Kind: KindGitLab, Base: srv.URL, Token: token, Source: "JGET_WORK_TOKEN"}
	res, err := f.Fetch(context.Background(), Options{
		URL:       srv.URL + "/group/proj",
		ArchiveOn: true,
		CredFP:    "fp",
		CodeHosts: []Entry{entry},
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(sent) == 0 {
		t.Fatal("no request reached the fixture")
	}
	for _, got := range sent {
		if got != token {
			t.Fatalf("PRIVATE-TOKEN = %q, want the entry token on every request", got)
		}
	}
	if res.Envelope.Provider != "gitlab" || res.Envelope.ResolvedMode != "provider" {
		t.Fatalf("envelope = %+v", res.Envelope)
	}
	envelope, err := json.Marshal(res.Envelope)
	if err != nil {
		t.Fatal(err)
	}
	gitlabNoSecret(t, "the document", res.Document.Markdown, token)
	gitlabNoSecret(t, "the envelope", string(envelope), token)
	gitlabNoSecret(t, "the source markup", string(res.Document.SourceMarkup), token)
	for name, value := range res.Document.Meta {
		gitlabNoSecret(t, "meta "+name, value, token)
	}

	dir, err := archive.Derive(f.Archive.Root, srv.URL+"/group/proj", "fp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir.Dir); err != nil {
		t.Fatalf("the archived rendition is missing: %v", err)
	}
	walked := 0
	err = filepath.WalkDir(f.Archive.Root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		walked++
		gitlabNoSecret(t, "the archive name", path, token)
		if d.IsDir() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		gitlabNoSecret(t, "the archive body", string(body), token)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if walked == 0 {
		t.Fatal("the archive tree is empty")
	}
}

// gitlabNoSecret asserts one artifact carries no token, naming a fingerprint of
// the token when it does.
func gitlabNoSecret(t *testing.T, where, text, token string) {
	t.Helper()
	if token != "" && strings.Contains(text, token) {
		t.Fatalf("%s carries the token (sha256 %x)", where, sha256.Sum256([]byte(token)))
	}
}
