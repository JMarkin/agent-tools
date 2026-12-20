package fetch

import (
	"context"
	"net/url"
	"strings"
	"unicode/utf8"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// defaultGitHubHost is the deployment a link belongs to when no entry declares
// another one. Nothing else is guessed from a host name.
const defaultGitHubHost = "github.com"

// maxGitHubParts caps the summed payload of a composite document.
const maxGitHubParts int64 = 8 << 20

// githubFamily maps a declared GitHub host to its origin set. github.com is the
// only host with hardcoded siblings; every other host stands for itself, serving
// its interface under /api/v3 and its raw bytes under a path of the same host.
func githubFamily(host string) Family {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, "/")
	if host == "" || host == defaultGitHubHost {
		return Family{
			Origin:  defaultGitHubHost,
			API:     "api.github.com",
			Raw:     []string{"raw.githubusercontent.com"},
			Archive: []string{"codeload.github.com"},
		}
	}
	return Family{Origin: host, API: host + "/api/v3", Raw: []string{host + "/raw"}, Archive: []string{host}}
}

// siteRoutes are github.com paths that are pages, never repository content.
var siteRoutes = map[string]bool{
	"about": true, "account": true, "apps": true, "collections": true, "contact": true,
	"customer-stories": true, "enterprise": true, "events": true, "explore": true,
	"features": true, "gist": true, "issues": true, "join": true, "login": true,
	"marketplace": true, "new": true, "notifications": true, "organizations": true,
	"orgs": true, "pricing": true, "pulls": true, "readme": true, "search": true,
	"security": true, "sessions": true, "settings": true, "site": true,
	"sponsors": true, "team": true, "topics": true, "trending": true, "users": true,
	"wiki": true,
}

// contentRoutes are the site segments that introduce repository content.
var contentRoutes = map[string]Shape{"tree": ShapeTree, "blob": ShapeFile, "raw": ShapeRaw}

// ParseGitHubRepo reports whether the URL is repository content of the family,
// and the parsed link. A shape it does not recognize is not a link.
func ParseGitHubRepo(u *url.URL, family Family) (link Link, ok bool) {
	if u != nil && isGistHost(u.Host) {
		return parseGist(u, family)
	}
	if !isRepositoryOrigin(u, family) {
		return Link{}, false
	}
	segs := pathSegments(u.EscapedPath())
	owner, repo := stripGitSuffix(segs[0]), stripGitSuffix(segs[1])
	if owner == "" || repo == "" {
		return Link{}, false
	}
	link = Link{Kind: KindGitHub, Base: family.Origin, Project: owner + "/" + repo, Anchor: u.Fragment}
	if rawHost(u.Host, family) {
		return rawHostLink(link, segs)
	}
	return siteLink(link, segs)
}

// isRepositoryOrigin accepts only a plain https URL of the family with the two
// segments every repository link starts with.
func isRepositoryOrigin(u *url.URL, family Family) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Host)
	if host != hostOf(family.Origin) && host != hostOf(family.rawBase()) {
		return false
	}
	return len(pathSegments(u.EscapedPath())) >= 2
}

// rawHost reports a link on the raw-content host, which has no site routes.
func rawHost(host string, family Family) bool {
	host = strings.ToLower(host)
	raw := family.rawBase()
	return raw != "" && host == hostOf(raw) && host != hostOf(family.Origin)
}

// rawHostLink reads the /{owner}/{repo}/{ref}/{path} shape of a raw host.
func rawHostLink(link Link, segs []string) (Link, bool) {
	if len(segs) < 4 {
		return Link{}, false
	}
	link.Shape = ShapeRaw
	link.RefPath = segs[2:]
	return link, true
}

// siteLink reads the site shapes: the repository root, and the tree, file and raw
// content routes off it.
func siteLink(link Link, segs []string) (Link, bool) {
	if siteRoutes[strings.ToLower(segs[0])] {
		return Link{}, false
	}
	if len(segs) == 2 {
		link.Shape = ShapeRoot
		return link, true
	}
	shape, ok := contentRoutes[strings.ToLower(segs[2])]
	if !ok || len(segs) < 4 {
		return Link{}, false
	}
	link.Shape = shape
	link.RefPath = segs[3:]
	return link, true
}

// pathSegments splits an escaped path and decodes each segment exactly once.
// A path is never cleaned: cleaning untrusted segments would hide the shape.
func pathSegments(escaped string) []string {
	raw := strings.Split(strings.Trim(escaped, "/"), "/")
	out := make([]string, 0, len(raw))
	for _, seg := range raw {
		if seg == "" {
			continue
		}
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			decoded = seg
		}
		out = append(out, decoded)
	}
	return out
}

// stripGitSuffix removes the clone suffix so a clone URL names the repository.
func stripGitSuffix(seg string) string {
	return strings.TrimSuffix(seg, ".git")
}

// githubRead is one repository read: the origin set of the entry that claimed the
// link, the project it names and the request capability every step shares.
type githubRead struct {
	family Family
	link   Link
	owner  string
	repo   string
	get    Get
}

// githubReadOf builds the read of a link one entry claimed.
func githubReadOf(family Family, l Link, get Get) githubRead {
	owner, repo, _ := strings.Cut(l.Project, "/")
	return githubRead{family: family, link: l, owner: owner, repo: repo, get: get}
}

// resolve turns the link's ref into a full commit id. Every later request
// addresses the commit, never the user's ref name.
func (r githubRead) resolve(ctx context.Context) (Revision, error) {
	if r.link.GistID != "" {
		return r.resolveGist(ctx)
	}
	if len(r.link.RefPath) == 0 {
		return r.defaultRevision(ctx)
	}
	// A link that carries a commit id needs no resolution at all.
	for i, seg := range r.link.RefPath {
		if isCommitID(seg) {
			return Revision{Commit: seg, Ref: seg, Segments: i + 1}, nil
		}
	}
	if r.link.RequestedRef != "" {
		return r.exactRevision(ctx, Revision{Ref: r.link.RequestedRef, Segments: 1})
	}
	// HEAD is the web UI's alias for the default branch, not a ref the interface
	// knows, so it resolves the same way a bare repository link does.
	if strings.EqualFold(r.link.RefPath[0], "HEAD") {
		rev, err := r.defaultRevision(ctx)
		if err != nil {
			return Revision{}, err
		}
		rev.Segments = 1
		return rev, nil
	}
	return r.resolveNamedRef(ctx)
}

// defaultRevision resolves the repository's default branch to its commit.
func (r githubRead) defaultRevision(ctx context.Context) (Revision, error) {
	repo, err := readJSON[githubRepo](ctx, r.get, KindGitHub, r.api(""), githubAccept)
	if err != nil {
		return Revision{}, err
	}
	branch := strings.TrimSpace(repo.DefaultBranch)
	if branch == "" {
		return Revision{}, errs.New(errs.Unreadable, "%s names no default branch", r.where())
	}
	return r.exactRevision(ctx, Revision{Ref: branch, Default: true})
}

func (r githubRead) exactRevision(ctx context.Context, rev Revision) (Revision, error) {
	commit, err := readJSON[githubCommit](ctx, r.get, KindGitHub, r.api("/commits/"+escapeSegment(rev.Ref)), githubAccept)
	if err != nil {
		return Revision{}, err
	}
	if commit.SHA == "" {
		return Revision{}, errs.New(errs.Unreadable, "%s ref %q has no commit", r.where(), rev.Ref)
	}
	rev.Commit = commit.SHA
	return rev, nil
}

// resolveNamedRef resolves a branch, a tag or a short commit id. A branch needs
// one refs lookup that carries the commit, so the usual file link costs one
// interface call; a tag costs the same when no branch matches the name.
func (r githubRead) resolveNamedRef(ctx context.Context) (Revision, error) {
	names, spaces, offset := refLookup(r.link.RefPath)
	if len(names) == 0 {
		return Revision{}, notFoundf("%s has no ref for %q", r.where(), strings.Join(r.link.RefPath, "/"))
	}
	for _, space := range spaces {
		query := space + "/" + escapeSegment(names[0])
		refs, err := readJSON[[]githubRef](ctx, r.get, KindGitHub, r.api("/git/matching-refs/"+query), githubAccept)
		if err != nil {
			return Revision{}, err
		}
		found, segments, ok := longestRef(refs, names, space)
		if !ok {
			continue
		}
		commit, err := r.derefRef(ctx, found)
		if err != nil {
			return Revision{}, err
		}
		return Revision{Commit: commit, Ref: shortRef(found.Ref), Segments: offset + segments}, nil
	}
	// A short commit id is not a ref, so it needs the commit endpoint.
	ref := strings.Join(names, "/")
	commit, err := readJSON[githubCommit](ctx, r.get, KindGitHub, r.api("/commits/"+escapeSegment(ref)), githubAccept)
	if err != nil || commit.SHA == "" {
		return Revision{}, notFoundf("%s has no ref %q", r.where(), ref)
	}
	return Revision{Commit: commit.SHA, Ref: ref, Segments: offset + len(names)}, nil
}

// refLookup returns the ref name segments, the ref spaces to search and how many
// URL segments precede the ref name. A URL that spelled refs/heads or refs/tags
// restricts the search to that space.
func refLookup(refPath []string) (names, spaces []string, offset int) {
	if len(refPath) >= 3 && refPath[0] == "refs" && (refPath[1] == "heads" || refPath[1] == "tags") {
		return refPath[2:], []string{refPath[1]}, 2
	}
	if len(refPath) == 0 {
		return nil, nil, 0
	}
	return refPath, []string{"heads", "tags"}, 0
}

// longestRef returns the longest ref name the path spells within one ref space,
// and how many name segments it took.
func longestRef(refs []githubRef, names []string, space string) (githubRef, int, bool) {
	var zero githubRef
	prefix := "refs/" + space + "/"
	for i := len(names); i >= 1; i-- {
		candidate := strings.Join(names[:i], "/")
		for _, ref := range refs {
			if strings.HasPrefix(ref.Ref, prefix) && shortRef(ref.Ref) == candidate {
				return ref, i, true
			}
		}
	}
	return zero, 0, false
}

// shortRef strips the ref space from a full ref name.
func shortRef(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")
}

// derefRef returns the commit a ref points at, following an annotated tag.
func (r githubRead) derefRef(ctx context.Context, ref githubRef) (string, error) {
	if ref.Object.Type != "tag" {
		return ref.Object.SHA, nil
	}
	tag, err := readJSON[githubRef](ctx, r.get, KindGitHub, r.api("/git/tags/"+escapeSegment(ref.Object.SHA)), githubAccept)
	if err != nil {
		return "", err
	}
	if tag.Object.SHA == "" {
		return "", notFoundf("%s: tag %s of %s resolves to no commit", r.link.Kind, shortRef(ref.Ref), r.link.Project)
	}
	return tag.Object.SHA, nil
}

// isCommitID reports a full 40-digit commit id, which needs no resolution.
func isCommitID(ref string) bool {
	if len(ref) != 40 {
		return false
	}
	for _, r := range ref {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// read builds the document for the resolved revision.
func (r githubRead) read(ctx context.Context, rev Revision, maxBytes int64) (content.Document, *client.Response, error) {
	limit := maxBytes
	if limit <= 0 {
		limit = maxGitHubParts
	}
	if r.link.GistID != "" {
		return r.readGist(ctx, rev, limit)
	}
	switch r.link.Shape {
	case ShapeRoot:
		return r.root(ctx, rev, limit)
	case ShapeTree:
		if r.link.contentPath(rev) == "" {
			return r.root(ctx, rev, limit)
		}
		return r.tree(ctx, rev, limit)
	default:
		return r.file(ctx, rev, limit)
	}
}

// file reads one file's bytes from the raw-content host.
func (r githubRead) file(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	path := r.link.contentPath(rev)
	resp, err := r.get(ctx, r.raw(rev.Commit, path), "*/*")
	if err != nil {
		return content.Document{}, nil, err
	}
	if resp.Truncated || int64(len(resp.Body)) > limit {
		return content.Document{}, resp, errs.New(errs.Unreadable, "%s/%s is larger than the %d byte limit",
			r.where(), path, limit).WithHint("raise --max-body-bytes to read it")
	}
	if err := checkText(resp.Body); err != nil {
		return content.Document{}, resp, errs.Wrap(errs.Unreadable, err, "%s/%s", r.where(), path)
	}
	return fileDocument(r.link, rev, path, resp.Body), resp, nil
}

// tree reads a directory listing, or the file a directory link points at.
func (r githubRead) tree(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	path := r.link.contentPath(rev)
	entries, resp, err := r.contents(ctx, rev, path)
	if err != nil {
		return content.Document{}, resp, err
	}
	if contentsFile(resp, entries) {
		return r.file(ctx, rev, limit)
	}
	return listingDocument(r.link, rev, path, entries), resp, nil
}

// root reads the repository metadata, its top-level listing and its README.
func (r githubRead) root(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	repo, resp, err := r.repoMeta(ctx)
	if err != nil {
		return content.Document{}, resp, err
	}
	entries, listingResp, err := r.contents(ctx, rev, "")
	if err != nil {
		return content.Document{}, listingResp, err
	}
	if listingResp != nil {
		resp = listingResp
	}
	readme := ""
	if name, ok := readmeName(entries); ok {
		readme = r.readREADME(ctx, rev, name, limit)
	}
	return rootDocument(r.link, rev, repo, entries, readme), resp, nil
}

// contents reads one contents payload and the response that carried it.
func (r githubRead) contents(ctx context.Context, rev Revision, path string) ([]githubEntry, *client.Response, error) {
	api, err := url.Parse(r.api("/contents/" + escapePath(path)))
	if err != nil {
		return nil, nil, errs.Wrap(errs.Unreadable, err, "%s: bad contents path %q", r.where(), path)
	}
	q := api.Query()
	q.Set("ref", rev.Commit)
	api.RawQuery = q.Encode()
	resp, err := r.get(ctx, api, githubAccept)
	if err != nil {
		return nil, nil, err
	}
	entries, err := decodeContents(resp.Body)
	return entries, resp, err
}

// repoMeta reads the repository record the root document quotes.
func (r githubRead) repoMeta(ctx context.Context) (githubRepo, *client.Response, error) {
	resp, err := r.get(ctx, parseURL(r.api("")), githubAccept)
	if err != nil {
		return githubRepo{}, nil, err
	}
	repo, err := decodeJSON[githubRepo](resp.Body)
	return repo, resp, err
}

// readREADME reads a README body. A README that cannot be read is a warning on
// the document, never a failed repository read.
func (r githubRead) readREADME(ctx context.Context, rev Revision, name string, limit int64) string {
	resp, err := r.get(ctx, r.raw(rev.Commit, name), "*/*")
	if err != nil || resp.Truncated || int64(len(resp.Body)) > limit || checkText(resp.Body) != nil {
		return ""
	}
	return string(resp.Body)
}

// api builds an interface URL of the family for a repository path.
func (r githubRead) api(suffix string) string {
	return hostURL(r.family.API, "/repos/"+escapePath(r.link.Project)+suffix)
}

// raw builds the raw-content URL of one revision and path. A deployment that
// serves its raw bytes on its own site host places /raw after the repository.
func (r githubRead) raw(commit, path string) *url.URL {
	base := r.family.rawBase()
	tail := "/" + escapePath(r.link.Project)
	if r.family.enterprise() {
		base = hostOf(base)
		tail += "/raw"
	}
	return parseURL(hostURL(base, tail+"/"+escapeSegment(commit)+"/"+escapePath(path)))
}

// where names the repository and its kind in a message.
func (r githubRead) where() string {
	return string(r.link.Kind) + ": " + r.link.Project
}

// checkText refuses a body that is not readable text.
func checkText(body []byte) error {
	if bytes := len(body); bytes > 0 && bytes < 8000 && strings.IndexByte(string(body), 0) >= 0 {
		return errs.New(errs.Unreadable, "body holds a NUL byte, so it is not text")
	}
	if !utf8.Valid(body) {
		return errs.New(errs.Unreadable, "body is not valid UTF-8")
	}
	return nil
}

// githubHost is the seam adapter of the GitHub kind.
type githubHost struct{ f *Fetcher }

// Kind names the kind this adapter implements.
func (githubHost) Kind() Kind { return KindGitHub }

// Parse reads the GitHub URL grammar.
func (githubHost) Parse(u *url.URL, family Family) (Link, bool) {
	return ParseGitHubRepo(u, family)
}

// Resolve turns the link's ref and path tail into one commit.
func (h githubHost) Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error) {
	return githubReadOf(h.f.family(e), l, get).resolve(ctx)
}

// Read builds the document for the resolved revision.
func (h githubHost) Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error) {
	return githubReadOf(h.f.family(e), l, get).read(ctx, rev, limit)
}

// Scheme is the authorization form GitHub requires; an empty token sends none.
func (githubHost) Scheme(token string) (header, value string) {
	if token == "" {
		return "", ""
	}
	return "Authorization", "Bearer " + token
}
