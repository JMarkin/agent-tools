package fetch

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/archive"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// sha is the commit every fixture resolves to.
const sha = "0123456789abcdef0123456789abcdef01234567"

// mustURL parses a URL a test wrote itself.
func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

// answer is one fixture reply.
func answer(body string, status int) *client.Response {
	return &client.Response{
		Status:   status,
		Header:   http.Header{"Content-Type": {"application/json"}},
		Body:     []byte(body),
		FinalURL: nil,
	}
}

// refsJSON renders a matching-refs answer for the given branches.
func refsJSON(branches map[string]string) string {
	type object struct {
		SHA  string `json:"sha"`
		Type string `json:"type"`
	}
	type ref struct {
		Ref    string `json:"ref"`
		Object object `json:"object"`
	}
	out := make([]ref, 0, len(branches))
	for name, commit := range branches {
		out = append(out, ref{Ref: "refs/heads/" + name, Object: object{SHA: commit, Type: "commit"}})
	}
	body, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// fakeRepo answers one repository read without a network.
type fakeRepo struct {
	branches map[string]string // short branch name -> commit
	files    map[string]string // path inside the repository -> bytes
	dirs     map[string]string // directory path -> contents JSON
	meta     string            // repository record
	calls    []string
}

// get is the GitHubGet the read runs against.
func (r *fakeRepo) get(_ context.Context, u *url.URL, accept string) (*client.Response, error) {
	r.calls = append(r.calls, u.Path)
	resp := r.route(u, accept)
	resp.FinalURL = u
	return resp, nil
}

// route answers one request.
func (r *fakeRepo) route(u *url.URL, accept string) *client.Response {
	p := strings.TrimSuffix(u.Path, "/")
	switch {
	case strings.Contains(p, "/git/matching-refs/"):
		prefix := p[strings.Index(p, "/git/matching-refs/")+len("/git/matching-refs/"):]
		matching := map[string]string{}
		for name, commit := range r.branches {
			if strings.HasPrefix("heads/"+name, prefix) {
				matching[name] = commit
			}
		}
		return answer(refsJSON(matching), http.StatusOK)
	case strings.Contains(p, "/commits/"):
		ref := p[strings.Index(p, "/commits/")+len("/commits/"):]
		if commit, ok := r.branches[ref]; ok {
			return answer(`{"sha":"`+commit+`"}`, http.StatusOK)
		}
		return answer(`{"message":"Not Found"}`, http.StatusNotFound)
	case strings.Contains(p, "/contents"):
		dir := strings.TrimPrefix(p[strings.Index(p, "/contents")+len("/contents"):], "/")
		if body, ok := r.dirs[dir]; ok {
			return answer(body, http.StatusOK)
		}
		return answer(`{"message":"Not Found"}`, http.StatusNotFound)
	case strings.Contains(p, "/repos/"):
		if r.meta == "" {
			return answer(`{"message":"Not Found"}`, http.StatusNotFound)
		}
		return answer(r.meta, http.StatusOK)
	}
	// Anything else is the raw host: /<owner>/<repo>/<commit>/<path>.
	if accept != "*/*" {
		return answer(`{"message":"Not Found"}`, http.StatusNotFound)
	}
	parts := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 4)
	if len(parts) < 4 {
		return answer(`{"message":"Not Found"}`, http.StatusNotFound)
	}
	body, ok := r.files[parts[3]]
	if !ok {
		return answer(`{"message":"Not Found"}`, http.StatusNotFound)
	}
	return &client.Response{Status: http.StatusOK, Header: http.Header{"Content-Type": {"text/plain"}}, Body: []byte(body)}
}

// testFetcher builds a fetcher whose clock and family map are fixed.
func testFetcher() *Fetcher {
	return &Fetcher{
		Now:       func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) },
		FamilyMap: familyAt,
	}
}

// familyAt is the family of a test host: every role on one host, and raw bytes
// on the flat route that host serves without a marker.
func familyAt(host string) GitHubFamily {
	return GitHubFamily{Site: host, API: host, Raw: host, Archive: host}
}

// testRead builds the read the seam would run for a fixture URL.
func testRead(t *testing.T, raw string, get Get) githubRead {
	t.Helper()
	return githubReadOf(familyAt("github.test").family(), readLink(t, raw), get)
}

// readFixture resolves and reads one fixture URL.
func readFixture(t *testing.T, raw string, get Get, limit int64) (content.Document, error) {
	t.Helper()
	r := testRead(t, raw, get)
	rev, err := r.resolve(context.Background())
	if err != nil {
		return content.Document{}, err
	}
	doc, _, err := r.read(context.Background(), rev, limit)
	return doc, err
}

// readLink parses a fixture URL of the default deployment.
func readLink(t *testing.T, raw string) Link {
	t.Helper()
	link, ok := ParseGitHubRepo(mustURL(t, raw), githubFamily(defaultGitHubHost))
	if !ok {
		t.Fatalf("%s must parse as repository content", raw)
	}
	return link
}

func TestParseGitHubRepo(t *testing.T) {
	t.Parallel()
	family := githubFamily(defaultGitHubHost)
	cases := []struct {
		name string
		url  string
		want Link
		ok   bool
	}{
		{name: "root", url: "https://github.com/acme/widgets", want: Link{Project: "acme/widgets", Shape: ShapeRoot}, ok: true},
		{name: "root trailing slash", url: "https://github.com/acme/widgets/", want: Link{Project: "acme/widgets", Shape: ShapeRoot}, ok: true},
		{name: "clone url", url: "https://github.com/acme/widgets.git", want: Link{Project: "acme/widgets", Shape: ShapeRoot}, ok: true},
		{name: "file", url: "https://github.com/acme/widgets/blob/main/docs/a.md", want: Link{Project: "acme/widgets", Shape: ShapeFile, RefPath: []string{"main", "docs", "a.md"}}, ok: true},
		{name: "tree", url: "https://github.com/acme/widgets/tree/main/docs", want: Link{Project: "acme/widgets", Shape: ShapeTree, RefPath: []string{"main", "docs"}}, ok: true},
		{name: "raw with explicit ref space", url: "https://github.com/acme/widgets/raw/refs/heads/main/a.md", want: Link{Project: "acme/widgets", Shape: ShapeRaw, RefPath: []string{"refs", "heads", "main", "a.md"}}, ok: true},
		{name: "line anchor keeps the file whole", url: "https://github.com/acme/widgets/blob/main/a.md#L10-L20", want: Link{Project: "acme/widgets", Shape: ShapeFile, RefPath: []string{"main", "a.md"}, Anchor: "L10-L20"}, ok: true},
		{name: "raw host form", url: "https://raw.githubusercontent.com/acme/widgets/main/a.md", want: Link{Project: "acme/widgets", Shape: ShapeRaw, RefPath: []string{"main", "a.md"}}, ok: true},
		{name: "escaped path decodes once", url: "https://github.com/acme/widgets/blob/main/dir%20name/a%2Bb.md", want: Link{Project: "acme/widgets", Shape: ShapeFile, RefPath: []string{"main", "dir name", "a+b.md"}}, ok: true},
		{name: "issues are pages", url: "https://github.com/acme/widgets/issues/12", ok: false},
		{name: "pulls are pages", url: "https://github.com/acme/widgets/pull/12", ok: false},
		{name: "wiki is a page", url: "https://github.com/acme/widgets/wiki/Home", ok: false},
		{name: "stargazers is a page", url: "https://github.com/acme/widgets/stargazers", ok: false},
		{name: "a route namespace", url: "https://github.com/orgs/acme", ok: false},
		{name: "one segment", url: "https://github.com/acme", ok: false},
		{name: "another scheme", url: "http://github.com/acme/widgets", ok: false},
		{name: "another host", url: "https://example.com/acme/widgets", ok: false},
		{name: "userinfo", url: "https://user:secret@github.com/acme/widgets", ok: false},
		{name: "another port", url: "https://github.com:8443/acme/widgets", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseGitHubRepo(mustURL(t, tc.url), family)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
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

func TestFamilyFor(t *testing.T) {
	t.Parallel()
	com := githubFamily("")
	if com.API != "api.github.com" || len(com.Raw) != 1 || com.Raw[0] != "raw.githubusercontent.com" || com.enterprise() {
		t.Fatalf("githubFamily(github.com) = %+v", com)
	}
	enterprise := githubFamily("ghe.example.com")
	if enterprise.Origin != "ghe.example.com" || enterprise.API != "ghe.example.com/api/v3" || !enterprise.enterprise() {
		t.Fatalf("githubFamily(enterprise) = %+v", enterprise)
	}
	for _, host := range []string{"github.com", "api.github.com", "raw.githubusercontent.com", "codeload.github.com"} {
		if !com.allows(host) {
			t.Fatalf("family of github.com must allow %s", host)
		}
	}
	if com.allows("evil.example.com") {
		t.Fatal("the family must not allow an unrelated host")
	}
}

func TestResolveRevision(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		url    string
		repo   fakeRepo
		want   Revision
		calls  int
		code   errs.Code
		accept func(*testing.T, *fakeRepo)
	}{
		{
			name: "full commit id needs no request",
			url:  "https://github.com/acme/widgets/blob/" + sha + "/a.md",
			want: Revision{Commit: sha, Ref: sha, Segments: 1},
		},
		{
			name:  "branch resolves with one refs lookup",
			url:   "https://github.com/acme/widgets/blob/main/a.md",
			repo:  fakeRepo{branches: map[string]string{"main": sha}},
			calls: 1,
			want:  Revision{Commit: sha, Ref: "main", Segments: 1},
		},
		{
			name:  "slash-bearing branch takes the longest prefix",
			url:   "https://github.com/acme/widgets/blob/feature/x/docs/a.md",
			repo:  fakeRepo{branches: map[string]string{"feature": "aaaa", "feature/x": sha}},
			calls: 1,
			want:  Revision{Commit: sha, Ref: "feature/x", Segments: 2},
		},
		{
			name:  "explicit refs/heads form keeps its segment count",
			url:   "https://github.com/acme/widgets/raw/refs/heads/main/a.md",
			repo:  fakeRepo{branches: map[string]string{"main": sha}},
			calls: 1,
			want:  Revision{Commit: sha, Ref: "main", Segments: 3},
		},
		{
			name:  "HEAD resolves the default branch",
			url:   "https://github.com/acme/widgets/blob/HEAD/a.md",
			repo:  fakeRepo{meta: `{"default_branch":"trunk"}`, branches: map[string]string{"trunk": sha}},
			calls: 2,
			want:  Revision{Commit: sha, Ref: "trunk", Default: true, Segments: 1},
		},
		{
			name:  "unknown ref is not found",
			url:   "https://github.com/acme/widgets/blob/nope/a.md",
			repo:  fakeRepo{branches: map[string]string{"main": sha}},
			calls: 2,
			code:  errs.NotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := tc.repo
			got, err := testRead(t, tc.url, repo.get).resolve(context.Background())
			if tc.code != 0 {
				if errs.CodeOf(err) != tc.code {
					t.Fatalf("code = %v, want %v (%v)", errs.CodeOf(err), tc.code, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveRevision: %v", err)
			}
			if got != tc.want {
				t.Fatalf("resolved = %+v, want %+v", got, tc.want)
			}
			if len(repo.calls) != tc.calls {
				t.Fatalf("calls = %d (%v), want %d", len(repo.calls), repo.calls, tc.calls)
			}
		})
	}
}

func TestResolveDefaultBranch(t *testing.T) {
	t.Parallel()
	repo := fakeRepo{meta: `{"default_branch":"trunk"}`, branches: map[string]string{"trunk": sha}}
	got, err := testRead(t, "https://github.com/acme/widgets", repo.get).resolve(context.Background())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.Commit != sha || got.Ref != "trunk" || !got.Default || got.Segments != 0 {
		t.Fatalf("resolved = %+v, want the default branch commit", got)
	}
}

func TestContentPathHonoursTheRefSpace(t *testing.T) {
	t.Parallel()
	repo := &fakeRepo{branches: map[string]string{"main": sha}, files: map[string]string{"a.md": "abc"}}
	doc, err := readFixture(t, "https://github.com/acme/widgets/raw/refs/heads/main/a.md", repo.get, 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(doc.Markdown, "abc") {
		t.Fatalf("markdown = %q, want the file bytes", doc.Markdown)
	}
	last := repo.calls[len(repo.calls)-1]
	if last != "/acme/widgets/"+sha+"/a.md" {
		t.Fatalf("raw path = %q, want the commit and the path only", last)
	}
}

func TestGitHubTokenStaysInItsDeployment(t *testing.T) {
	t.Parallel()
	enterprise := Entry{Kind: KindGitHub, Base: "https://ghe.example.com", Token: "enterprise"}
	if Applies(mustURL(t, "https://github.com/acme/widgets"), enterprise) {
		t.Fatalf("an enterprise token must not answer for github.com: %+v", enterprise)
	}
	if !Applies(mustURL(t, "https://ghe.example.com/acme/widgets"), enterprise) {
		t.Fatal("the enterprise token must answer for its own deployment")
	}
	public := Entry{Kind: KindGitHub, Base: "https://github.com", Token: "public"}
	if !Applies(mustURL(t, "https://github.com/acme/widgets"), public) {
		t.Fatal("a token without a declared base answers for github.com")
	}
	if Applies(mustURL(t, "https://github.com/acme/widgets/issues/1"), public) {
		t.Fatal("a page is not repository content")
	}
}

// TestForeignCredentialSendsNoHeader proves on the wire that a credential of
// another deployment carries no header: the entry answering this host is
// anonymous, so the foreign token never travels.
func TestForeignCredentialSendsNoHeader(t *testing.T) {
	t.Parallel()
	seen := make(chan string, 1)
	srv, f := githubTLSFixture(t, func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Authorization")
		fmt.Fprint(w, `{"sha":"`+sha+`"}`)
	})
	host := hostOf(mustURL(t, srv.URL).Host)
	foreign := Entry{Kind: KindGitHub, Base: "https://ghe.example.com", Token: "sentinel-enterprise"}
	if Applies(mustURL(t, srv.URL+"/repos/acme/widgets"), foreign) {
		t.Fatal("a foreign entry claimed the fixture host")
	}
	get := f.codeHostGet(githubHost{f: f}, Entry{Kind: KindGitHub, Base: "https://" + host})
	if _, err := get(context.Background(), mustURL(t, srv.URL+"/repos/acme/widgets"), githubAccept); err != nil {
		t.Fatalf("get: %v", err)
	}
	if got := <-seen; got != "" {
		t.Fatalf("Authorization = %q, want no header for a foreign deployment", got)
	}
}

func TestAnnotatedTagIsDereferenced(t *testing.T) {
	t.Parallel()
	const tagSHA = "1111111111111111111111111111111111111111"
	get := func(_ context.Context, u *url.URL, _ string) (*client.Response, error) {
		var body string
		switch {
		case strings.Contains(u.Path, "/git/matching-refs/heads/"):
			body = `[]`
		case strings.Contains(u.Path, "/git/matching-refs/tags/"):
			body = `[{"ref":"refs/tags/v1","object":{"sha":"` + tagSHA + `","type":"tag"}}]`
		case strings.Contains(u.Path, "/git/tags/"+tagSHA):
			body = `{"object":{"sha":"` + sha + `","type":"commit"}}`
		default:
			return nil, fmt.Errorf("unexpected request %s", u)
		}
		return &client.Response{Status: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(body), FinalURL: u}, nil
	}
	got, err := testRead(t, "https://github.com/acme/widgets/blob/v1/a.md", get).resolve(context.Background())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.Commit != sha || got.Ref != "v1" {
		t.Fatalf("resolved = %+v, want the commit the annotated tag points at", got)
	}
}

func TestReadFileIsVerbatim(t *testing.T) {
	t.Parallel()
	body := "package main\n\nfunc main() {}\r\n"
	repo := &fakeRepo{
		branches: map[string]string{"main": sha},
		files:    map[string]string{"cmd/main.go": body},
	}
	doc, err := readFixture(t, "https://github.com/acme/widgets/blob/main/cmd/main.go", repo.get, 1<<20)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if doc.Markdown != "```go\n"+body+"```" {
		t.Fatalf("markdown = %q, want one fenced go block around the bytes", doc.Markdown)
	}
	if string(doc.SourceMarkup) != body {
		t.Fatal("the guard must read the file bytes")
	}
	if doc.Meta["commit"] != sha || doc.Meta["kind"] != "blob" || doc.Provider != "github" {
		t.Fatalf("meta = %+v", doc.Meta)
	}
	if !strings.Contains(repo.calls[len(repo.calls)-1], "/"+sha+"/cmd/main.go") {
		t.Fatalf("the raw read must address the commit: %v", repo.calls)
	}
}

func TestReadFileRefusesNonText(t *testing.T) {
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
			repo := &fakeRepo{branches: map[string]string{"main": sha}, files: map[string]string{"a.bin": tc.body}}
			_, err := readFixture(t, "https://github.com/acme/widgets/blob/main/a.bin", repo.get, tc.limit)
			if errs.CodeOf(err) != errs.Unreadable {
				t.Fatalf("code = %v, want unreadable (%v)", errs.CodeOf(err), err)
			}
		})
	}
}

func TestReadTreeAndRoot(t *testing.T) {
	t.Parallel()
	listing := `[{"name":"cmd","type":"dir"},{"name":"main.go","type":"file","size":2048},{"name":"README.md","type":"file","size":7}]`
	repo := func() *fakeRepo {
		return &fakeRepo{
			branches: map[string]string{"main": sha, "trunk": sha},
			dirs:     map[string]string{"": listing, "cmd": listing},
			files:    map[string]string{"README.md": "hello\n", "cmd/main.go": "package cmd\n"},
			meta:     `{"default_branch":"trunk","description":"Widget factory"}`,
		}
	}

	t.Run("directory", func(t *testing.T) {
		r := repo()
		doc, err := readFixture(t, "https://github.com/acme/widgets/tree/main/cmd", r.get, 1<<20)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		for _, want := range []string{"# acme/widgets", "| `cmd/` | dir |", "| `main.go` | file | 2 KB |", "`cmd`"} {
			if !strings.Contains(doc.Markdown, want) {
				t.Fatalf("listing %q misses %q", doc.Markdown, want)
			}
		}
		if strings.Index(doc.Markdown, "`cmd/`") > strings.Index(doc.Markdown, "`main.go`") {
			t.Fatal("directories must come first")
		}
	})

	t.Run("root", func(t *testing.T) {
		r := repo()
		doc, err := readFixture(t, "https://github.com/acme/widgets", r.get, 1<<20)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		for _, want := range []string{"Widget factory", "Default branch: `trunk`", "## README", "hello"} {
			if !strings.Contains(doc.Markdown, want) {
				t.Fatalf("root %q misses %q", doc.Markdown, want)
			}
		}
	})

	t.Run("root without readme leaves no heading", func(t *testing.T) {
		r := repo()
		r.dirs[""] = `[{"name":"main.go","type":"file","size":1}]`
		doc, err := readFixture(t, "https://github.com/acme/widgets", r.get, 1<<20)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if strings.Contains(doc.Markdown, "## README") {
			t.Fatalf("root %q must not carry an empty README heading", doc.Markdown)
		}
	})
}

func TestTreeAtFileAndBlobAtDirectory(t *testing.T) {
	t.Parallel()
	repo := func() *fakeRepo {
		return &fakeRepo{
			branches: map[string]string{"main": sha},
			dirs:     map[string]string{"a.md": `{"name":"a.md","type":"file","size":3}`},
			files:    map[string]string{"a.md": "abc"},
		}
	}
	for _, raw := range []string{
		"https://github.com/acme/widgets/tree/main/a.md",
		"https://github.com/acme/widgets/blob/main",
	} {
		r := repo()
		doc, err := readFixture(t, raw, r.get, 1<<20)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if !strings.Contains(doc.Markdown, "```") && !strings.Contains(doc.Markdown, "| Name |") {
			t.Fatalf("%s answered neither a file nor a listing: %q", raw, doc.Markdown)
		}
	}
}

func TestClassifyRefusal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		header map[string]string
		class  RefusalClass
		code   errs.Code
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, class: RefusalCredential, code: errs.Auth},
		{name: "forbidden", status: http.StatusForbidden, class: RefusalCredential, code: errs.Auth},
		{name: "quota by remaining", status: http.StatusForbidden, header: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1700000000"}, class: RefusalQuota, code: errs.Busy},
		{name: "quota by retry-after", status: http.StatusForbidden, header: map[string]string{"Retry-After": "60"}, class: RefusalQuota, code: errs.Busy},
		{name: "too many requests", status: http.StatusTooManyRequests, class: RefusalQuota, code: errs.Busy},
		{name: "not found", status: http.StatusNotFound, class: RefusalNotFound, code: errs.NotFound},
		{name: "gone", status: http.StatusGone, class: RefusalNotFound, code: errs.NotFound},
		{name: "server error", status: http.StatusBadGateway, class: RefusalNetwork, code: errs.Network},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			for k, v := range tc.header {
				header.Set(k, v)
			}
			resp := &client.Response{Status: tc.status, Header: header, FinalURL: mustURL(t, "https://api.github.com/repos/acme/widgets")}
			entry := Entry{Kind: KindGitHub, Base: "https://github.com", Token: "sentinel-token", Source: "env:JGET_GITHUB_TOKEN"}
			refusal := classifyRefusal(resp, entry)
			if refusal == nil || refusal.Class != tc.class {
				t.Fatalf("refusal = %+v, want class %s", refusal, tc.class)
			}
			if got := errs.CodeOf(refusal.AsError()); got != tc.code {
				t.Fatalf("code = %v, want %v", got, tc.code)
			}
			if strings.Contains(refusal.AsError().Error(), "sentinel-token") {
				t.Fatal("a refusal message must never carry the token")
			}
		})
	}
}

func TestResetTime(t *testing.T) {
	t.Parallel()
	if got := resetTime(http.Header{"X-Ratelimit-Reset": {"1700000000"}}); got.Unix() != 1700000000 {
		t.Fatalf("reset = %v, want the unix header", got)
	}
	if got := resetTime(http.Header{"Retry-After": {"30"}}); time.Until(got) > 31*time.Second || time.Until(got) < 29*time.Second {
		t.Fatalf("reset = %v, want roughly 30s ahead", got)
	}
	if got := resetTime(http.Header{"Retry-After": {"Wed, 21 Oct 2015 07:28:00 GMT"}}); got.Year() != 2015 {
		t.Fatalf("reset = %v, want the parsed HTTP date", got)
	}
	if got := resetTime(http.Header{}); !got.IsZero() {
		t.Fatalf("reset = %v, want unknown", got)
	}
}

// githubTLSFixture serves one GitHub deployment over TLS with a trusted cert.
func githubTLSFixture(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *Fetcher) {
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
	return srv, &Fetcher{Client: c, Archive: archive.New(t.TempDir()), Now: now, FamilyMap: familyAt}
}

func TestFetchGitHubFileAndToken(t *testing.T) {
	t.Parallel()
	var auth []string
	srv, f := githubTLSFixture(t, func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		switch {
		case strings.Contains(r.URL.Path, "/git/matching-refs/"):
			fmt.Fprint(w, `[{"ref":"refs/heads/main","object":{"sha":"`+sha+`","type":"commit"}}]`)
		case strings.HasSuffix(r.URL.Path, "/"+sha+"/a.md"):
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "# title\n")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"Not Found"}`)
		}
	})
	o := Options{
		URL:       srv.URL + "/acme/widgets/blob/main/a.md",
		ArchiveOn: true,
		GitHub:    &GitHubCredential{Token: "sentinel-token", Host: hostOf(mustURL(t, srv.URL).Host), Source: "env:JGET_GITHUB_TOKEN"},
		CredFP:    "fp",
	}
	res, err := f.Fetch(context.Background(), o)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if res.Envelope.Provider != "github" || res.Envelope.ResolvedMode != "provider" {
		t.Fatalf("envelope = %+v", res.Envelope)
	}
	if !strings.Contains(res.Document.Markdown, "# title") {
		t.Fatalf("markdown = %q", res.Document.Markdown)
	}
	if len(auth) != 2 {
		t.Fatalf("requests = %d (%v), want the refs lookup and the raw read", len(auth), auth)
	}
	for _, got := range auth {
		if got != "Bearer sentinel-token" {
			t.Fatalf("Authorization = %q, want the family token on every request", got)
		}
	}
	before := len(auth)
	second, err := f.Fetch(context.Background(), o)
	if err != nil {
		t.Fatalf("second Fetch: %v", err)
	}
	for _, env := range []Result{res, second} {
		if git := env.Envelope.Git; git["commit"] != sha || git["path"] != "a.md" || git["repo"] != "acme/widgets" || git["kind"] != "blob" {
			t.Fatalf("git metadata: %v", git)
		}
	}
	if second.Envelope.Cache == "miss" || second.Document.Markdown != res.Document.Markdown {
		t.Fatalf("second read = %+v, want the stored rendition", second.Envelope)
	}
	if len(auth) > before && second.Envelope.Cache == "fresh" {
		t.Fatalf("a fresh hit must not reach the network: %d -> %d requests", before, len(auth))
	}
}

func TestFetchGitHubRefusalIsNotArchived(t *testing.T) {
	t.Parallel()
	srv, f := githubTLSFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", "1700000000")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
	})
	o := Options{URL: srv.URL + "/acme/widgets/blob/main/a.md", ArchiveOn: true, CredFP: "fp"}
	_, err := f.Fetch(context.Background(), o)
	if errs.CodeOf(err) != errs.Busy {
		t.Fatalf("code = %v, want busy (%v)", errs.CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "resets at") {
		t.Fatalf("message = %q, want the reset time", err)
	}
	offline := o
	offline.Offline = true
	if _, err := f.Fetch(context.Background(), offline); errs.CodeOf(err) != errs.CacheMiss {
		t.Fatalf("offline read after a refusal = %v, want a cache miss", err)
	}
	var refusal *Refusal
	_ = errors.As(err, &refusal)
}

func TestGitHubGetterRefusesAForeignHost(t *testing.T) {
	t.Parallel()
	f := testFetcher()
	get := f.codeHostGet(githubHost{f: f}, Entry{Kind: KindGitHub, Base: "https://github.com", Token: "sentinel-token"})
	_, err := get(context.Background(), mustURL(t, "https://evil.example.com/steal"), githubAccept)
	if errs.CodeOf(err) != errs.Network || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("err = %v, want the cross-origin refusal", err)
	}
}

func TestFenceAndSize(t *testing.T) {
	t.Parallel()
	if got := fenceFile("a.go", "x ``` y"); !strings.HasPrefix(got, "````go") {
		t.Fatalf("fence = %q, want a longer fence than the body holds", got)
	}
	if got := humanSize(2048); got != "2 KB" {
		t.Fatalf("humanSize = %q", got)
	}
	if got := languageOf("Makefile"); got != "" {
		t.Fatalf("languageOf = %q, want no info string", got)
	}
}
