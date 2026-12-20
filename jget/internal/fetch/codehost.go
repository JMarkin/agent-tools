package fetch

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/client"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Kind is one code host a link can belong to.
type Kind string

// The kinds an entry may declare. forgejo and gitea share an implementation but
// never an entry, because their names are what an owner writes.
const (
	KindGitHub  Kind = "github"
	KindGitLab  Kind = "gitlab"
	KindForgejo Kind = "forgejo"
	KindGitea   Kind = "gitea"
)

// Kinds lists every kind in the order a usage error names them.
var Kinds = []Kind{KindGitHub, KindGitLab, KindForgejo, KindGitea}

// Entry declares one code host deployment: the kind, the origin it answers on,
// the optional label and the optional token.
type Entry struct {
	Kind   Kind
	Base   string
	Name   string
	Token  string
	Source string
}

// Family is the origin set the credential of one entry may speak to. A base is a
// host with an optional path prefix, because a self-hosted deployment serves its
// interface and its raw bytes under a path of the same host.
type Family struct {
	// Origin is the host the page links live on.
	Origin string
	// API is the interface base, path included: host/api/v3, api.github.com.
	API string
	// Raw holds the bases allowed for raw bytes.
	Raw []string
	// Archive holds the bases allowed for an archive download.
	Archive []string
}

// hostsOf returns every host of the family, split from any prefix.
func (f Family) hostsOf() []string {
	bases := make([]string, 0, 2+len(f.Raw)+len(f.Archive))
	bases = append(bases, f.Origin, f.API)
	bases = append(bases, f.Raw...)
	bases = append(bases, f.Archive...)
	out := make([]string, 0, len(bases))
	for _, base := range bases {
		if base == "" {
			continue
		}
		out = append(out, hostOf(base))
	}
	return out
}

// allows reports whether a request to host may carry the family credential.
func (f Family) allows(host string) bool {
	host = strings.ToLower(host)
	for _, allowed := range f.hostsOf() {
		if host == allowed {
			return true
		}
	}
	return false
}

// rawBase is the first base raw bytes come from, empty for a kind without files.
func (f Family) rawBase() string {
	if len(f.Raw) == 0 {
		return ""
	}
	return f.Raw[0]
}

// enterprise reports a deployment that serves raw bytes from a route of its own
// origin host (GHES: /{owner}/{repo}/raw/...); a bare raw base is the flat route.
func (f Family) enterprise() bool {
	raw := f.rawBase()
	return raw != "" && hostOf(raw) == hostOf(f.Origin) && raw != hostOf(raw)
}

// redirect vetoes a hop that leaves the family.
func (f Family) redirect() func(*url.URL) error {
	return func(to *url.URL) error {
		if to == nil || !f.allows(to.Host) {
			return errs.New(errs.Network, "refusing to follow a redirect off %s", f.Origin)
		}
		return nil
	}
}

// Link is one parsed repository URL: the kind that claimed it, the project it
// names and the shape the path spelled.
type Link struct {
	Kind    Kind
	Base    string
	Project string
	Shape   Shape
	// RefPath is the unterminated tail after the shape marker: the ref and the
	// path inside the repository, which no grammar can tell apart.
	RefPath []string
	// Tail holds the segments a markerless link could not assign to the project.
	Tail          []string
	Anchor        string
	GistID        string
	RequestedPath string
	RequestedRef  string
}

// Shape names the shapes a repository path can take.
type Shape string

// The three document shapes, plus the raw-bytes link.
const (
	ShapeRoot Shape = "root"
	ShapeTree Shape = "tree"
	ShapeFile Shape = "file"
	ShapeRaw  Shape = "raw"
)

// Revision is the resolved revision every later request addresses. Segments is how
// many RefPath segments the ref took, so the path starts after them.
type Revision struct {
	Commit   string
	Ref      string
	Default  bool
	Segments int
}

// Get performs one interface or raw request through the credential gate. It is
// the only way a host talks to the network.
type Get func(ctx context.Context, u *url.URL, accept string) (*client.Response, error)

// host is what one kind implements. No method may start a request itself: every
// request goes through Get, so the token reach stays in one place.
type host interface {
	Kind() Kind
	Parse(u *url.URL, f Family) (Link, bool)
	Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error)
	Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error)
	Scheme(token string) (header, value string)
}

// kinds maps a kind to its implementation, bound to the fetcher that will run the
// read. An unlisted kind is not a repository host: adding one is one line here
// and one file of its own.
var kinds = map[Kind]func(*Fetcher) host{
	KindGitHub:  func(f *Fetcher) host { return githubHost{f: f} },
	KindGitLab:  func(f *Fetcher) host { return gitlabHost{f: f} },
	KindForgejo: func(f *Fetcher) host { return forgejoHost{f: f, kind: KindForgejo} },
	KindGitea:   func(f *Fetcher) host { return forgejoHost{f: f, kind: KindGitea} },
}

// HostFor returns the implementation of kind, or false for a kind this build
// does not read.
func (f *Fetcher) HostFor(k Kind) (host, bool) {
	build, ok := kinds[k]
	if !ok {
		return nil, false
	}
	return build(f), true
}

// familyOf returns the bases one entry may reach. github.com has its own
// siblings; every other deployment stands for itself under its interface path.
func familyOf(e Entry) Family {
	host := hostOf(baseHost(e.Base))
	switch e.Kind {
	case KindGitHub:
		return githubFamily(host)
	case KindGitLab:
		return Family{Origin: host, API: host + "/api/v4", Raw: []string{host}, Archive: []string{host}}
	case KindForgejo, KindGitea:
		return Family{Origin: host, API: host + "/api/v1", Raw: []string{host}, Archive: []string{host}}
	default:
		return Family{}
	}
}

// baseHost strips the scheme from an entry base, leaving host[:port][/path].
func baseHost(base string) string {
	base = strings.TrimSpace(base)
	if i := strings.Index(base, "://"); i >= 0 {
		base = base[i+3:]
	}
	return strings.TrimSuffix(base, "/")
}

// Parse reports the entry whose kind recognizes the URL, and the parsed link.
// The first entry wins. The caller keeps the page path when no entry claims it.
func Parse(u *url.URL, entries []Entry) (Entry, Link, bool) {
	for _, e := range entries {
		h, ok := kinds[e.Kind]
		if !ok || h == nil {
			continue
		}
		link, ok := h(nil).Parse(u, familyOf(e))
		if ok {
			return e, link, true
		}
	}
	return Entry{}, Link{}, false
}

// Applies reports whether this entry's credential may answer for this URL.
func Applies(u *url.URL, e Entry) bool {
	h, ok := kinds[e.Kind]
	if !ok || h == nil {
		return false
	}
	fam := familyOf(e)
	// Gist links resolve through api.github.com, never send a token to the link host.
	if u == nil || u.Host == "" || (!fam.allows(u.Host) && !isGistHost(u.Host)) {
		return false
	}
	_, isLink := h(nil).Parse(u, fam)
	return isLink
}

// getter builds the request capability of one entry: the token travels to the
// family hosts only, cookies and explicit headers never travel at all.
func (f *Fetcher) codeHostGet(h host, e Entry) Get {
	fam := f.family(e)
	name, value := h.Scheme(e.Token)
	return func(ctx context.Context, u *url.URL, accept string) (*client.Response, error) {
		if u == nil || u.Scheme != "https" || !fam.allows(u.Host) {
			return nil, errs.New(errs.Network, "refusing to send the credential of %s to %s", fam.Origin, hostOf(u.Host))
		}
		header := http.Header{}
		if accept != "" {
			header.Set("Accept", accept)
		}
		if name != "" && value != "" {
			header.Set(name, value)
		}
		resp, err := f.Client.Do(ctx, &client.Request{
			Method:   http.MethodGet,
			URL:      u,
			Header:   header,
			Redirect: fam.redirect(),
		})
		if err != nil {
			return nil, err
		}
		if refusal := classifyRefusal(resp, e); refusal != nil {
			return nil, refusal.AsError()
		}
		return resp, nil
	}
}

// anonymousSource labels a request that carried no token.
const anonymousSource = "anonymous"

// RefusalClass names why a host refused a request.
type RefusalClass string

// The refusal classes, each with its own exit code, identical on every kind.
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
	Kind     Kind
	Endpoint string
	Source   string
	ResetAt  time.Time
}

// Error renders the refusal in words an agent can branch on. The wording names
// the kind and the source label, never a secret.
func (r *Refusal) Error() string {
	switch r.Class {
	case RefusalQuota:
		message := string(r.Kind) + " quota exhausted for " + r.Source + " at " + r.Endpoint
		if !r.ResetAt.IsZero() {
			message += "; resets at " + r.ResetAt.UTC().Format(time.RFC3339)
		}
		return message
	case RefusalCredential:
		verb := "rejected by"
		if r.Source == anonymousSource {
			verb = "required by"
		}
		return string(r.Kind) + " credential " + verb + " " + r.Endpoint + " (source: " + r.Source + ")"
	case RefusalNotFound:
		if r.Source == anonymousSource {
			return "not found: " + r.Endpoint + " (may be private; the " + string(r.Kind) + " entry carries no token)"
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
		return "check the token of the " + string(r.Kind) + " entry, and that it is not revoked"
	case RefusalNotFound:
		return "check the repository, the ref and the path"
	default:
		return "check the network and the " + string(r.Kind) + " status page"
	}
}

// classifyRefusal maps one answer to its class, or nil when the answer is usable.
func classifyRefusal(resp *client.Response, e Entry) *Refusal {
	if resp == nil || (resp.Status >= 200 && resp.Status <= 299) {
		return nil
	}
	endpoint := baseHost(e.Base)
	if resp.FinalURL != nil {
		endpoint = hostOf(resp.FinalURL.Host) + shapeOf(resp.FinalURL)
	}
	refusal := &Refusal{Kind: e.Kind, Status: resp.Status, Endpoint: endpoint, Source: sourceLabel(e)}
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

// sourceLabel labels the credential that made the request, never its value.
func sourceLabel(e Entry) string {
	if strings.TrimSpace(e.Source) == "" {
		return anonymousSource
	}
	return e.Source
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

// quotaExhausted reports the signals the hosts send with a spent quota.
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
	return spent(resp.Header, "X-RateLimit-Remaining") || spent(resp.Header, "RateLimit-Remaining")
}

// spent reports a remaining-quota header that says none is left.
func spent(h http.Header, name string) bool {
	switch strings.ToLower(strings.TrimSpace(h.Get(name))) {
	case "0", "zero":
		return true
	default:
		return false
	}
}

// resetTime reads the reset moment out of the quota headers, most precise first:
// a retry delay the host computed, then the epoch GitLab or GitHub sends.
func resetTime(h http.Header) time.Time {
	if retry := strings.TrimSpace(h.Get("Retry-After")); retry != "" {
		if secs, err := strconv.Atoi(retry); err == nil && secs >= 0 {
			return time.Now().UTC().Add(time.Duration(secs) * time.Second).Truncate(time.Second)
		}
		if at, err := http.ParseTime(retry); err == nil {
			return at.UTC()
		}
	}
	for _, name := range []string{"RateLimit-Reset", "X-RateLimit-Reset"} {
		if reset := strings.TrimSpace(h.Get(name)); reset != "" {
			if secs, err := strconv.ParseInt(reset, 10, 64); err == nil && secs > 0 {
				return time.Unix(secs, 0).UTC()
			}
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

// hostOf returns the host part of a base that may carry a path prefix.
func hostOf(base string) string {
	if i := strings.IndexByte(base, '/'); i >= 0 {
		return strings.ToLower(base[:i])
	}
	return strings.ToLower(base)
}

// hostURL joins an https base, which may carry a path prefix, with a path.
func hostURL(base, path string) string {
	return "https://" + base + path
}

// parseURL parses a URL this package built itself.
func parseURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		return &url.URL{Scheme: "https"}
	}
	return u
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

// notFoundf builds the not-found error of this path.
func notFoundf(format string, args ...any) error {
	return errs.New(errs.NotFound, format, args...)
}
