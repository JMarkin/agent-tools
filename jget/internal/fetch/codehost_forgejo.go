package fetch

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// forgejoAccept asks the interface for its documented JSON form.
const forgejoAccept = "application/json"

// forgejoPageSize is the page size the listing asks for, and a short page ends it.
const forgejoPageSize = 50

// forgejoMaxPages bounds a listing whose server never answers a short page.
const forgejoMaxPages = 100

// maxForgejoParts caps the summed payload of a composite document.
const maxForgejoParts int64 = 8 << 20

// forgejoPageSegments are the first segments that belong to the site itself: its
// pages, and the namespaces whose second segment is not a repository.
var forgejoPageSegments = map[string]bool{
	"issues": true, "pulls": true, "wiki": true, "commits": true,
	"releases": true, "activity": true, "admin": true, "api": true,
	"assets": true, "avatars": true, "explore": true, "login": true,
	"milestones": true, "notifications": true, "org": true, "search": true,
	"user": true,
}

// forgejoRefSpaces are the markers the web UI puts between a route and a ref.
var forgejoRefSpaces = map[string]bool{"branch": true, "tag": true, "commit": true}

// forgejoRefRoutes are the routes a ref is looked up on, in resolution order: no
// single route answers for a branch, a tag and a commit at once.
var forgejoRefRoutes = []string{"/branches/", "/tags/", "/git/commits/"}

// forgejoHost reads Forgejo and Gitea deployments. The two kinds share this
// implementation; kind carries the name the entry declared and the label a
// message shows.
type forgejoHost struct {
	f    *Fetcher
	kind Kind
}

// Kind names the kind this adapter implements.
func (h forgejoHost) Kind() Kind { return h.kind }

// Parse reads the root, src/branch|tag|commit and raw shapes. A page keeps the
// page path, so every other shape is not a link.
func (h forgejoHost) Parse(u *url.URL, family Family) (Link, bool) {
	segs, ok := forgejoPathSegments(u, family)
	if !ok {
		return Link{}, false
	}
	link := Link{
		Kind:    h.kind,
		Base:    family.Origin,
		Project: stripGitSuffix(segs[0]) + "/" + stripGitSuffix(segs[1]),
		Anchor:  u.Fragment,
	}
	if len(segs) == 2 {
		link.Shape = ShapeRoot
		return link, true
	}
	return forgejoContentLink(link, segs)
}

// forgejoPathSegments accepts only a plain https link of the family that starts
// with an owner and a repository: the site's own pages are not repositories.
func forgejoPathSegments(u *url.URL, family Family) ([]string, bool) {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return nil, false
	}
	if strings.ToLower(u.Host) != hostOf(family.Origin) {
		return nil, false
	}
	segs := pathSegments(u.EscapedPath())
	if len(segs) < 2 || forgejoPageSegments[strings.ToLower(segs[0])] {
		return nil, false
	}
	if stripGitSuffix(segs[0]) == "" || stripGitSuffix(segs[1]) == "" {
		return nil, false
	}
	return segs, true
}

// forgejoContentLink reads the src and raw routes off the repository root.
func forgejoContentLink(link Link, segs []string) (Link, bool) {
	switch strings.ToLower(segs[2]) {
	case "src":
		if len(segs) < 5 || !forgejoRefSpaces[strings.ToLower(segs[3])] {
			return Link{}, false
		}
		link.Shape = ShapeTree
		link.RefPath = segs[4:]
		return link, true
	case "raw":
		return forgejoRawLink(link, segs)
	default:
		return Link{}, false
	}
}

// forgejoRawLink reads raw/branch|tag|commit/<ref>/<path> and the legacy
// raw/<ref>/<path>. A marker segment wins, so raw/tag/x reads "tag" as the marker.
func forgejoRawLink(link Link, segs []string) (Link, bool) {
	if len(segs) < 5 {
		return Link{}, false
	}
	link.Shape = ShapeRaw
	if forgejoRefSpaces[strings.ToLower(segs[3])] {
		if len(segs) < 6 {
			return Link{}, false
		}
		link.RefPath = segs[4:]
		return link, true
	}
	link.RefPath = segs[3:]
	return link, true
}

// forgejoRead is one repository read: the origin set of the entry that claimed
// the link, the kind a message names and the request capability it shares.
type forgejoRead struct {
	family Family
	kind   Kind
	link   Link
	get    Get
}

// forgejoReadOf builds the read of a link one entry claimed.
func forgejoReadOf(family Family, kind Kind, l Link, get Get) forgejoRead {
	return forgejoRead{family: family, kind: kind, link: l, get: get}
}

// api builds an interface URL of the family for a repository path.
func (r forgejoRead) api(suffix string) string {
	return hostURL(r.family.API, "/repos/"+escapePath(r.link.Project)+suffix)
}

// where names the repository and its kind in a message.
func (r forgejoRead) where() string {
	return string(r.kind) + ": " + r.link.Project
}

// resolve turns the link's ref into a full commit id, trying the branch, tag and
// commit routes with the longest ref prefix first, because a branch name may
// contain a slash and the URL gives no separator.
func (r forgejoRead) resolve(ctx context.Context) (Revision, error) {
	if len(r.link.RefPath) == 0 {
		return r.defaultRevision(ctx)
	}
	// A link that carries a commit id needs no request at all.
	if isCommitID(r.link.RefPath[0]) {
		return Revision{Commit: r.link.RefPath[0], Ref: r.link.RefPath[0], Segments: 1}, nil
	}
	missing := notFoundf("%s has no ref %q", r.where(), strings.Join(r.link.RefPath, "/"))
	for _, route := range forgejoRefRoutes {
		for i := len(r.link.RefPath); i >= 1; i-- {
			ref := strings.Join(r.link.RefPath[:i], "/")
			commit, err := r.lookup(ctx, route, ref)
			if err == nil {
				return Revision{Commit: commit, Ref: ref, Segments: i}, nil
			}
			if errs.CodeOf(err) != errs.NotFound {
				return Revision{}, err
			}
			// A 404 is how a route declines a ref, and the last one is the
			// refusal a missing repository or ref deserves.
			missing = err
		}
	}
	return Revision{}, missing
}

// defaultRevision resolves the repository's default branch to its commit.
func (r forgejoRead) defaultRevision(ctx context.Context) (Revision, error) {
	repo, _, err := r.repoMeta(ctx)
	if err != nil {
		return Revision{}, err
	}
	branch := strings.TrimSpace(repo.DefaultBranch)
	if branch == "" {
		return Revision{}, errs.New(errs.Unreadable, "%s names no default branch", r.where())
	}
	commit, err := r.lookup(ctx, "/branches/", branch)
	if err != nil {
		return Revision{}, err
	}
	return Revision{Commit: commit, Ref: branch, Default: true}, nil
}

// lookup reads the commit one ref route names. A route that does not know the ref
// answers not-found, which means the next route is worth a request, not a refusal.
func (r forgejoRead) lookup(ctx context.Context, route, ref string) (string, error) {
	resp, err := r.get(ctx, parseURL(r.api(route+escapeSegment(ref))), forgejoAccept)
	if err != nil {
		return "", err
	}
	answer, err := decodeJSON[forgejoRefAnswer](resp.Body)
	if err != nil {
		return "", errs.Wrap(errs.Unreadable, err, "%s: %s answered no readable ref", r.where(), route)
	}
	commit := answer.commit()
	if commit == "" {
		return "", notFoundf("%s: ref %q of %s resolves to no commit", r.kind, ref, r.link.Project)
	}
	return commit, nil
}

// forgejoRefAnswer is what the ref routes answer. The branch route spells the
// commit as commit.id, the tag route as commit.sha and an annotated tag one level
// deeper, and the commit route as sha.
type forgejoRefAnswer struct {
	SHA    string `json:"sha"`
	Commit struct {
		ID     string `json:"id"`
		SHA    string `json:"sha"`
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	} `json:"commit"`
}

// commit returns the commit id the answer carries, preferring the commit an
// annotated tag points at over the tag object itself.
func (a forgejoRefAnswer) commit() string {
	switch {
	case a.Commit.Commit.SHA != "":
		return a.Commit.Commit.SHA
	case a.Commit.SHA != "":
		return a.Commit.SHA
	case a.Commit.ID != "":
		return a.Commit.ID
	default:
		return a.SHA
	}
}

// read builds the document for the resolved revision through the shared renderer.
func (r forgejoRead) read(ctx context.Context, rev Revision, maxBytes int64) (content.Document, *client.Response, error) {
	limit := maxBytes
	if limit <= 0 {
		limit = maxForgejoParts
	}
	switch r.link.Shape {
	case ShapeRoot:
		return r.root(ctx, rev, limit)
	case ShapeTree:
		if rev.Segments == len(r.link.RefPath) {
			return r.root(ctx, rev, limit)
		}
		return r.tree(ctx, rev, limit)
	default:
		return r.file(ctx, rev, limit)
	}
}

// file reads one file's bytes from the interface's raw route.
func (r forgejoRead) file(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	filePath := r.contentPath(rev)
	resp, err := r.get(ctx, r.rawURL(rev.Commit, filePath), "*/*")
	if err != nil {
		return content.Document{}, nil, err
	}
	if resp.Truncated || int64(len(resp.Body)) > limit {
		return content.Document{}, resp, errs.New(errs.Unreadable, "%s/%s is larger than the %d byte limit",
			r.where(), filePath, limit).WithHint("raise --max-body-bytes to read it")
	}
	if err := checkText(resp.Body); err != nil {
		return content.Document{}, resp, errs.Wrap(errs.Unreadable, err, "%s/%s", r.where(), filePath)
	}
	return r.kindDocument(fileDocument(r.link, rev, filePath, resp.Body)), resp, nil
}

// tree reads a directory listing, or the file a directory link points at.
func (r forgejoRead) tree(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	dirPath := r.contentPath(rev)
	listing, err := r.contents(ctx, rev, dirPath)
	if err != nil {
		return content.Document{}, listing.resp, err
	}
	if kindOf(listing.entries) == "file" {
		return r.file(ctx, rev, limit)
	}
	return r.kindDocument(withWarning(listingDocument(r.link, rev, dirPath, listing.entries), listing.warning)), listing.resp, nil
}

// root reads the repository metadata, its top-level listing and its README.
func (r forgejoRead) root(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	repo, resp, err := r.repoMeta(ctx)
	if err != nil {
		return content.Document{}, resp, err
	}
	listing, err := r.contents(ctx, rev, "")
	if err != nil {
		return content.Document{}, listing.resp, err
	}
	if listing.resp != nil {
		resp = listing.resp
	}
	readme := r.readREADME(ctx, rev, limit)
	return r.kindDocument(withWarning(rootDocument(r.link, rev, repo, listing.entries, readme), listing.warning)), resp, nil
}

// withWarning attaches the warning a partial listing deserves, if it has one.
func withWarning(doc content.Document, warning string) content.Document {
	if warning != "" {
		doc.Warnings = append(doc.Warnings, warning)
	}
	return doc
}

// kindDocument replaces the renderer's GitHub identity with the kind this entry
// declared, so an envelope names forgejo or gitea, never a sibling kind.
func (r forgejoRead) kindDocument(doc content.Document) content.Document {
	doc.SiteName = string(r.kind)
	doc.Provider = string(r.kind)
	return doc
}

// repoMeta reads the repository record the root document quotes. The interface
// spells the fields the renderer already reads, so one record type serves both.
func (r forgejoRead) repoMeta(ctx context.Context) (githubRepo, *client.Response, error) {
	resp, err := r.get(ctx, parseURL(r.api("")), forgejoAccept)
	if err != nil {
		return githubRepo{}, nil, err
	}
	repo, err := decodeJSON[githubRepo](resp.Body)
	if err != nil {
		return githubRepo{}, resp, errs.Wrap(errs.Unreadable, err, "%s: the repository record is unreadable", r.where())
	}
	return repo, resp, nil
}

// contents reads every page of one directory listing: a declared total ends it on
// a capped server, a short page is the fallback, and the page cap becomes a warning.
func (r forgejoRead) contents(ctx context.Context, rev Revision, dirPath string) (forgejoListing, error) {
	listing := forgejoListing{entries: make([]githubEntry, 0, forgejoPageSize)}
	for page := 1; page <= forgejoMaxPages; page++ {
		found, resp, err := r.contentsPage(ctx, rev, dirPath, page)
		listing.resp = resp
		if err != nil {
			return listing, err
		}
		listing.entries = append(listing.entries, found...)
		total, declared := totalCount(resp)
		if len(found) == 0 || (declared && len(listing.entries) >= total) || (!declared && len(found) < forgejoPageSize) {
			return listing, nil
		}
	}
	listing.warning = fmt.Sprintf("%s: %s holds more than the %d page cap, so the listing is partial",
		r.where(), displayPath(dirPath), forgejoMaxPages)
	return listing, nil
}

// forgejoListing is one directory answer: every page read, the last response and
// the warning a listing the page cap cut short deserves.
type forgejoListing struct {
	entries []githubEntry
	resp    *client.Response
	warning string
}

// totalCount reads the entry count an answer declares for the whole listing.
func totalCount(resp *client.Response) (int, bool) {
	raw := strings.TrimSpace(resp.Header.Get("X-Total-Count"))
	if raw == "" {
		return 0, false
	}
	total, err := strconv.Atoi(raw)
	if err != nil || total < 0 {
		return 0, false
	}
	return total, true
}

// contentsPage reads one page of a contents answer.
func (r forgejoRead) contentsPage(ctx context.Context, rev Revision, dirPath string, page int) ([]githubEntry, *client.Response, error) {
	suffix := "/contents"
	if dirPath != "" {
		// The route is /contents without a trailing slash, so the root is the bare one.
		suffix += "/" + escapePath(dirPath)
	}
	u := parseURL(r.api(suffix))
	q := u.Query()
	q.Set("ref", rev.Commit)
	q.Set("limit", strconv.Itoa(forgejoPageSize))
	q.Set("page", strconv.Itoa(page))
	u.RawQuery = q.Encode()
	resp, err := r.get(ctx, u, forgejoAccept)
	if err != nil {
		return nil, nil, err
	}
	entries, err := decodeContents(resp.Body)
	if err != nil {
		return nil, resp, errs.Wrap(errs.Unreadable, err, "%s: %s answered no readable listing", r.where(), displayPath(dirPath))
	}
	return entries, resp, nil
}

// readREADME reads the first README the deployment serves. A README that cannot
// be read is no README at all, never a failed repository read.
func (r forgejoRead) readREADME(ctx context.Context, rev Revision, limit int64) string {
	for _, name := range []string{"README.md", "readme.md", "README", "README.rst"} {
		resp, err := r.get(ctx, r.rawURL(rev.Commit, name), "*/*")
		if err != nil || resp.Truncated || int64(len(resp.Body)) > limit || checkText(resp.Body) != nil {
			continue
		}
		return string(resp.Body)
	}
	return ""
}

// contentPath returns the path inside the repository, starting after the segments
// the resolved ref took.
func (r forgejoRead) contentPath(rev Revision) string {
	if rev.Segments <= 0 || rev.Segments > len(r.link.RefPath) {
		return ""
	}
	return strings.Join(r.link.RefPath[rev.Segments:], "/")
}

// rawURL builds the raw route of one revision and path; the commit, not the ref
// name, is what the request addresses.
func (r forgejoRead) rawURL(commit, path string) *url.URL {
	u := parseURL(r.api("/raw/" + escapePath(path)))
	q := u.Query()
	q.Set("ref", commit)
	u.RawQuery = q.Encode()
	return u
}

// Resolve turns the link's ref and path tail into one commit.
func (h forgejoHost) Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error) {
	return forgejoReadOf(h.f.family(e), h.kind, l, get).resolve(ctx)
}

// Read builds the document for the resolved revision.
func (h forgejoHost) Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error) {
	return forgejoReadOf(h.f.family(e), h.kind, l, get).read(ctx, rev, limit)
}

// Scheme is the authorization form Forgejo and Gitea accept; an empty token
// sends none.
func (forgejoHost) Scheme(token string) (header, value string) {
	if token == "" {
		return "", ""
	}
	return "Authorization", "token " + token
}
