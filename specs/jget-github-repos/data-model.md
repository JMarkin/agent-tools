# Data Model: GitHub Repository Access for jget

All types below are internal to `jget`; none crosses the CLI contract except through the existing envelope.

## GitHubFamily

The host set of one GitHub deployment: site host, raw-content host, interface host, archive host. Derived from the configured host, never hardcoded, so a declared Enterprise host produces its own family.

| Field | Type | Notes |
|---|---|---|
| `Site` | `string` | `github.com` by default |
| `Raw` | `string` | raw-content host of the same deployment |
| `API` | `string` | interface host of the same deployment |
| `Archive` | `string` | archive host of the same deployment |

**Validation**: an entry whose site host is empty is not a credential. A host that fails URL parsing is a configuration error (`errs.Config`), reported once.

## GitHubCredential

| Field | Type | Notes |
|---|---|---|
| `Token` | `string` | secret; never printed, never in argv, never in an error |
| `Origin` | `string` | site origin (`scheme://host[:port]`) the token answers for; default `github.com` |
| `Source` | `string` | label of where it came from: `env:JGET_GITHUB_TOKEN`, `env:GITHUB_TOKEN`, `project`, `user` |

**Resolution order**: `JGET_GITHUB_TOKEN` → `GITHUB_TOKEN` → trusted project `[github]` → user `[github]`. The first entry carrying a token wins; a project entry without a token never redirects a token from another source.

**Invariants**:
- One credential per family at a time.
- `Source` is printable; `Token` is not.
- Absent credential is a valid state: the path still runs, without an `Authorization` header.

## GitHubLink

The parsed form of a repository URL.

| Field | Type | Notes |
|---|---|---|
| `Family` | `GitHubFamily` | which deployment the link belongs to |
| `Owner` | `string` | one path segment, non-empty |
| `Repo` | `string` | one path segment, non-empty; trailing `.git` stripped |
| `Ref` | `string` | the ref as written: `refs/heads/x`, `refs/tags/x`, a name, or a commit id; empty for a repository root |
| `Kind` | `LinkKind` | `root`, `tree`, `blob`, `raw` |
| `Path` | `string` | the path inside the repository for `tree`/`blob`/`raw`, empty for `root`; decoded exactly once |
| `Anchor` | `string` | line anchor from the URL (`L10-L20`), informational only, never truncates content |

**Rules**:
- Only `https` on an exact family origin is accepted; another scheme, port, userinfo or host is not a GitHub link.
- The query string and the fragment never travel into an internal request.
- `path.Clean` is not applied to the untrusted path.
- The shape is decided by segment position, not substring search.
- Site routes that are not repository content (`/issues/`, `/pull/`, `/wiki/`, `/gist/`, `/settings/`, `/orgs/`, `/search`) are not links.
- A `tree` link naming a file, and a `blob` link naming a directory, are answered from the resolved revision rather than rejected.

## ResolvedRevision

| Field | Type | Notes |
|---|---|---|
| `Commit` | `string` | full commit id; every later request uses it |
| `Ref` | `string` | the ref that was resolved, for display |
| `Branch` | `string` | default branch, when the link had no ref |

**Rules**: a full commit id needs no resolution; a named ref resolves through the interface by the longest existing prefix; an equal-length tie prefers a branch; an annotated tag dereferences to its commit; a short commit id is accepted only when the interface resolves it unambiguously.

## RepoEntry

One row of a directory listing.

| Field | Type | Notes |
|---|---|---|
| `Name` | `string` | last path segment |
| `Kind` | `EntryKind` | `file`, `dir`, `submodule`, `symlink` |
| `Size` | `int64` | bytes for files; `0` for directories and submodules |
| `Language` | `string` | inferred from the file name; empty when unknown |

## Refusal

| Field | Type | Notes |
|---|---|---|
| `Class` | `RefusalClass` | `not-found`, `credential`, `quota`, `network` |
| `Endpoint` | `string` | host and path shape, never a token or query |
| `ResetAt` | `time.Time` | zero when unknown; from `X-RateLimit-Reset` or `Retry-After` |
| `Source` | `string` | credential source label, or `none` |

**Mapping to the contract**: `not-found` → exit 4, `credential` → exit 5, `quota` → exit 6, `network` → exit 8. A refusal is returned as an error, so it never becomes a document and never reaches the archive.

## RepoDocument

The result of the path, in the existing `content.Document` shape.

| Field | Source |
|---|---|
| `Title` | `owner/repo` plus the path for a file, the repository description for a root |
| `SiteName` | `GitHub` |
| `Provider` | `github` |
| `Markdown` | one of the three shapes from research D-07 |
| `Links` | entries that resolved to a browsable URL |
| `SourceMarkup` | the raw material the guard reads (listing payload or file bytes) |
| `Meta` | `repo`, `ref`, `commit`, `path`, `kind`, `size` |

## State transitions

```text
GitHubLink --parse--> ResolvedRevision --fetch--> RepoEntry[] + file bytes
                              |                          |
                              v                          v
                          Refusal                    RepoDocument
                       (no archive)        --guard--> --envelope--> --archive append-->
```

An archived version is keyed by the original URL plus the credential fingerprint, exactly as today: the same link fetched with and without a token stays two versions.
