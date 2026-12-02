# Contract: Go seam between `fetch` and `cli`

**Feature**: [spec.md](../spec.md) | Package `git.jmarkin.ru/jmarkin/agent-tools/jget/internal/fetch`

Agents depend on exit codes, the envelope and the document shapes, not on these
signatures. The seam is internal: it may change, but only together with the tests
in this package.

```go
// Kind is one code host a link can belong to.
type Kind string

const (
	KindGitHub  Kind = "github"
	KindGitLab  Kind = "gitlab"
	KindForgejo Kind = "forgejo"
	KindGitea   Kind = "gitea"
)

// Entry declares one deployment from [[code_hosts]].
type Entry struct {
	Kind   Kind
	Base   string // https origin, no path
	Name   string // optional label
	Token  string // secret; empty means anonymous
	Source string // where the token came from, never its value
}

// Family is the origin set a credential of one entry may speak to. It is the
// GitHub family generalised: a kind fills the fields it uses and leaves the rest.
type Family struct {
	Origin  string   // https://host[:port] the page links live on
	API     string   // interface base, path included: https://host/api/v3, host/api/v4, host/api/v1
	Raw     []string // path-prefixed bases allowed for raw bytes: raw.githubusercontent.com, host/raw, codeload
	Archive []string // bases allowed for an archive download
}

// Link is one parsed repository URL.
type Link struct {
	Kind    Kind
	Base    string
	Project string   // "owner/repo" or a GitLab subgroup path
	Shape   Shape    // Root, Tree, File, Raw
	RefPath []string // unresolved tail; empty for Root
	// Tail holds the segments a markerless GitLab link could not assign to the
	// project; Resolve may take them as path once the project probe decides.
	Tail []string
}

// Shape names the three document shapes plus the raw-bytes link.
type Shape string

const (
	ShapeRoot Shape = "root"
	ShapeTree Shape = "tree"
	ShapeFile Shape = "file"
	ShapeRaw  Shape = "raw"
)

// Revision is the resolved revision every later request addresses.
type Revision struct {
	Commit   string
	Ref      string
	Default  bool
	Segments int
}

// Get performs one interface or raw request through the credential gate. It is
// the only way a host talks to the network.
type Get func(ctx context.Context, u *url.URL, accept string) (*client.Response, error)

// host is what one kind implements; no method may start a request itself.
type host interface {
	Kind() Kind
	Parse(u *url.URL, f Family) (Link, bool)
	Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error)
	Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error)
	Scheme(token string) (header, value string)
}

// Hosts maps every kind to its implementation; forgejo and gitea share one.
var Hosts = map[Kind]host{ … }

// Parse recognises a repository link on any declared entry, first entry wins.
func Parse(u *url.URL, entries []Entry) (Entry, Link, bool)

// Applies reports whether this entry's credential may be sent to this URL.
func Applies(u *url.URL, e Entry) bool
```

Rules the implementation must keep:

1. `Parse` never touches the network and never panics on a malformed URL.
2. `Resolve` and `Read` receive `Get`; a host that builds a request without it is
   a bug, and the family check inside `Get` is the only place a token is attached.
   `Resolve` is the only place that may spend requests to decide what the URL
   meant (the GitLab markerless project probe).
3. `Scheme` returns an empty value when the token is empty, so an anonymous read
   cannot carry an empty header.
4. `Read` returns the `*client.Response` it based the document on, so the caller
   keeps the size limit, the guard verdict and the archive metadata.
5. A refusal returns `*Refusal` through `errs` with the class-to-exit mapping, and
   no caller writes an archive entry for it. Its message names the entry's source
   label and the kind, never a hardcoded `github` or `JGET_GITHUB_TOKEN`.

## `cli` side

```go
// CodeHostEntry is one [[code_hosts]] table.
type CodeHostEntry struct {
	Kind  string `toml:"kind"`
	URL   string `toml:"url"`
	Name  string `toml:"name"`
	Token string `toml:"token"`
}

// CodeHosts replaces GitHubConfig; [github] is still read as one github entry.
CodeHosts []CodeHostEntry `toml:"code_hosts"`
GitHub    GitHubConfig    `toml:"github"` // deprecated, FR-013

// codeHosts resolves every entry's token and returns the entries the run may use.
func (a *app) codeHosts() ([]fetch.Entry, error)

// codeHostEntryFor returns the entry that answers for this URL, or nil.
func (a *app) codeHostEntryFor(rawURL string) (*fetch.Entry, error)
```

Environment names use `lib/config.EnvName(Tool, name, "TOKEN")`, which already
uppercases and replaces separators; no new naming helper is introduced.
