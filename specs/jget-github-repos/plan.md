# Implementation Plan: GitHub Repository Access for jget

**Branch**: `feat/jget-github-repos` | **Date**: 2025-12-02 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/jget-github-repos/spec.md`

## Summary

Give `jget` a repository read path that does not depend on GitHub's rendered pages. A recognized GitHub repository link is answered inside `fetch.network` before the first HTTP request: a token from a new `[github]` settings section (or the environment) travels to every host of the GitHub family, file bytes come from the raw-content host, directory listings and README metadata from the programmatic interface, revisions resolve to a commit id through that interface, and every refusal is classified into its own exit code so an agent can distinguish a missing page, a rejected credential, an exhausted quota and a dead network. Never falls back to page scraping when GitHub answers a refusal.

## Technical Context

**Language/Version**: Go 1.26 (module `git.jmarkin.ru/jmarkin/agent-tools`, single module, tool-local `internal/`)

**Primary Dependencies**: standard library `net/http`, `net/url`; existing internal packages `client`, `fetch`, `content`, `guard`, `errs`, `archive`, `output`, `site`; existing `github.com/pelletier/go-toml/v2` for settings. No new dependency.

**Storage**: the existing append-only archive (`jget` constitution II). Version key = URL + credential fingerprint (`fetch/cache.go:24`, `cli/fetch.go:558`). No new store.

**Testing**: `go test ./jget/...` inside `nix develop` (cgo/yara-x); `httptest.NewServer` for every HTTP case, goldens under `jget/internal/site/testdata` regenerated with `-update`; opt-in live suite behind `//go:build live` and `JGET_LIVE_GITHUB_*`. Coverage gate 80% for changed packages; `internal/cli` exempt.

**Target Platform**: Linux CLI, the four binaries built by `nix/package.nix`; `jget` is the only cgo-bound tool here.

**Project Type**: CLI inside a Go monorepo.

**Performance Goals**: one command per file or listing (SC-001, SC-005); no page request before the repository request; a private file read costs at most three interface calls (ref resolution, then content) and one raw call.

**Constraints**: no secret in argv, stdout, stderr, archive or logs (jget constitution III, FR-007); both guards on every body; refusals never archived (jget constitution II, FR-009); SSRF checks unchanged at connection time and after redirects.

**Scale/Scope**: about three new/changed source files in `jget/internal/fetch`, one in `jget/internal/cli`, four documents, one testdata set, one opt-in live test. `jget/internal/site` is untouched: the hook runs before the provider registry, so the existing HTML path keeps serving non-repository pages. No new CLI flags except the documented environment/settings surface.

## Constitution Check

*Gate passed on 2025-12-02; re-checked after design.*

Root `.specify/memory/constitution.md`:

| Principle | Status | Evidence |
|---|---|---|
| I. Agent contract is the interface | PASS | New exit meanings 4/5/6/8 for this path are specified (FR-008) and documented (FR-016); stdout carries only the payload; no prompt; no TTY dependence |
| II. Test-first, no live internet in the suite, 80% coverage | PASS by plan | Every HTTP case uses `httptest`; live read stays opt-in behind `//go:build live` and an environment variable; tasks are ordered test-first |
| III. One module, one library boundary | PASS | Nothing moves into `lib/`; `lib/errs` and `lib/config` are used as they are |
| IV. Security | PASS | Token from environment or owner-only settings; `settingsTrust` keeps its gate; `Render` redacts; a sentinel-token test proves absence from all outputs |
| V. Commit convention | PASS | Branch `feat/jget-github-repos` has no ticket id, so commits take a descriptive subject; one commit per completed task |
| VI. Quality gates | PASS by plan | `make lint`, `make test`, `nix build .#jget`; `gocognit` 15 / `gocyclo` 10 / `funlen` 100 respected by splitting the parser from the renderer |

`jget/CONSTITUTION.md`:

| Invariant | Status | Evidence |
|---|---|---|
| II. Archive is append-only | PASS | Reuses `store` unchanged; a refusal returns an error before `store` |
| III. Cached content is credential-scoped | PASS | Cache key and fingerprint untouched (FR-011); a weaker rendition never replaces a stronger one |
| IV. Read, do not act | PASS | GET only; no write endpoint; both guards via `scanBody` |
| SSRF and redirect re-checks | PASS | The new path issues only family-host requests built from parsed segments; no user-controlled host survives parsing |

**Complexity Tracking**: none — no violation needs a justification.

## Project Structure

### Documentation (this feature)

```text
specs/jget-github-repos/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── github-urls.md
│   └── internal-api.md
├── checklists/requirements.md
└── tasks.md              # /speckit.tasks output
```

### Source Code (repository root)

```text
jget/internal/fetch/
├── fetch.go              # MODIFIED: one GitHub hook at the top of network(), mode "provider"
├── github.go             # NEW: ParseGitHubRepo, ResolveRevision, ReadRepository, classifyRefusal
├── github_render.go      # NEW: file fence, listing table, root document
├── github_test.go        # NEW: parser table, resolver, renderer goldens
jget/tests/
└── github_live_test.go   # NEW: //go:build live, opt-in, skips on empty env (run by `make jget-integration`)
jget/internal/cli/
├── config.go             # MODIFIED: GitHubConfig, applyEnv, Validate, Render redaction
├── credentials.go        # MODIFIED: return the GitHub credential and its source for a family
└── instance_auth_test.go # MODIFIED: credential resolution matrix
jget/.jget/settings.example.toml   # MODIFIED: [github] placeholders
jget/docs/config.md                # MODIFIED: keys, env vars, exit codes
skills/jget/SKILL.md               # MODIFIED: how an agent reads a repository
jget/README.md                     # MODIFIED (Russian)
```

**Structure Decision**: the parsing, resolution and rendering live in the `fetch` package beside the `Local` path, because the path is a network-origin read with its own source and guard ordering, and because the `site` package's contract cannot start a request. `site/github.go` keeps its HTML behaviour for anonymous pages that are not repository content (issues, pulls, wiki, gist).

## Phase Plan

### Phase A — Parser and resolver (FR-001, FR-003, FR-004)

- `ParseGitHubRepo(u *url.URL, family GitHubFamily) (GitHubLink, bool)`: exact-origin check, segment-position shape detection, single decode, no query/userinfo/fragment carry-over, service routes excluded.
- `ResolveRevision(ctx, link, get) (ResolvedRevision, error)`: default branch from the repository endpoint; longest existing prefix through the refs endpoint; branch-over-tag tie; annotated tag dereference; short id only when unambiguous.
- Table-driven tests first, including `blob/main/docs/issues/example`, slash-bearing branches, tags and commits.

### Phase B — Credential surface (FR-005, FR-006, FR-007, FR-015)

- `GitHubConfig{Token, Host}` in `cli/config.go`; `JGET_GITHUB_TOKEN`, `GITHUB_TOKEN`, `JGET_GITHUB_HOST` in `applyEnv`; redaction in `Render`.
- `cli/credentials.go`: return `(header, cookies, source)` for the family, keeping the existing precedence for explicit header, session and browser; the GitHub token is added only when no explicit credential was given.
- Matrix tests over config/env/project/user/explicit; a sentinel-token test asserting absence from stdout, stderr, `--print-config`, `doctor` and archive files.

### Phase C — Read path and refusals (FR-002, FR-005, FR-008, FR-009, FR-010, FR-013, FR-014)

- `ReadRepository(ctx, link, resolved, get, maxBytes) (content.Document, *client.Response, error)`.
- Per-host request state: token only, cookies and explicit headers dropped off-host, redirect guard unchanged, foreign origin gets zero requests.
- `classifyRefusal(resp) *Refusal`: the table from research D-05, exit codes 4/5/6/8, reset rendered in UTC.
- The hook in `network`: only `GET`, only a recognized link, only with the GitHub path selected; otherwise the existing flow. Success goes `scanBody` → `f.result` → `store`; a refusal returns before both.

### Phase D — Rendering, size and guard (FR-002, FR-003, FR-012)

- Three stable shapes from research D-07; file bytes verbatim inside the fence; listing table with kind and size; root with description, default branch, listing and README.
- `max_body_bytes` applied to each body and to the summed payload; truncation, overflow, NUL and invalid UTF-8 are errors.
- `scanBody` over the raw material and the final markdown; `SourceMarkup` set so the DOM pass reads the listing payload rather than the file bytes.

### Phase E — Documentation and verification (FR-016)

- Four documents updated with the real key, variable and exit-code names.
- `make lint`, `make test`, `make -C jget cover`, `nix build .#jget`, then the opt-in live read from the repository root with `make jget-integration` (which runs `go test -tags=live ./tests/...`) using a read-only token.
- Wiki ingest of the verified decisions (the optional `after_plan` hook was skipped; see the gate).

## Risks

1. **Anonymous refusals get worse before they get better.** Without a token, resolving a named ref costs an interface call that shares the same small anonymous quota as everything else. Mitigation: a link that already carries a full commit id skips resolution, results are addressed by commit id, and the spec keeps the previous HTML path for anonymous non-repository pages.
2. **Credential reach.** The existing getter clones caller headers and cookies for a sibling host; done naively, a github.com session cookie reaches `api.github.com`. Mitigation: per-host state, token only, and a test that a foreign TLS server receives zero requests.
3. **Two settings files, one loader.** `lib/config.Locate` picks one file, so `[github]` needs a second, narrow read of the user file without disturbing the layering of everything else. Mitigation: overlay only that section, keep the trust gate on the project file, test the project/user/environment matrix.
4. **Nothing verifies against real GitHub here.** No CI workflows exist yet and live suites always skip on this machine, so secondary-limit wording, the contents-endpoint size ceiling and large-file-storage pointers stay verified by fixtures only. Mitigation: classify on headers, not on prose; keep the live suite ready to run with a read-only token, and record it as a gate item.
