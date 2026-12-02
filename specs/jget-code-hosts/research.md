# Research: Code-host repository reading

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md) | **Date**: 2025-12-02

Facts below were read from the code in this branch, or from the vendor interface
documents named in each row. The GitHub path already exists and is the reference.

## R-1 The seam's shape

**Decision**: one `host` interface with four methods — `Parse`, `Resolve`, `Read`,
`Scheme` — plus a single `Get` callable that every request goes through.

**Rationale**: FR-007 needs one choke point for credential reach. `Parse` is pure,
so URL grammar gets a table test per kind without a socket. `Resolve` and `Read`
receive `Get`, so a kind cannot build a request that bypasses the host check.
The existing `Fetcher.github` already separates parsing (`ParseGitHubRepo`),
resolution, and reading with an injected `GitHubGet`; the interface names what is
already there.

**Alternatives**: a `switch` on kind inside every function (rejected: three
grammars in one function break `gocognit` 15 and cannot be table-tested); a
plugin registry by URL host only (rejected: two deployments of one kind at
different origins need the entry, not just the host).

## R-2 Where the seam lives

**Decision**: `jget/internal/fetch`, next to `local.go`.

**Rationale**: the read must share `Fetcher`'s archive, guard and size limit. The
`site` package cannot start a request by design, and repository reads need three
requests per command (resolve, read, maybe README).

**Alternatives**: `jget/internal/codehost` imported by `fetch` (rejected: it would
need `client`, `content`, `guard` and `errs` plus a copy of the archive flow, and
`fetch` already owns that ordering).

## R-3 Configuration shape

**Decision**: one `[[code_hosts]]` array of tables with `kind`, `url`, `name`,
`token`. `[github] token/host` from the previous release is read as one `github`
entry.

**Rationale**: FR-005 needs several deployments of one kind; a per-kind section
would repeat the same four fields four times and grow with every host. The entry
is a plain TOML array of tables, which `pelletier/go-toml/v2` already decodes.

**Alternatives**: `[github]`, `[gitlab]`, `[forgejo]` sections with nested arrays
(rejected: same fields four times, and two ways to declare one thing); a single
`[[code_hosts]]` keyed by URL without `kind` (rejected: `https://code.example.com`
can serve either Forgejo or Gitea, so the kind must be explicit).

## R-4 Credential precedence per entry

**Decision**: `JGET_<NAME>_TOKEN` → `JGET_<KIND>_TOKEN` → vendor variable
(`GITHUB_TOKEN`, `GITLAB_TOKEN`, `FORGEJO_TOKEN`, `GITEA_TOKEN`) → trusted project
entry → user entry. The vendor step applies only to the entry whose `url` is the
vendor's own origin (github.com, gitlab.com).

**Rationale**: `lib/config.EnvName` already builds `JGET_<NAME>_TOKEN` and jconf
uses it, so the naming is not invented here. A vendor variable names one service,
so spending it on a self-hosted deployment of the same kind would send a
github.com token to someone else's server.

**Alternatives**: `JGET_<KIND>_TOKEN` only (rejected: two GitLab deployments would
need the same variable); vendor variable for every entry of the kind (rejected:
leaks a public-service token to a private host).

One exception: an entry that came from `[github]` or `JGET_GITHUB_HOST` is the
declaration of a GHES deployment, so the vendor step applies to it whatever its
origin — that is what the previous release did and FR-013 keeps it.

## R-5 Host family and the request gate

**Decision**: an entry produces a family — the origin set it may speak to: the
base origin, plus the interface and raw origins the kind derives from it. `Get`
refuses any URL outside the family of the credential that would be used.

**Rationale**: the GitHub path already proves this with `GitHubApplies` and
`githubFamilyOf`; raw.githubusercontent.com is a second origin the token may reach
and nothing else may. FR-006 and FR-007 say the same for four kinds.

**Alternatives**: no family, token attached per request by the caller (rejected:
one redirect or one README fetch to a third origin would carry the token).

## R-6 GitLab interface

**Decision**: `PRIVATE-TOKEN`, project addressed by URL-encoded full path.

| Need | Call |
|---|---|
| project | `GET /api/v4/projects/<urlenc path>` |
| commit for a ref | `GET /api/v4/projects/<urlenc path>/repository/commits/<urlenc ref>` |
| file bytes | `GET /api/v4/projects/<urlenc path>/repository/files/<urlenc file>/raw?ref=<sha>` |
| listing | `GET /api/v4/projects/<urlenc path>/repository/tree?path=<p>&ref=<sha>&per_page=100` |

**Rationale**: the file endpoint is the only byte-exact one (the `blob` JSON wraps
base64 and re-encodes); the tree endpoint reports `type` (blob/tree/commit) and
`size`, which is exactly the FR-003 table. A subgroup project is one path, so the
encoded full path replaces the `owner/repo` pair.

**Alternatives**: `/projects/:id/repository/files?ref=` JSON (rejected: base64 and
a content limit); GraphQL (rejected: a second interface for no gain).

## R-7 Forgejo and Gitea interface

**Decision**: `Authorization: token <token>`, one implementation serving both kinds.

| Need | Call |
|---|---|
| repository | `GET /api/v1/repos/{o}/{r}` |
| branch | `GET /api/v1/repos/{o}/{r}/branches/{ref}` |
| tag | `GET /api/v1/repos/{o}/{r}/tags/{ref}` |
| commit | `GET /api/v1/repos/{o}/{r}/git/commits/{sha}` |
| file bytes | `GET /api/v1/repos/{o}/{r}/raw/{path}?ref={sha}` |
| listing | `GET /api/v1/repos/{o}/{r}/contents/{path}?ref={sha}` |

**Rationale**: Forgejo is a Gitea fork and its `/api/v1` routes and `token` scheme
match; the contents payload carries `type` and `size`. Resolution tries branch,
then tag, then commit, because no single route accepts all three.

**Alternatives**: the web routes (`/raw/`) for bytes (rejected: no interface
base, so a refusal arrives as HTML and cannot be classified); one kind named
`gitea` for both (rejected: D-2, the owner types the name they run).

## R-8 Refusal classification across kinds

**Decision**: one classifier reads status plus body for every kind: 401/403 with a
credential → rejected; 401/403 without one → the host requires one; 404 → missing
or invisible; 429 or a spent `RateLimit-Remaining` → quota, with the reset header
the host sends (`Retry-After`, `RateLimit-Reset`, `X-RateLimit-Reset`).

**Rationale**: FR-009 needs one exit status per class regardless of wording, and
the four hosts word a refusal four ways. The GitHub classifier already has this
shape, so the other kinds reuse the exit mapping and only differ in the reset
header name.

**Alternatives**: per-kind exit codes (rejected: an agent looping over hosts would
need a table of exits); matching on message text (rejected: it changes).

## R-9 Ref resolution with a slash-bearing ref

**Decision**: keep the longest-prefix loop over the tail segments, one request per
attempt, capped at the tail length.

**Rationale**: every host allows `/` in a branch name, and the URL gives no
separator. The existing `siteLink`/`rawHostLink` loop already answers this for
GitHub and is host-agnostic, so it moves into the seam and every kind reuses it.

**Alternatives**: requiring the `/refs/heads/` shape (rejected: the hosts' own
links do not use it); guessing at the first segment (rejected: `feat/x` files).

## R-11 Private hosts behind the SSRF guard

**Decision**: declaring an entry makes its origin reachable even when it answers
on a private address; the guard keeps refusing every undeclared private host.

**Rationale**: the reason this feature exists is an owner reading their own GitLab
or Forgejo on their own network, and `client/ssrf.go` refuses loopback and RFC1918
unless `JGET_SSRF_ALLOW_PRIVATE` or `JGET_SSRF_ALLOWLIST` is set. Making the owner
repeat the origin in a second variable is a trap, and trusting a declaration is
narrower than a global switch: only the entry the owner wrote gains the exemption.

**Alternatives**: require `JGET_SSRF_ALLOWLIST` per host (rejected: two places to
edit, silently ineffectual when forgotten); allow private ranges globally when any
entry is declared (rejected: one entry would open every private host).

## R-10 Test strategy for four kinds

**Decision**: `httptest` per kind with a TLS server whose origin the entry
declares; one shared table test over all kinds for the three document shapes; one
golden per kind per shape; one sentinel test per kind that the token is absent
from stdout, stderr and the archive; the live checklist opts in per kind.

**Rationale**: the constitution forbids a live service in the default suite, and
four kinds would otherwise mean four near-identical test files with no shared
guarantee. A shared table makes a missing kind a failing test.

**Alternatives**: recorded HTTP fixtures as files (rejected: the existing path
already builds responses in code, and a fixture file grows stale silently).
