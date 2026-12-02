# Implementation Plan: Code-host repository reading

**Branch**: `feat/jget-github-repos` | **Date**: 2025-12-02 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/jget-code-hosts/spec.md`

## Summary

The GitHub repository path becomes the first implementation of a shared code-host
seam. A `codeHost` owns three things per kind: URL parsing, revision resolution
and document reading, and one authentication scheme. A `[[code_hosts]]` list
declares any number of deployments; each entry produces a host family that a
credential is bound to. GitHub keeps its exact answers; GitLab, Forgejo and Gitea
are added as further implementations, with `forgejo` and `gitea` sharing code but
staying separate kinds.

## Technical Context

**Language/Version**: Go 1.26 (single module, tool-local `internal/`)

**Primary Dependencies**: standard library only — `net/http`, `net/url`, `encoding/json`; existing `client`, `fetch`, `content`, `guard`, `errs`, `archive`, `output`; `lib/config` for the per-entry environment name (`EnvName`).

**Storage**: the existing append-only archive, keyed by URL plus credential fingerprint. A host declaration changes the fingerprint through the token it contributes and through the resolved source label that names it.

**Testing**: `go test ./jget/...` in `nix develop`; `httptest` (TLS for the code-host path), goldens under `jget/internal/fetch/testdata/codehost/`; owner-run live checklist behind `//go:build live`.

**Target Platform**: Linux CLI, four binaries from `nix/package.nix`; `jget` only.

**Project Type**: CLI inside a Go monorepo.

**Performance Goals**: one interface call for a named ref on a marked link and on the happy path, three at worst (branch, then tag, then commit on Forgejo/Gitea); a markerless GitLab link spends one probe per split candidate; one document per command; no page request before the repository request.

**Constraints**: token reach limited to the hosts of its own entry (FR-007); refusals never archived (FR-010); no new dependency; `gocognit` 15, `gocyclo` 10, `funlen` 100.

**Scale/Scope**: one new file per kind (github, gitlab, forgejo) plus a seam file, one configuration change in `cli/`, four documents, one live checklist.

## Constitution Check

| Principle | Status | Evidence |
|---|---|---|
| I. Agent contract is the interface | PASS | New kinds reuse the existing exit classes and envelope fields; the new keys are specified (FR-014) and documented |
| II. Test-first, 80% coverage, no live service in the suite | PASS by plan | Every slice starts with its tests; `httptest` only; the live checklist is opt-in |
| III. One module, one library boundary | PASS | Nothing moves into `lib/`; `lib/config.EnvName` is reused as is |
| IV. Security | PASS | Tokens from env or owner-only files; the trust gate is unchanged; a sentinel test per kind proves absence from every output |
| V. Commit convention | PASS | One commit per slice on the existing branch; descriptive subject |
| VI. Quality gates | PASS by plan | `make lint`, `make test`, `nix build .#jget`; complexity limits respected by keeping one host per file |
| jget II archive append-only | PASS | Reuses `store`; refusals return before it |
| jget III credential-scoped cache | PASS | The fingerprint includes the token only when the token is really used |
| jget IV read, do not act | PASS | GET only; both guards on every body |

**Complexity Tracking**: none.

## Project Structure

```text
jget/internal/fetch/
├── codehost.go            # NEW: the seam — Kind, Entry, Family, Link, Revision, Get, outcome
├── codehost_github.go     # MOVED from github.go: github parsing, resolution, reading, auth scheme
├── codehost_gitlab.go     # NEW
├── codehost_forgejo.go    # NEW, serves both forgejo and gitea
├── codehost_family.go     # MOVED from github.go: Family, its origins, the token gate
├── codehost_render.go     # MOVED from github_render.go: the three shared document shapes
├── fetch.go               # MODIFIED: the hook asks the seam, not GitHub
├── codehost_test.go       # NEW: seam contract, shared table over all kinds
├── codehost_github_test.go, codehost_gitlab_test.go, codehost_forgejo_test.go
└── testdata/codehost/     # goldens per kind
jget/internal/cli/
├── config.go              # MODIFIED: CodeHosts []CodeHostEntry, env resolution, redaction
├── credentials.go         # MODIFIED: one resolver over the list
└── settings.go            # MODIFIED: the project overlay keeps its own list
jget/tests/codehosts_live_test.go   # NEW: the owner-run checklist, all kinds
jget/docs/config.md, skills/jget/SKILL.md, jget/README.md
```

**Structure Decision**: the seam lives in `fetch`, next to the `Local` path, because
this is a network-origin read with its own guard ordering and the `site` package
cannot start a request. Each kind is one file, so a contributor adds a host by
adding a file and a registry entry, not by editing a switch.

`Family` moves out of `github.go` as is: the API base keeps its path prefix
(`<host>/api/v3`), the raw origins stay path-prefixed (`<host>/raw/...`), and the
archive origin stays allowed — so the GHES and codeload requests allowed today
are still allowed after the move.

## The seam

```go
// host is what one kind implements; the contract file is authoritative.
type host interface {
    Kind() Kind
    Parse(u *url.URL, f Family) (Link, bool)
    Resolve(ctx context.Context, e Entry, l Link, get Get) (Revision, error)
    Read(ctx context.Context, e Entry, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error)
    Scheme(token string) (header, value string)
}
```

Signatures and the `Refusal` type live in
[contracts/internal-api.md](./contracts/internal-api.md); that file wins on a
mismatch. `Refusal` moves out of `github.go` with the classifier, and `Entry`
reaches `Read` so a refusal can name its own source label.

const (KindGitHub, KindGitLab, KindForgejo, KindGitea Kind = "github", "gitlab", "forgejo", "gitea")

// Entry declares one deployment: the kind, the base URL it answers on, the
// credential label and its optional token.
type Entry struct {
    Kind  Kind
    Base  string // https://host[:port], from [[code_hosts]].url
    Name  string
    Token string // secret; empty means anonymous
    Source string
}

// host is what one kind implements. No method makes a request itself: every
// request goes through Get, so the credential reach stays in one place.
type host interface {
    Kind() Kind
    // Parse reads the URL grammar of the kind. A shape it does not know is not a link.
    Parse(u *url.URL, f Family) (Link, bool)
    // Resolve turns Link.RefPath into a commit.
    Resolve(ctx context.Context, l Link, get Get) (Revision, error)
    // Read builds the document; files, listings and roots are the three shapes.
    Read(ctx context.Context, l Link, rev Revision, get Get, limit int64) (content.Document, *client.Response, error)
    // Scheme is the Authorization form the host requires for a token.
    Scheme(token string) (name, value string)
}
```

A registry maps `Kind` to its implementation. `forgejo` and `gitea` map to one
implementation with different kind labels.

## Authentication per kind

| Kind | Header | Interface base | Raw file | Listing |
|---|---|---|---|---|
| GitHub | `Authorization: Bearer <token>` | `https://api.github.com` (or `<host>/api/v3`) | `https://raw.githubusercontent.com/<o>/<r>/<sha>/<path>` (or `<host>/raw/...`) | `/repos/{o}/{r}/contents?ref=` |
| GitLab | `PRIVATE-TOKEN: <token>` | `https://<host>/api/v4` | `/projects/<urlencoded path>/repository/files/<urlencoded file>/raw?ref=<sha>` | `/projects/<id>/repository/tree?path=&ref=&per_page=100` |
| Forgejo, Gitea | `Authorization: token <token>` | `https://<host>/api/v1` | `/repos/{o}/{r}/raw/<path>?ref=<sha>` | `/repos/{o}/{r}/contents/<path>?ref=` |

## Ref resolution per kind

| Kind | Lookup | Note |
|---|---|---|
| GitHub | `/git/matching-refs/heads/<first>`, then `tags/<first>` | one call carries the commit; annotated tag dereferenced |
| GitLab | `/projects/:id/repository/commits/<candidate>` over the longest prefix first | branch and tag both resolve; percent-encoded refs |
| Forgejo, Gitea | `/branches/<candidate>`, then `/tags/<candidate>`, then `/git/commits/<candidate>` | each answer carries the commit id |

Every kind addresses later requests by the resolved commit id, so repeated reads
of the same revision are stable.

## Configuration

```toml
[[code_hosts]]
kind = "gitlab"
url  = "https://gitlab.example.com"
name = "corp"

[[code_hosts]]
kind = "forgejo"
url  = "https://code.example.com"
name = "home"
```

No `token` key: the quickstart tells the owner to keep it in the environment, and
the key exists only for a settings file the owner already protects.

Credential order per entry: `JGET_<NAME>_TOKEN` (from `lib/config.EnvName`), then
`JGET_<KIND>_TOKEN`, then the vendor variable (`GITHUB_TOKEN`, `GITLAB_TOKEN`,
`FORGEJO_TOKEN`, `GITEA_TOKEN`), then the trusted project entry, then the user
entry. A single `[github] token/host` from the previous release is read as one
`github` entry (FR-013).

## Phase plan

### Phase A — the seam, GitHub unchanged (FR-001, FR-011, FR-012)

Tests first: the existing GitHub tests move to `codehost_github_test.go` unchanged
and must pass through the seam; one table test asserts the registry answers the
right host for each kind.

### Phase B — configuration (FR-005, FR-006, FR-007, FR-008, FR-013)

Tests first: the precedence matrix, the duplicate-origin warning, the redaction,
the `[github]` compatibility read, and the "token of another host is not used"
case. Then `CodeHosts []CodeHostEntry` in `cli/config.go`, the resolver in
`cli/credentials.go`, the project overlay in `cli/settings.go`.

### Phase C — GitLab (FR-001..FR-004, FR-009)

Tests first: `/-/blob`, `/-/tree`, `/-/raw`, the legacy shapes, a subgroup path, a
slash-bearing branch, a tag, a commit, the tree payload, the project payload, the
refusal table.

### Phase D — Forgejo and Gitea (same requirements)

Tests first: `src/branch|tag|commit`, `raw/<ref>`, the contents payload, the
refusal table, and one test that proves the two kinds share the implementation but
not the entry.

### Phase E — documents and the live checklist (FR-014)

`jget/docs/config.md`, `skills/jget/SKILL.md`, `jget/README.md`, and
`jget/tests/codehosts_live_test.go` printing one line per kind.

## Risks

1. **URL grammar per kind is not uniform.** GitLab nests the content routes under `/-/` and allows subgroup paths; Forgejo spells the ref space in the path (`src/branch/<ref>`). Mitigation: one parser per kind with a table test each, and the shared renderer untouched.
2. **A token reaching the wrong host.** Four kinds and several deployments mean the family check matters more than before. Mitigation: the seam owns every request, and a wire-level test per kind proves a foreign entry's token is not sent.
3. **The seam changes GitHub answers by accident.** Mitigation: the GitHub tests move unchanged and their goldens stay byte-identical.
4. **Documentation drift.** Four kinds, four headers, four env names. Mitigation: the configuration document has one table per kind and the checklist prints the scheme it used.
