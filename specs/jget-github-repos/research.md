# Research: GitHub Repository Access for jget

**Feature**: `specs/jget-github-repos` | **Date**: 2025-12-02

All decisions below are grounded in the existing jget code and the architect review of it.

## D-01 — Interception point: hook inside `fetch.network`, not a new provider

**Decision**: handle a recognized GitHub repository link at the top of `(*Fetcher).network` (`jget/internal/fetch/fetch.go:121`), after the cache plan is resolved in `Fetch` (`:82`) and before the first `f.Client.Do` (`:130`). On success, run `scanBody` (`:177`), build the envelope with `f.result` (`:542`) using `output.ModeProvider`, and let `Fetch` call `f.store` (`:193`) as for any other fetch.

**Rationale**: a private repository is invisible without a token, so the current flow (`GET github.com` first, provider second) makes an authenticated read pay for a request that must fail and drag the browser rung in — which is exactly what GitHub rejects. A provider interface entry point cannot start the conversation, cannot see quota headers of its own request, and its failure is swallowed into a generic-HTML conversion with only a warning (`site/registry.go:87`). The `network` hook keeps the cache decision, the guard, the archive append and the envelope untouched.

**Alternatives rejected**:
- Extend `site.GitHub` into a `Requester`: needs a successful page request first, loses quota headers, and the getter forbids the cross-origin hop the feature requires.
- A separate `jget github` subcommand: new CLI surface and a second envelope path for what is the same read.

## D-02 — Credential model: one `(origin, token)` pair in a `[github]` section

**Decision**: add a `GitHub GitHubConfig` field to `cli.Config` (`cli/config.go:49`), holding `token` and `host` (default `github.com`). Resolution order: `JGET_GITHUB_TOKEN` → `GITHUB_TOKEN` → trusted project `[github]` → user `[github]`; the environment pair takes its origin from `JGET_GITHUB_HOST`. A project `[github]` without its own token never redirects a user or environment token. Explicit `--header`, explicit cookie and named session keep their existing precedence (`cli/credentials.go:36`) and never become cross-origin GitHub credentials.

**Rationale**: `InstanceEntry` (`cli/config.go:89`) is Confluence-named and origin-keyed, and reusing it would need a config entry per GitHub host (site, raw, interface, archive) — four places to keep in sync and one more way to send a token somewhere unexpected. One token answers for all four hosts of one GitHub family, which is what the service actually implements. Layering and redaction already exist: `applyEnv` (`config.go:125`) and `Render` (`:191`), which redacts `InstanceEntry.Token` today.

**Constraint found**: `lib/config.Locate` selects one file. When a project settings file exists, `[github]` must be read from the user config separately, then the project entry overlays it, and the existing owner/permission gate (`settingsTrust`, `cli/settings.go:49`) still applies to the project file. `--config` and `JGET_CONFIG` keep selecting exactly one file.

**Alternatives rejected**:
- Reuse `[[confluence.instances]]`: works for `github.com` only, misleads about what the section holds, and needs an entry per host.
- Environment only: no project-scoped token, nothing visible in `--print-config`.

## D-03 — Sources: raw for file bytes, interface for listings/metadata/quota

**Decision**: file content comes from the raw-content host (`/{owner}/{repo}/{revision}/{path}`), listings, README location, default branch and ref resolution from the programmatic interface (`/repos/...`). The `Accept` header and the response's status, headers and `Truncated` flag are carried back, so the quota classifier sees GitHub's own headers.

**Rationale**: the interface's contents endpoint re-encodes file bodies (base64) and refuses files above a small ceiling; raw returns the stored bytes. Conversely, raw has no listing, no default branch and no quota headers. Each source is used for what it is the only source of.

**Alternatives rejected**:
- Interface for everything: base64 decode in the hot path, a size ceiling on exactly the files an agent wants, and a wasted quota unit per file.
- Raw only: listings degrade back to scraping a JavaScript page, and quota headers stay invisible, so FR-008 has no input.

## D-04 — Revision resolution: ask the interface, never guess

**Decision**: parse exactly one of: an explicit `refs/heads/...` / `refs/tags/...`, a full commit id, or a named ref. For a named ref, ask the interface for the matching Git refs and accept the **longest existing prefix** of the remaining path as the ref, so `feature/x/docs/a.md` splits correctly. On an equal-length tie, a branch wins over a tag. An annotated tag is dereferenced to its commit. A short commit id is accepted only after the interface resolves it unambiguously. Every later request is addressed by the resolved commit id, never by the user's ref name.

**Rationale**: GitHub's own URL grammar is ambiguous — `blob/main/docs/example` is a file called `example` in `docs`, not a repository called `main`. Guessing by segment count produces wrong 404s, and a wrong 404 is the failure the user reports. Pinning to a commit id also makes repeated reads stable and cache-friendly.

**Alternatives rejected**:
- Try each split and keep what returns 200: one wrong guess per URL at worst, four requests each, and misclassified refusals.
- Trust the default branch when unsure: silently answers a different revision.

## D-05 — Refusal classification: one classifier, applied to every answer, never stored

**Decision**: a new classifier in `jget/internal/fetch/github.go` runs on every answer of the GitHub path before a success is decoded. Mapping:

| Signal | Message | Exit |
|---|---|---|
| `404` on repository, ref or path (authoritative) | not found; a repository `404` adds "or not visible to this credential", and without a token hints `[github].token` | `4 NotFound` |
| `401`, `403` with no quota signal | credential rejected or insufficient rights; name the source, never the value | `5 Auth` |
| `429`, or `403` with `X-RateLimit-Remaining: 0`, `Retry-After`, or a recognized secondary-limit message | quota exhausted; `X-RateLimit-Reset` (Unix seconds) and `Retry-After` rendered as UTC RFC3339 or a duration; unknown when the header is missing | `6 Busy` |
| DNS/TLS/timeout/abort, `5xx` | network or upstream failure, naming the endpoint safely | `8 Network` |

**Rationale**: `errs.Auth` (5) exists in `lib/errs/errs.go:16` and is unused in jget today, and `fetch.statusError` (`fetch.go:170`) maps every non-2xx to Network (8), so a refusal is currently indistinguishable from a dead host. Classifying inside `network` also means the refusal is returned as an error: `Fetch` never reaches `store`, so nothing is archived and no later read serves it. Recognizing the words "rate limit" or "sign in" inside a read source file is explicitly not a signal.

**Existing retry, and why the classifier still sees the quota**: `(*client.Client).Do` already retries every `429` or `503` once (`jget/internal/client/client.go:83`, `retryableStatus` at `:105`); `Retries: 1` comes from `jget/internal/cli/fetch.go:500`, and `retryDelay` (`client.go:113`) falls back to backoff when `Retry-After` is absent, so a hint is not required to trigger the retry. The classifier therefore reads the answer after that single retry, and the path must not add a second loop on top. A test asserts two attempts for a `429` with and without a hint, counted by an `httptest` server.

**Alternatives rejected**:
- Map statuses in the CLI layer: too late, the browser rung and generic conversion already ran.
- A retry loop: hides the reset time the agent needs and burns the remaining quota.

## D-06 — Credential reach: widen only the GitHub family, drop everything else

**Decision**: build the second request's state per target host. Only the four hosts of the configured family (site, raw, interface, archive) may receive the GitHub token; the page request's cookies and any explicit header are dropped cross-host. A foreign origin receives zero requests and the existing refusal message stays for it.

**Rationale**: `(*Fetcher).getter` (`fetch.go:474`) refuses a different origin outright, and its body clones the caller headers verbatim (`:485`) and passes `o.Cookies` (`:492`). Widening that gate as-is would send the github.com session cookie to `api.github.com` and an explicit `--header Authorization` to whatever host a page points at. The token must travel, nothing else must.

**Alternatives rejected**:
- Widen the shared getter to "sibling domains" for every provider: silently changes credential reach for Confluence and any future provider.
- Ask the caller to pass `--header Authorization`: puts the secret in argv, which the jget constitution forbids.

## D-07 — Rendering: four stable shapes

**Decision**: file → one fenced block whose info string is the language implied by the path, or none when unknown, and the file's bytes verbatim inside. Directory → `# owner/repo` heading, then the path and revision, then a table of `name`, `kind` (`file`/`dir`/`submodule`), `size`. Repository root → repository description, default branch, then the same table, then `## README` and the README body. Everything else in the document (`Title`, `SiteName`, `Provider="github"`, `Links`) follows the existing `content.Document` contract.

**Rationale**: an agent needs a listing it can parse with a single pass, and file bytes it can hand to another tool. The table is regular; the fenced block is already how the current `githubBlob` renders and how the JSON case renders (`fetch.go:639`).

**Alternatives rejected**:
- Prose listing ("this directory contains..."): unparseable and varies with the file names.
- Return listings as JSON kind: the envelope format is already selectable with `--format`, so a second axis confuses the agent contract.

## D-08 — Size, guard and archive

**Decision**: `max_body_bytes` (default 8 MiB) bounds the decompressed body of every request in the path and the summed payload of a composite document. Truncation, size overflow, a NUL byte or invalid UTF-8 is an explicit error, never a partial success. Both the raw material and the final markdown pass the existing guard (`scanBody`), including listing names and the README. The archive stores the whole rendition, and only after a success.

**Rationale**: the jget constitution requires both guards on every fetched body, and the existing `Local` path shows the pattern for in-memory material. A truncated source file presented as the file is worse than a refusal.

## D-09 — Documentation contract

**Decision**: update `jget/docs/config.md` (new `[github]` keys and environment variables), `jget/.jget/settings.example.toml` (placeholders only), `skills/jget/SKILL.md` (the agent-facing usage), `jget/README.md` (Russian, user-facing), and `wiki/jget/` after implementation.

**Rationale**: the constitution says flags, environment variables and exit codes are the interface, and a new exit-5/6 meaning is a contract change that agents read from the skill.

## Facts established by recon

| Fact | Location |
|---|---|
| `site.Provider`/`Extractor`/`Requester`/`Getter` contracts, first match wins, provider failure falls back to generic with a warning | `jget/internal/site/registry.go` |
| `site.GitHub` matches `github.com` only and scrapes three HTML shapes | `jget/internal/site/github.go` |
| `site.Confluence` is the only `Requester`; `AuthRefused` suppresses the fallback | `jget/internal/site/confluence.go` |
| Single send point for every request | `jget/internal/client/client.go:84` |
| Getter same-origin refusal, header clone, cookie pass-through | `jget/internal/fetch/fetch.go:474` |
| Content-type dispatch switch | `jget/internal/fetch/fetch.go:353` |
| Cache key = URL + credential fingerprint | `jget/internal/fetch/cache.go:24`, `cli/fetch.go:558` |
| Exit-code table | `lib/errs/errs.go:16` |
| Config layering and redaction | `jget/internal/cli/config.go:36`, `:125`, `:191` |
| Settings trust gate, project-over-user overlay | `jget/internal/cli/settings.go:36`, `:49`, `:75` |
| Tests use `httptest`, goldens under `internal/site/testdata`, `-update` flag | `jget/internal/site/golden_test.go` |
| Live suites are `//go:build live` and skip without environment variables | `jget/internal/fetch/live_test.go` |
| No CI workflows exist in the repo | `git ls-files .github` is empty |
| cgo (yara-x) requires `nix develop` for build, test and lint | `flake.nix` |
