# Contract: internal API of the GitHub read path

**Feature**: `specs/jget-github-repos` | **Date**: 2025-12-02

Internal to `jget`. Signatures are the plan's proposal; names may adjust, shapes may not.

## Package `fetch` — new file `github.go`

```go
// ParseGitHubRepo reports whether the URL is repository content of the family,
// and the parsed link. It never guesses: a shape it does not recognize is not a link.
func ParseGitHubRepo(u *url.URL, family GitHubFamily) (GitHubLink, bool)

// ResolveRevision turns the link's ref into a full commit id. A link without a
// ref takes the repository's default branch. Every later request uses Commit.
func (f *Fetcher) ResolveRevision(ctx context.Context, link GitHubLink, cred GitHubCredential) (ResolvedRevision, error)

// ReadRepository builds the document for a resolved link. maxBytes bounds each
// body and the summed payload.
func (f *Fetcher) ReadRepository(ctx context.Context, link GitHubLink, rev ResolvedRevision, cred GitHubCredential, maxBytes int64) (content.Document, *client.Response, error)

// classifyRefusal maps one answer to its class, or nil when the answer is usable.
func classifyRefusal(resp *client.Response, source string) *Refusal
```

## Request capability

```go
// GitHubGet performs one request of this path. Accept is set per call; the token
// is attached only for a host of the same family; cookies never travel.
type GitHubGet func(ctx context.Context, u *url.URL, accept string) (*client.Response, error)
```

`client.Response` is returned whole, so status, headers and the truncation flag reach the classifier.

## Envelope and mode

- `mode = output.ModeProvider`; `Envelope.Provider = "github"`.
- `Envelope.Cache` keeps the existing vocabulary (`miss`, `fresh`, `stale`, `revalidated`).
- `Envelope.Warnings` carries partial failures only (a README that could not be fetched next to a successful listing). A refusal is an error, never a warning.
- `Meta` keys: `repo`, `ref`, `commit`, `path`, `kind`, `size`, `source`.
- `Envelope.Credentials` names the source label only (`env:JGET_GITHUB_TOKEN`, `project`, `user`), matching the existing credential-source reporting.

## Rendering shapes

File (`blob`, `raw`):

````text
```go
<file bytes, verbatim>
```
````

The info string is the language implied by the file name, or empty when unknown. The closing
fence follows the last byte: a file that already ends with a newline gets no extra blank line.

Directory (`tree`):

```text
# <owner>/<repo>

Path: `<path>` · Ref: `<ref>` · Commit: `<commit>`

| Name | Kind | Size |
|------|------|------|
| `internal/` | dir |  |
| `main.go` | file | 1.2 KB |
```

Repository root (`root`):

```text
# <owner>/<repo>

<description, when the interface supplies one>

Default branch: `<branch>` · Commit: `<commit>`

| Name | Kind | Size |
|------|------|------|
...

## README

<README markdown, when a README exists>
```

Absent description and absent README drop their line or heading entirely; an empty repository still renders its root heading and an empty table header.

## Guard and size

- `SourceMarkup` holds what the guard's DOM pass reads: the listing payload or the file bytes.
- Every body above `max_bytes`, every NUL byte and every invalid UTF-8 sequence is an error (`errs.Unreadable`), never a partial document.
- `scanBody` runs before `f.result`, over both the source material and the final markdown.

## Configuration surface

`[github]` in the user or project settings file:

```toml
[github]
host = "github.com"   # optional; a GitHub Enterprise site host
token = ""            # secret; placeholders only in the example file
```

Environment: `JGET_GITHUB_TOKEN` (preferred), `GITHUB_TOKEN` (fallback), `JGET_GITHUB_HOST` (origin for the environment token, default `github.com`).

Precedence: `JGET_GITHUB_TOKEN` → `GITHUB_TOKEN` → trusted project `[github]` → user `[github]`. An explicit `--header`, an explicit cookie or a named session keeps its existing precedence and is not reused off-host.
