package fetch

import (
	"context"
	"net/url"
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// gitlabAccept asks the interface for its documented JSON form.
const gitlabAccept = "application/json"

// gitlabMinProject is the shortest project path: a namespace and a project.
const gitlabMinProject = 2

// maxGitLabParts caps the summed payload of a composite document.
const maxGitLabParts int64 = 8 << 20

// gitlabRoutes are the content keywords of a page path; any other keyword after
// the marker names a page, not repository content.
var gitlabRoutes = map[string]Shape{"tree": ShapeTree, "blob": ShapeFile, "raw": ShapeRaw}

// gitlabPageKeywords name the site namespaces and the project pages a markerless
// tail can spell; such a link keeps the page path (FR-012).
var gitlabPageKeywords = map[string]bool{
	"issues": true, "merge_requests": true, "wikis": true, "commits": true,
	"tags": true, "tree": true, "blob": true, "raw": true, "activity": true,
	"snippets": true, "boards": true, "pipelines": true, "releases": true,
	"branches": true, "settings": true, "explore": true, "users": true,
	"groups": true, "help": true, "search": true, "admin": true,
	"dashboard": true, "projects": true,
}

// gitlabReadmeNames is the order a deployment's README is looked for in.
var gitlabReadmeNames = []string{"README.md", "readme.md", "README", "README.rst"}

// gitlabProject is the project record the root document and the default branch
// read.
type gitlabProject struct {
	PathWithNamespace string `json:"path_with_namespace"`
	DefaultBranch     string `json:"default_branch"`
	Description       string `json:"description"`
	Visibility        string `json:"visibility"`
}

// gitlabCommit is a resolved revision.
type gitlabCommit struct {
	ID string `json:"id"`
}

// gitlabEntry is one tree entry, in GitLab's own type spelling.
type gitlabEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// gitlabHost reads a GitLab deployment: the page grammar uses the /-/ marker and
// subgroup projects are one path, so parsing alone cannot always tell a project
// from a directory and Resolve settles it.
type gitlabHost struct{ f *Fetcher }

// Kind names the kind this adapter implements.
func (gitlabHost) Kind() Kind { return KindGitLab }

// Parse reads the GitLab URL grammar. A link without the /-/ marker cannot be
// split into project and path, so it carries its whole tail and Resolve probes.
func (gitlabHost) Parse(u *url.URL, family Family) (Link, bool) {
	if u == nil || u.Scheme != "https" || u.User != nil || strings.ToLower(u.Host) != hostOf(family.Origin) {
		return Link{}, false
	}
	segs := pathSegments(u.EscapedPath())
	if len(segs) < gitlabMinProject {
		return Link{}, false
	}
	link := Link{Kind: KindGitLab, Base: family.Origin, Anchor: u.Fragment}
	if marker := gitlabMarker(segs); marker >= 0 {
		return gitlabMarkedLink(link, segs, marker)
	}
	if strings.HasSuffix(segs[len(segs)-1], ".git") {
		return Link{}, false
	}
	if legacy, ok := gitlabLegacyLink(link, segs); ok {
		return legacy, true
	}
	if gitlabPageLink(segs) {
		return Link{}, false
	}
	link.Shape = ShapeRoot
	link.Tail = segs
	return link, true
}

// gitlabPageLink reports a markerless tail that spells a page: a site namespace or
// a page route after the project. A content route with a ref keeps the probe.
func gitlabPageLink(segs []string) bool {
	if gitlabPageKeywords[strings.ToLower(segs[0])] {
		return true
	}
	for i := gitlabMinProject; i < len(segs); i++ {
		seg := strings.ToLower(segs[i])
		if _, isRoute := gitlabRoutes[seg]; isRoute && i+1 < len(segs) {
			return false
		}
		if gitlabPageKeywords[seg] {
			return true
		}
	}
	return false
}

// gitlabMarker returns the index of the /-/ marker, or -1.
func gitlabMarker(segs []string) int {
	for i, seg := range segs {
		if seg == "-" {
			return i
		}
	}
	return -1
}

// gitlabMarkedLink reads a link that carries the marker: the project ends there,
// so a subgroup path is one project.
func gitlabMarkedLink(link Link, segs []string, marker int) (Link, bool) {
	if marker < gitlabMinProject {
		return Link{}, false
	}
	link.Project = strings.Join(segs[:marker], "/")
	rest := segs[marker+1:]
	if len(rest) == 0 {
		link.Shape = ShapeRoot
		return link, true
	}
	shape, ok := gitlabRoutes[strings.ToLower(rest[0])]
	if !ok || len(rest) < 2 {
		return Link{}, false
	}
	link.RefPath = rest[1:]
	link.Shape = gitlabContentShape(shape, link.RefPath)
	return link, true
}

// gitlabLegacyLink reads the pre-marker shape, which spells a two-segment project
// before the content keyword; a deeper project is left to the probe.
func gitlabLegacyLink(link Link, segs []string) (Link, bool) {
	if len(segs) < 4 {
		return Link{}, false
	}
	shape, ok := gitlabRoutes[strings.ToLower(segs[2])]
	if !ok {
		return Link{}, false
	}
	link.Project = segs[0] + "/" + segs[1]
	link.RefPath = segs[3:]
	link.Shape = gitlabContentShape(shape, link.RefPath)
	return link, true
}

// gitlabContentShape names the shape a content keyword and its tail spell. A tail
// that ends on the ref is a tree link, because a file needs a path.
func gitlabContentShape(shape Shape, refPath []string) Shape {
	if len(refPath) == 1 && shape != ShapeTree {
		return ShapeTree
	}
	return shape
}

// Resolve turns a link's ref and path tail into one commit.
func (h gitlabHost) Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error) {
	return gitlabReadOf(h.f.family(e), l, get).resolve(ctx)
}

// Read builds the document for the resolved revision.
func (h gitlabHost) Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error) {
	return gitlabReadOf(h.f.family(e), l, get).read(ctx, rev, limit)
}

// Scheme is the authorization form GitLab requires; an empty token sends none.
func (gitlabHost) Scheme(token string) (header, value string) {
	if token == "" {
		return "", ""
	}
	return "PRIVATE-TOKEN", token
}

// gitlabRead is one repository read: the origin set of the entry that claimed the
// link, the link itself and the request capability every step shares.
type gitlabRead struct {
	family Family
	link   Link
	get    Get
	// meta is the project record the probe already answered.
	meta *gitlabProject
}

// gitlabReadOf builds the read of a link one entry claimed.
func gitlabReadOf(family Family, l Link, get Get) gitlabRead {
	return gitlabRead{family: family, link: l, get: get}
}

// gitlabTarget is what a link settles to: the project, the shape it spells and
// the ref plus path tail.
type gitlabTarget struct {
	project string
	shape   Shape
	refPath []string
	meta    *gitlabProject
}

// target settles the project a link names and the shape it spells. A markerless
// link needs one probe per split candidate to tell the project from the path.
func (r gitlabRead) target(ctx context.Context) (gitlabTarget, error) {
	if r.link.Project != "" {
		return gitlabTarget{project: r.link.Project, shape: r.link.Shape, refPath: r.link.RefPath}, nil
	}
	meta, rest, err := r.probe(ctx)
	if err != nil {
		return gitlabTarget{}, err
	}
	target := gitlabTarget{project: meta.PathWithNamespace, shape: ShapeRoot, refPath: rest, meta: &meta}
	if len(rest) == 0 {
		return target, nil
	}
	target.shape = ShapeTree
	if shape, ok := gitlabRoutes[strings.ToLower(rest[0])]; ok {
		target.refPath = rest[1:]
		target.shape = gitlabContentShape(shape, target.refPath)
	}
	return target, nil
}

// resolved applies what the probe settled on a markerless link, so every later
// step reads one shape of link.
func (r gitlabRead) resolved(t gitlabTarget) gitlabRead {
	r.link.Project = t.project
	r.link.Shape = t.shape
	r.link.RefPath = t.refPath
	r.link.Tail = nil
	r.meta = t.meta
	return r
}

// probe finds the project a markerless link names, longest prefix first, and
// returns the segments left over as the path.
func (r gitlabRead) probe(ctx context.Context) (gitlabProject, []string, error) {
	tail := r.link.Tail
	for split := len(tail); split >= gitlabMinProject; split-- {
		candidate := strings.Join(tail[:split], "/")
		meta, err := r.project(ctx, candidate)
		if err == nil {
			return meta, tail[split:], nil
		}
		if errs.CodeOf(err) != errs.NotFound {
			return gitlabProject{}, nil, err
		}
	}
	return gitlabProject{}, nil, notFoundf("%s: no project %q at %s",
		string(KindGitLab), strings.Join(tail, "/"), hostOf(r.family.Origin))
}

// project reads one project record, which doubles as a split probe.
func (r gitlabRead) project(ctx context.Context, project string) (gitlabProject, error) {
	return readJSON[gitlabProject](ctx, r.get, KindGitLab, hostURL(r.family.API, "/projects/"+escapeSegment(project)), gitlabAccept)
}

// projectMeta reads the project record, reusing what the probe already answered.
func (r gitlabRead) projectMeta(ctx context.Context) (gitlabProject, error) {
	if r.meta != nil {
		return *r.meta, nil
	}
	return r.project(ctx, r.link.Project)
}

// commit resolves one ref name to its commit, reporting false for a name this
// project does not carry.
func (r gitlabRead) commit(ctx context.Context, ref string) (commit string, ok bool, err error) {
	record, err := readJSON[gitlabCommit](ctx, r.get, KindGitLab, r.api(r.link.Project, "/commits/"+escapeSegment(ref)), gitlabAccept)
	if err != nil {
		if errs.CodeOf(err) == errs.NotFound {
			return "", false, nil
		}
		return "", false, err
	}
	if record.ID == "" {
		return "", false, errs.New(errs.Unreadable, "%s: ref %q has no commit", r.where(), ref)
	}
	return record.ID, true, nil
}

// resolve turns the link's ref into a full commit id. Every later request
// addresses the commit, never the user's ref name.
func (r gitlabRead) resolve(ctx context.Context) (Revision, error) {
	target, err := r.target(ctx)
	if err != nil {
		return Revision{}, err
	}
	r = r.resolved(target)
	if len(r.link.RefPath) == 0 {
		return r.defaultRevision(ctx)
	}
	// A link that carries a commit id needs no resolution at all.
	if isCommitID(r.link.RefPath[0]) {
		return Revision{Commit: r.link.RefPath[0], Ref: r.link.RefPath[0], Segments: 1}, nil
	}
	// A branch name may hold a slash, so the longest prefix is tried first; a
	// branch and a tag answer the same lookup.
	for i := len(r.link.RefPath); i >= 1; i-- {
		ref := strings.Join(r.link.RefPath[:i], "/")
		commit, ok, err := r.commit(ctx, ref)
		if err != nil {
			return Revision{}, err
		}
		if ok {
			return Revision{Commit: commit, Ref: ref, Segments: i}, nil
		}
	}
	return Revision{}, notFoundf("%s has no ref %q", r.where(), strings.Join(r.link.RefPath, "/"))
}

// defaultRevision resolves the repository's default branch to its commit.
func (r gitlabRead) defaultRevision(ctx context.Context) (Revision, error) {
	project, err := r.projectMeta(ctx)
	if err != nil {
		return Revision{}, err
	}
	branch := strings.TrimSpace(project.DefaultBranch)
	if branch == "" {
		return Revision{}, errs.New(errs.Unreadable, "%s names no default branch", r.where())
	}
	commit, ok, err := r.commit(ctx, branch)
	if err != nil {
		return Revision{}, err
	}
	if !ok {
		return Revision{}, notFoundf("%s: default branch %q has no commit", r.where(), branch)
	}
	return Revision{Commit: commit, Ref: branch, Default: true}, nil
}

// read builds the document for the resolved revision.
func (r gitlabRead) read(ctx context.Context, rev Revision, maxBytes int64) (content.Document, *client.Response, error) {
	target, err := r.target(ctx)
	if err != nil {
		return content.Document{}, nil, err
	}
	r = r.resolved(target)
	limit := maxBytes
	if limit <= 0 {
		limit = maxGitLabParts
	}
	// shortcut: the seam returns no project from Resolve, so a markerless read
	// probes a second time; drop that pass once Revision carries the project.
	if len(r.link.RefPath) == 0 || rev.Segments >= len(r.link.RefPath) {
		return r.root(ctx, rev, limit)
	}
	if r.link.Shape == ShapeTree {
		return r.tree(ctx, rev, limit)
	}
	return r.file(ctx, rev, limit)
}

// file reads one file's stored bytes from the raw file route.
func (r gitlabRead) file(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	path := r.contentPath(rev)
	resp, err := r.get(ctx, r.fileURL(path, rev.Commit), "*/*")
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
	return gitlabDocument(fileDocument(r.link, rev, path, resp.Body)), resp, nil
}

// tree reads a directory listing, or the file a directory link points at.
func (r gitlabRead) tree(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	path := r.contentPath(rev)
	entries, resp, err := r.listing(ctx, path, rev.Commit)
	if err != nil {
		return content.Document{}, resp, err
	}
	if kindOf(entries) == "file" {
		return r.file(ctx, rev, limit)
	}
	return gitlabDocument(listingDocument(r.link, rev, path, entries)), resp, nil
}

// root reads the project metadata, its top-level listing and its README.
func (r gitlabRead) root(ctx context.Context, rev Revision, limit int64) (content.Document, *client.Response, error) {
	project, err := r.projectMeta(ctx)
	if err != nil {
		return content.Document{}, nil, err
	}
	entries, resp, err := r.listing(ctx, "", rev.Commit)
	if err != nil {
		return content.Document{}, resp, err
	}
	readme := r.readme(ctx, rev, entries, limit)
	return gitlabDocument(rootDocument(r.link, rev, gitlabRepo(project), entries, readme)), resp, nil
}

// listing reads one directory, following x-next-page until it names no page.
func (r gitlabRead) listing(ctx context.Context, path, commit string) ([]githubEntry, *client.Response, error) {
	var entries []githubEntry
	var first *client.Response
	page := ""
	for {
		resp, err := r.get(ctx, r.treeURL(path, commit, page), gitlabAccept)
		if err != nil {
			return nil, first, err
		}
		if first == nil {
			first = resp
		}
		decoded, err := decodeJSON[[]gitlabEntry](resp.Body)
		if err != nil {
			return nil, first, errs.Wrap(errs.Unreadable, err, "%s: %s answered no readable listing",
				r.where(), displayPath(path))
		}
		entries = append(entries, gitlabEntries(decoded)...)
		next := strings.TrimSpace(resp.Header.Get("x-next-page"))
		// A deployment that names the page it just served would loop forever.
		if next == "" || next == page {
			return entries, first, nil
		}
		page = next
	}
}

// readme reads the README body, which is a warning on the document, never a
// failed repository read.
func (r gitlabRead) readme(ctx context.Context, rev Revision, entries []githubEntry, limit int64) string {
	names := gitlabReadmeNames
	if name, ok := readmeName(entries); ok {
		names = append([]string{name}, gitlabReadmeNames...)
	}
	for _, name := range names {
		if body := r.readmeFile(ctx, rev, name, limit); body != "" {
			return body
		}
	}
	return ""
}

// readmeFile reads one README candidate, empty when it is absent or unreadable.
func (r gitlabRead) readmeFile(ctx context.Context, rev Revision, name string, limit int64) string {
	resp, err := r.get(ctx, r.fileURL(name, rev.Commit), "*/*")
	if err != nil || resp.Truncated || int64(len(resp.Body)) > limit || checkText(resp.Body) != nil {
		return ""
	}
	return string(resp.Body)
}

// contentPath returns the path inside the repository, starting after the segments
// the resolved ref took.
func (r gitlabRead) contentPath(rev Revision) string {
	if rev.Segments <= 0 || rev.Segments > len(r.link.RefPath) {
		return ""
	}
	return strings.Join(r.link.RefPath[rev.Segments:], "/")
}

// api builds an interface URL of the family for a project and a route.
func (r gitlabRead) api(project, suffix string) string {
	return hostURL(r.family.API, "/projects/"+escapeSegment(project)+"/repository"+suffix)
}

// fileURL builds the raw-bytes URL of one file at one commit.
func (r gitlabRead) fileURL(path, commit string) *url.URL {
	u := parseURL(r.api(r.link.Project, "/files/"+escapePath(path)+"/raw"))
	q := u.Query()
	q.Set("ref", commit)
	u.RawQuery = q.Encode()
	return u
}

// treeURL builds one page of the tree endpoint.
func (r gitlabRead) treeURL(path, commit, page string) *url.URL {
	u := parseURL(r.api(r.link.Project, "/tree"))
	q := u.Query()
	q.Set("path", path)
	q.Set("ref", commit)
	q.Set("per_page", "100")
	if page != "" {
		q.Set("page", page)
	}
	u.RawQuery = q.Encode()
	return u
}

// where names the repository, or the host it was looked for on, in a message.
func (r gitlabRead) where() string {
	if r.link.Project != "" {
		return string(KindGitLab) + ": " + r.link.Project
	}
	return string(KindGitLab) + ": " + hostOf(r.family.Origin)
}

// gitlabRepo maps a project record onto the record the shared renderer quotes.
func gitlabRepo(project gitlabProject) githubRepo {
	return githubRepo{
		DefaultBranch: project.DefaultBranch,
		Description:   project.Description,
		Private:       strings.EqualFold(project.Visibility, "private"),
	}
}

// gitlabEntries normalises GitLab's entry spelling onto the shared set.
func gitlabEntries(entries []gitlabEntry) []githubEntry {
	out := make([]githubEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, githubEntry{Name: entry.Name, Type: gitlabEntryType(entry.Type), Size: entry.Size})
	}
	return out
}

// gitlabEntryType maps one GitLab type to the name the renderer knows.
func gitlabEntryType(kind string) string {
	switch kind {
	case "tree":
		return "dir"
	case "commit":
		return "submodule"
	default:
		return "file"
	}
}

// gitlabDocument names the kind on a document the shared renderer built, because
// that renderer is spelled for GitHub.
func gitlabDocument(doc content.Document) content.Document {
	doc.Provider = string(KindGitLab)
	doc.SiteName = "GitLab"
	return doc
}
