package fetch

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/output"
)

// defaultGitHubHost is the deployment a link belongs to when no credential
// declares another one. Nothing else is guessed from a host name.
const defaultGitHubHost = "github.com"

// maxGitHubParts caps the summed payload of a composite document.
const maxGitHubParts int64 = 8 << 20

// GitHubFamily is the host set of one GitHub deployment. Each field is a host
// with an optional path prefix, because an enterprise deployment serves its
// interface under /api/v3 on the same host as its pages.
type GitHubFamily struct {
	Site    string
	API     string
	Raw     string
	Archive string
	// Enterprise reports a deployment that serves raw content from its own
	// host path instead of a dedicated raw host.
	Enterprise bool
}

// familyFor maps a declared GitHub host to its family. github.com is the only
// host with hardcoded siblings; every other host stands for itself.
func familyFor(host string) GitHubFamily {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, "/")
	if host == "" || host == defaultGitHubHost {
		return GitHubFamily{
			Site:    defaultGitHubHost,
			API:     "api.github.com",
			Raw:     "raw.githubusercontent.com",
			Archive: "codeload.github.com",
		}
	}
	return GitHubFamily{Site: host, API: host + "/api/v3", Raw: host, Archive: host, Enterprise: true}
}

// hostsOf returns every host of the family, split from any prefix.
func (g GitHubFamily) hostsOf() []string {
	out := make([]string, 0, 4)
	for _, base := range []string{g.Site, g.API, g.Raw, g.Archive} {
		if base == "" {
			continue
		}
		out = append(out, hostOf(base))
	}
	return out
}

// allows reports whether a request to host may carry the family credential.
func (g GitHubFamily) allows(host string) bool {
	host = strings.ToLower(host)
	for _, allowed := range g.hostsOf() {
		if host == allowed {
			return true
		}
	}
	return false
}

// matches reports whether host is the site or the raw host of the family.
func (g GitHubFamily) matches(host string) bool {
	host = strings.ToLower(host)
	return host == hostOf(g.Site) || host == hostOf(g.Raw)
}

// hostOf returns the host part of a base that may carry a path prefix.
func hostOf(base string) string {
	if i := strings.IndexByte(base, '/'); i >= 0 {
		return strings.ToLower(base[:i])
	}
	return strings.ToLower(base)
}

// LinkKind is the shape of a repository link.
type LinkKind string

// The link shapes the path recognizes.
const (
	LinkRoot LinkKind = "root"
	LinkTree LinkKind = "tree"
	LinkBlob LinkKind = "blob"
	LinkRaw  LinkKind = "raw"
)

// GitHubLink is a parsed repository URL. Ref keeps the ref as written; the
// revision it points at is resolved separately, because GitHub's URL grammar
// cannot tell a slash-bearing ref from a path.
type GitHubLink struct {
	Family GitHubFamily
	Owner  string
	Repo   string
	Ref    string
	Kind   LinkKind
	Path   string
	// RefPath is the unterminated remainder of a tree, blob or raw link: the
	// ref and the path inside the repository, not yet split.
	RefPath []string
	Anchor  string
}

// ResolvedRevision is the commit every request of one read uses. Segments is how
// many RefPath segments the ref took, so the path inside the repository starts
// after them, whatever shape the URL spelled.
type ResolvedRevision struct {
	Commit   string
	Ref      string
	Branch   string
	Segments int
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
var contentRoutes = map[string]LinkKind{"tree": LinkTree, "blob": LinkBlob, "raw": LinkRaw}

// ParseGitHubRepo reports whether the URL is repository content of the family,
// and the parsed link. A shape it does not recognize is not a link.
func ParseGitHubRepo(u *url.URL, family GitHubFamily) (link GitHubLink, ok bool) {
	if !isRepositoryOrigin(u, family) {
		return GitHubLink{}, false
	}
	segs := pathSegments(u.EscapedPath())
	link = GitHubLink{Family: family, Owner: stripGitSuffix(segs[0]), Repo: stripGitSuffix(segs[1]), Anchor: u.Fragment}
	if link.Owner == "" || link.Repo == "" {
		return GitHubLink{}, false
	}
	if rawHost(u.Host, family) {
		return rawHostLink(link, segs)
	}
	return siteLink(link, segs)
}

// isRepositoryOrigin accepts only a plain https URL of the family with the two
// segments every repository link starts with.
func isRepositoryOrigin(u *url.URL, family GitHubFamily) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Host)
	if host != hostOf(family.Site) && host != hostOf(family.Raw) {
		return false
	}
	return len(pathSegments(u.EscapedPath())) >= 2
}

// rawHost reports a link on the raw-content host, which has no site routes.
func rawHost(host string, family GitHubFamily) bool {
	host = strings.ToLower(host)
	return host == hostOf(family.Raw) && host != hostOf(family.Site)
}

// rawHostLink reads the /{owner}/{repo}/{ref}/{path} shape of a raw host.
func rawHostLink(link GitHubLink, segs []string) (GitHubLink, bool) {
	if len(segs) < 4 {
		return GitHubLink{}, false
	}
	link.Kind = LinkRaw
	link.RefPath = segs[2:]
	return link, true
}

// siteLink reads the site shapes: the repository root, and the tree, blob and
// raw content routes off it.
func siteLink(link GitHubLink, segs []string) (GitHubLink, bool) {
	if siteRoutes[strings.ToLower(segs[0])] {
		return GitHubLink{}, false
	}
	if len(segs) == 2 {
		link.Kind = LinkRoot
		return link, true
	}
	kind, ok := contentRoutes[strings.ToLower(segs[2])]
	if !ok || len(segs) < 4 {
		return GitHubLink{}, false
	}
	link.Kind = kind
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

// ResolveRevision turns the link's ref into a full commit id. Every later
// request addresses the commit, never the user's ref name.
func (f *Fetcher) resolveRevision(ctx context.Context, link GitHubLink, get GitHubGet) (ResolvedRevision, error) {
	if len(link.RefPath) == 0 {
		return f.defaultRevision(ctx, link, get)
	}
	// A link that carries a commit id needs no resolution at all.
	for i, seg := range link.RefPath {
		if isCommitID(seg) {
			return ResolvedRevision{Commit: seg, Ref: seg, Segments: i + 1}, nil
		}
	}
	// HEAD is the web UI's alias for the default branch, not a ref the
	// interface knows, so it resolves the same way a bare repository link does.
	if strings.EqualFold(link.RefPath[0], "HEAD") {
		rev, err := f.defaultRevision(ctx, link, get)
		if err != nil {
			return ResolvedRevision{}, err
		}
		rev.Segments = 1
		return rev, nil
	}
	return f.resolveNamedRef(ctx, link, get)
}

// defaultRevision resolves the repository's default branch to its commit.
func (f *Fetcher) defaultRevision(ctx context.Context, link GitHubLink, get GitHubGet) (ResolvedRevision, error) {
	repo, err := readJSON[githubRepo](ctx, get, f.githubAPI(link, ""), githubAccept)
	if err != nil {
		return ResolvedRevision{}, err
	}
	branch := strings.TrimSpace(repo.DefaultBranch)
	if branch == "" {
		return ResolvedRevision{}, errs.New(errs.Unreadable, "github: %s/%s names no default branch", link.Owner, link.Repo)
	}
	commit, err := readJSON[githubCommit](ctx, get, f.githubAPI(link, "/commits/"+escapeSegment(branch)), githubAccept)
	if err != nil {
		return ResolvedRevision{}, err
	}
	if commit.SHA == "" {
		return ResolvedRevision{}, errs.New(errs.Unreadable, "github: %s/%s default branch %q has no commit", link.Owner, link.Repo, branch)
	}
	return ResolvedRevision{Commit: commit.SHA, Ref: branch, Branch: branch}, nil
}

// resolveNamedRef resolves a branch, a tag or a short commit id. A branch needs
// one refs lookup that carries the commit, so the usual file link costs one
// interface call; a tag costs the same when no branch matches the name.
func (f *Fetcher) resolveNamedRef(ctx context.Context, link GitHubLink, get GitHubGet) (ResolvedRevision, error) {
	names, spaces, offset := refLookup(link.RefPath)
	if len(names) == 0 {
		return ResolvedRevision{}, notFoundf("github: %s/%s has no ref for %q", link.Owner, link.Repo, strings.Join(link.RefPath, "/"))
	}
	for _, space := range spaces {
		query := space + "/" + escapeSegment(names[0])
		refs, err := readJSON[[]githubRef](ctx, get, f.githubAPI(link, "/git/matching-refs/"+query), githubAccept)
		if err != nil {
			return ResolvedRevision{}, err
		}
		found, segments, ok := longestRef(refs, names, space)
		if !ok {
			continue
		}
		commit, err := f.derefRef(ctx, link, found, get)
		if err != nil {
			return ResolvedRevision{}, err
		}
		return ResolvedRevision{Commit: commit, Ref: shortRef(found.Ref), Segments: offset + segments}, nil
	}
	// A short commit id is not a ref, so it needs the commit endpoint.
	ref := strings.Join(names, "/")
	commit, err := readJSON[githubCommit](ctx, get, f.githubAPI(link, "/commits/"+escapeSegment(ref)), githubAccept)
	if err != nil || commit.SHA == "" {
		return ResolvedRevision{}, notFoundf("github: %s/%s has no ref %q", link.Owner, link.Repo, ref)
	}
	return ResolvedRevision{Commit: commit.SHA, Ref: ref, Segments: offset + len(names)}, nil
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
func (f *Fetcher) derefRef(ctx context.Context, link GitHubLink, ref githubRef, get GitHubGet) (string, error) {
	if ref.Object.Type != "tag" {
		return ref.Object.SHA, nil
	}
	tag, err := readJSON[githubRef](ctx, get, f.githubAPI(link, "/git/tags/"+escapeSegment(ref.Object.SHA)), githubAccept)
	if err != nil {
		return "", err
	}
	if tag.Object.SHA == "" {
		return "", notFoundf("github: tag %s of %s/%s resolves to no commit", shortRef(ref.Ref), link.Owner, link.Repo)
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

// ReadRepository builds the document for a repository link.
func (f *Fetcher) readRepository(ctx context.Context, link GitHubLink, get GitHubGet, maxBytes int64) (content.Document, *client.Response, error) {
	resolved, err := f.resolveRevision(ctx, link, get)
	if err != nil {
		return content.Document{}, nil, err
	}
	limit := maxBytes
	if limit <= 0 {
		limit = maxGitHubParts
	}
	switch link.Kind {
	case LinkRoot:
		return f.readRoot(ctx, link, resolved, get, limit)
	case LinkTree:
		if resolved.Segments == len(link.RefPath) {
			return f.readRoot(ctx, link, resolved, get, limit)
		}
		return f.readTree(ctx, link, resolved, get, limit)
	default:
		return f.readFile(ctx, link, resolved, get, limit)
	}
}

// readFile reads one file's bytes from the raw-content host.
func (f *Fetcher) readFile(ctx context.Context, link GitHubLink, rev ResolvedRevision, get GitHubGet, limit int64) (content.Document, *client.Response, error) {
	path := link.contentPath(rev)
	resp, err := get(ctx, f.githubRaw(link, rev.Commit, path), "*/*")
	if err != nil {
		return content.Document{}, nil, err
	}
	if resp.Truncated || int64(len(resp.Body)) > limit {
		return content.Document{}, resp, errs.New(errs.Unreadable, "github: %s/%s/%s is larger than the %d byte limit",
			link.Owner, link.Repo, path, limit).WithHint("raise --max-body-bytes to read it")
	}
	if err := checkText(resp.Body); err != nil {
		return content.Document{}, resp, errs.Wrap(errs.Unreadable, err, "github: %s/%s/%s", link.Owner, link.Repo, path)
	}
	doc := fileDocument(link, rev, path, resp.Body)
	return doc, resp, nil
}

// readTree reads a directory listing, or the file a directory link points at.
func (f *Fetcher) readTree(ctx context.Context, link GitHubLink, rev ResolvedRevision, get GitHubGet, limit int64) (content.Document, *client.Response, error) {
	path := link.contentPath(rev)
	entries, resp, err := f.readContents(ctx, link, rev, path, get)
	if err != nil {
		return content.Document{}, resp, err
	}
	if kindOf(entries) == "file" {
		return f.readFile(ctx, link, rev, get, limit)
	}
	doc := listingDocument(link, rev, path, entries)
	return doc, resp, nil
}

// readRoot reads the repository metadata, its top-level listing and its README.
func (f *Fetcher) readRoot(ctx context.Context, link GitHubLink, rev ResolvedRevision, get GitHubGet, limit int64) (content.Document, *client.Response, error) {
	repo, resp, err := f.readRepoMeta(ctx, link, get)
	if err != nil {
		return content.Document{}, resp, err
	}
	entries, listingResp, err := f.readContents(ctx, link, rev, "", get)
	if err != nil {
		return content.Document{}, listingResp, err
	}
	if listingResp != nil {
		resp = listingResp
	}
	readme := ""
	if name, ok := readmeName(entries); ok {
		readme = f.readREADME(ctx, link, rev, name, get, limit)
	}
	doc := rootDocument(link, rev, repo, entries, readme)
	return doc, resp, nil
}

// readContents reads one contents payload and the response that carried it.
func (f *Fetcher) readContents(ctx context.Context, link GitHubLink, rev ResolvedRevision, path string, get GitHubGet) ([]githubEntry, *client.Response, error) {
	api, err := url.Parse(f.githubAPI(link, "/contents/"+escapePath(path)))
	if err != nil {
		return nil, nil, errs.Wrap(errs.Unreadable, err, "github: bad contents path %q", path)
	}
	q := api.Query()
	q.Set("ref", rev.Commit)
	api.RawQuery = q.Encode()
	resp, err := get(ctx, api, githubAccept)
	if err != nil {
		return nil, nil, err
	}
	entries, err := decodeContents(resp.Body)
	return entries, resp, err
}

// readRepoMeta reads the repository record the root document quotes.
func (f *Fetcher) readRepoMeta(ctx context.Context, link GitHubLink, get GitHubGet) (githubRepo, *client.Response, error) {
	api, err := url.Parse(f.githubAPI(link, ""))
	if err != nil {
		return githubRepo{}, nil, errs.Wrap(errs.Unreadable, err, "github: bad repository path")
	}
	resp, err := get(ctx, api, githubAccept)
	if err != nil {
		return githubRepo{}, nil, err
	}
	repo, err := decodeJSON[githubRepo](resp.Body)
	return repo, resp, err
}

// readREADME reads a README body. A README that cannot be read is a warning on
// the document, never a failed repository read.
func (f *Fetcher) readREADME(ctx context.Context, link GitHubLink, rev ResolvedRevision, name string, get GitHubGet, limit int64) string {
	resp, err := get(ctx, f.githubRaw(link, rev.Commit, name), "*/*")
	if err != nil || resp.Truncated || int64(len(resp.Body)) > limit || checkText(resp.Body) != nil {
		return ""
	}
	return string(resp.Body)
}

// contentPath returns the path inside the repository for a tree, blob or raw
// link, starting after the segments the resolved ref took.
func (l GitHubLink) contentPath(rev ResolvedRevision) string {
	if rev.Segments <= 0 || rev.Segments > len(l.RefPath) {
		return ""
	}
	return strings.Join(l.RefPath[rev.Segments:], "/")
}

// githubAPI builds an interface URL of the family for a repository path.
func (f *Fetcher) githubAPI(link GitHubLink, suffix string) string {
	return githubURL(link.Family.API, "/repos/"+escapeSegment(link.Owner)+"/"+escapeSegment(link.Repo)+suffix)
}

// githubRaw builds the raw-content URL of one revision and path.
func (f *Fetcher) githubRaw(link GitHubLink, commit, path string) *url.URL {
	rev := escapeSegment(commit)
	tail := escapePath(path)
	if link.Family.Enterprise {
		return parseURL(githubURL(link.Family.Raw, "/"+escapeSegment(link.Owner)+"/"+escapeSegment(link.Repo)+"/raw/"+rev+"/"+tail))
	}
	return parseURL(githubURL(link.Family.Raw, "/"+escapeSegment(link.Owner)+"/"+escapeSegment(link.Repo)+"/"+rev+"/"+tail))
}

// githubURL joins a host base, which may carry a path prefix, with a path.
func githubURL(base, path string) string {
	host, prefix := base, ""
	if i := strings.IndexByte(base, '/'); i >= 0 {
		host, prefix = base[:i], base[i:]
	}
	return "https://" + host + prefix + path
}

// escapeSegment escapes one path segment.
func escapeSegment(seg string) string { return url.PathEscape(seg) }

// escapePath escapes each segment of a repository path and keeps the slashes.
func escapePath(path string) string {
	if path == "" {
		return ""
	}
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for i := range segs {
		segs[i] = url.PathEscape(segs[i])
	}
	return strings.Join(segs, "/")
}

// parseURL parses a URL this package built itself.
func parseURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		return &url.URL{Scheme: "https", Host: defaultGitHubHost, Path: raw}
	}
	return u
}

// GitHubGet performs one request of the repository path.
type GitHubGet func(ctx context.Context, u *url.URL, accept string) (*client.Response, error)

// githubGetter builds the request capability of one read: the token travels to
// the family hosts only, cookies and explicit headers never travel at all.
func (f *Fetcher) githubGetter(family GitHubFamily, cred *GitHubCredential) GitHubGet {
	cred = githubToken(family, cred)
	return func(ctx context.Context, u *url.URL, accept string) (*client.Response, error) {
		if u == nil || u.Scheme != "https" || !family.allows(u.Host) {
			return nil, errs.New(errs.Network, "refusing to send the GitHub credential of %s to %s", family.Site, hostOf(u.Host))
		}
		header := http.Header{}
		if accept != "" {
			header.Set("Accept", accept)
		}
		if cred != nil && cred.Token != "" {
			header.Set("Authorization", "Bearer "+cred.Token)
		}
		resp, err := f.Client.Do(ctx, &client.Request{
			Method:   http.MethodGet,
			URL:      u,
			Header:   header,
			Redirect: familyRedirect(family),
		})
		if err != nil {
			return nil, err
		}
		if refusal := classifyRefusal(resp, family, cred); refusal != nil {
			return nil, refusal.AsError()
		}
		return resp, nil
	}
}

// GitHubApplies reports whether the URL is repository content of the
// credential's deployment. A caller uses it to label the envelope and to key the
// cache by the credential that really answers, so an anonymous read never
// claims a token it did not use.
func GitHubApplies(rawURL string, cred *GitHubCredential) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	family := familyFor(cred.host())
	if !family.matches(strings.ToLower(u.Host)) {
		return false
	}
	_, ok := ParseGitHubRepo(u, family)
	return ok
}

// githubToken returns the credential that may answer for this family. A token
// declared for another deployment never answers here: the URL is read as the
// anonymous family it belongs to instead.
func githubToken(family GitHubFamily, cred *GitHubCredential) *GitHubCredential {
	if cred == nil || cred.Token == "" || !family.matches(cred.host()) {
		return nil
	}
	return cred
}

// familyRedirect vetoes a redirect hop that leaves the family.
func familyRedirect(family GitHubFamily) func(*url.URL) error {
	return func(to *url.URL) error {
		if to == nil || !family.allows(to.Host) {
			return errs.New(errs.Network, "refusing to follow a redirect off %s", family.Site)
		}
		return nil
	}
}

// GitHubCredential is the token of one GitHub deployment and where it came from.
type GitHubCredential struct {
	Token  string
	Host   string
	Source string
}

// host returns the declared host, or the default one.
func (c *GitHubCredential) host() string {
	if c == nil || strings.TrimSpace(c.Host) == "" {
		return defaultGitHubHost
	}
	return c.Host
}

// source labels the credential in messages, never by value.
func (c *GitHubCredential) source() string {
	if c == nil || strings.TrimSpace(c.Source) == "" {
		return "none"
	}
	return c.Source
}

// github runs the repository path for a link of the family, reporting false
// when the URL is not repository content.
func (f *Fetcher) github(ctx context.Context, target *url.URL, o Options, start time.Time) (res Result, mode string, resp *client.Response, handled bool, err error) {
	if (o.Method != "" && o.Method != http.MethodGet) || len(o.Body) > 0 || o.RawHTML {
		return Result{}, "", nil, false, nil
	}
	family, ok := f.githubFamilyOf(target, o.GitHub)
	if !ok {
		return Result{}, "", nil, false, nil
	}
	link, ok := ParseGitHubRepo(target, family)
	if !ok {
		return Result{}, "", nil, false, nil
	}
	get := f.githubGetter(family, o.GitHub)
	doc, resp, err := f.readRepository(ctx, link, get, o.MaxBody)
	if err != nil {
		return Result{}, "", resp, true, err
	}
	report, err := scanBody(doc, sourceOf(doc, resp), o)
	if err != nil {
		return Result{}, "", resp, true, err
	}
	doc.Markdown = report.Markdown
	if resp != nil {
		resp.FinalURL = target
	}
	res = f.result(doc, output.ModeProvider, resp, o, start, report.Report)
	return res, output.ModeProvider, resp, true, nil
}

// sourceOf returns the markup the guard reads: the payload, not the rendered
// document, so a listing's names are scanned as they arrived.
func sourceOf(doc content.Document, resp *client.Response) []byte {
	if len(doc.SourceMarkup) > 0 {
		return doc.SourceMarkup
	}
	if resp != nil {
		return resp.Body
	}
	return nil
}

// githubFamilyOf picks the family a URL belongs to. Without a credential only
// github.com is a repository host, so a random two-segment URL stays a page.
func (f *Fetcher) githubFamilyOf(target *url.URL, cred *GitHubCredential) (GitHubFamily, bool) {
	if target == nil {
		return GitHubFamily{}, false
	}
	host := strings.ToLower(target.Host)
	if cred != nil && cred.Token != "" {
		if family := f.familyFor(cred.host()); family.matches(host) {
			return family, true
		}
	}
	// The test override maps the URL's own host; the built-in map does not, so a
	// random two-segment https URL stays a page.
	if f.FamilyMap != nil {
		if family := f.FamilyMap(host); family.matches(host) {
			return family, true
		}
	}
	family := f.familyFor(defaultGitHubHost)
	return family, family.matches(host)
}

// familyFor maps a declared host through the optional test override.
func (f *Fetcher) familyFor(host string) GitHubFamily {
	if f.FamilyMap != nil {
		return f.FamilyMap(host)
	}
	return familyFor(host)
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

// classifyRefusal maps one answer to its class, or nil when the answer is usable.
func classifyRefusal(resp *client.Response, family GitHubFamily, cred *GitHubCredential) *Refusal {
	if resp == nil || (resp.Status >= 200 && resp.Status <= 299) {
		return nil
	}
	endpoint := family.Site
	if resp.FinalURL != nil {
		endpoint = hostOf(resp.FinalURL.Host) + shapeOf(resp.FinalURL)
	}
	refusal := &Refusal{Status: resp.Status, Endpoint: endpoint, Source: cred.source()}
	switch classifyStatus(resp) {
	case RefusalQuota:
		refusal.Class = RefusalQuota
		refusal.ResetAt = resetTime(resp.Header)
	case RefusalCredential:
		refusal.Class = RefusalCredential
	case RefusalNotFound:
		refusal.Class = RefusalNotFound
	default:
		refusal.Class = RefusalNetwork
	}
	return refusal
}

// RefusalClass names why GitHub refused a request.
type RefusalClass string

// The refusal classes, each with its own exit code.
const (
	RefusalNotFound   RefusalClass = "not-found"
	RefusalCredential RefusalClass = "credential"
	RefusalQuota      RefusalClass = "quota"
	RefusalNetwork    RefusalClass = "network"
)

// Refusal is one classified refusal. It is returned as a coded error, so a
// refusal can never become a document or an archived version.
type Refusal struct {
	Class    RefusalClass
	Status   int
	Endpoint string
	Source   string
	ResetAt  time.Time
}

// Error renders the refusal in words an agent can branch on.
func (r *Refusal) Error() string {
	switch r.Class {
	case RefusalQuota:
		if r.ResetAt.IsZero() {
			return "github quota exhausted for " + r.Source + " at " + r.Endpoint
		}
		return "github quota exhausted for " + r.Source + " at " + r.Endpoint + "; resets at " + r.ResetAt.UTC().Format(time.RFC3339)
	case RefusalCredential:
		return "github credential rejected by " + r.Endpoint + " (source: " + r.Source + ")"
	case RefusalNotFound:
		if r.Source == "none" {
			return "not found: " + r.Endpoint + " (may be private; set [github].token or JGET_GITHUB_TOKEN)"
		}
		return "not found: " + r.Endpoint + ", or not visible to credential " + r.Source
	default:
		return "network failure reaching " + r.Endpoint + " (http " + strconv.Itoa(r.Status) + ")"
	}
}

// code is the exit code the class carries.
func (r *Refusal) code() errs.Code {
	switch r.Class {
	case RefusalNotFound:
		return errs.NotFound
	case RefusalCredential:
		return errs.Auth
	case RefusalQuota:
		return errs.Busy
	default:
		return errs.Network
	}
}

// AsError returns the coded error a caller returns to the CLI.
func (r *Refusal) AsError() error {
	return errs.New(r.code(), "%s", r.Error()).WithHint("%s", r.hint())
}

// hint names the next move without naming the secret.
func (r *Refusal) hint() string {
	switch r.Class {
	case RefusalQuota:
		return "wait until the reset time, or use a token with a higher quota"
	case RefusalCredential:
		return "check [github].token or JGET_GITHUB_TOKEN"
	case RefusalNotFound:
		return "check the repository, the ref and the path"
	default:
		return "check the network and the GitHub status page"
	}
}

// classifyStatus maps one answer to its class.
func classifyStatus(resp *client.Response) RefusalClass {
	if quotaExhausted(resp) {
		return RefusalQuota
	}
	switch resp.Status {
	case http.StatusUnauthorized:
		return RefusalCredential
	case http.StatusForbidden:
		return RefusalCredential
	case http.StatusNotFound, http.StatusGone:
		return RefusalNotFound
	default:
		return RefusalNetwork
	}
}

// quotaExhausted reports the signals GitHub sends with a spent quota.
func quotaExhausted(resp *client.Response) bool {
	if resp.Status == http.StatusTooManyRequests {
		return true
	}
	if resp.Status != http.StatusForbidden {
		return false
	}
	if strings.TrimSpace(resp.Header.Get("Retry-After")) != "" {
		return true
	}
	if strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")), "zero")
}

// resetTime reads the reset moment out of the quota headers.
func resetTime(h http.Header) time.Time {
	if reset := strings.TrimSpace(h.Get("X-RateLimit-Reset")); reset != "" {
		if secs, err := strconv.ParseInt(reset, 10, 64); err == nil && secs > 0 {
			return time.Unix(secs, 0).UTC()
		}
	}
	if retry := strings.TrimSpace(h.Get("Retry-After")); retry != "" {
		if secs, err := strconv.Atoi(retry); err == nil && secs >= 0 {
			return time.Now().UTC().Add(time.Duration(secs) * time.Second).Truncate(time.Second)
		}
		if at, err := http.ParseTime(retry); err == nil {
			return at.UTC()
		}
	}
	return time.Time{}
}

// shapeOf names an endpoint by its path shape, never by its query.
func shapeOf(u *url.URL) string {
	segs := pathSegments(u.EscapedPath())
	if len(segs) == 0 {
		return "/"
	}
	return "/" + segs[0] + "/..."
}

// notFoundf builds the not-found error of this path.
func notFoundf(format string, args ...any) error {
	return errs.New(errs.NotFound, format, args...)
}

// githubHost is the seam adapter of the GitHub kind. Every method delegates to
// the code that existed before the seam, so the answers stay identical.
type githubHost struct{ f *Fetcher }

// Kind names the kind this adapter implements.
func (githubHost) Kind() Kind { return KindGitHub }

// Parse reads the GitHub URL grammar.
func (githubHost) Parse(u *url.URL, family Family) (Link, bool) {
	return ParseGitHubRepo(u, family)
}

// Resolve turns the link's ref and path tail into one commit.
func (h githubHost) Resolve(ctx context.Context, _ Entry, l Link, get Get) (Revision, error) {
	return h.f.resolveRevision(ctx, l, get)
}

// Read builds the document for the resolved revision.
func (h githubHost) Read(ctx context.Context, _ Entry, l Link, _ Revision, get Get, limit int64) (content.Document, *client.Response, error) {
	return h.f.readRepository(ctx, l, get, limit)
}

// Scheme is the authorization form GitHub requires; an empty token sends none.
func (githubHost) Scheme(token string) (header, value string) {
	if token == "" {
		return "", ""
	}
	return "Authorization", "Bearer " + token
}
