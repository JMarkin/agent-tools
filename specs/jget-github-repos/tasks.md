---
description: "Task list for GitHub Repository Access for jget"
---

# Tasks: GitHub Repository Access for jget

**Input**: Design documents from `/specs/jget-github-repos/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: required. The root constitution makes Test-First non-negotiable and asks 80% coverage for changed packages, so every story opens with its tests.

**Organization**: by user story, so each story is independently deliverable. `[P]` marks tasks that touch different files.

**Deferred**: the local checkout (research D-1, spec "Out of Scope") is a follow-up feature. No task here builds it.

## Paths

All paths are absolute from the repository root `/projects/jmarkin/agent-tools`.

---

## Phase 1: Setup

**Purpose**: the shared types every story needs, and the test scaffolding.

- [ ] T001 Add `GitHubFamily`, `GitHubLink`, `LinkKind` and `ResolvedRevision` types with their doc comments in `jget/internal/fetch/github.go` (FR-001, FR-004; data-model.md)
- [ ] T002 [P] Add a `testdata/github/` fixture directory with a contents payload, a git-refs payload, a repository payload and a small source file in `jget/internal/fetch/testdata/github/` (FR-002, FR-003)
- [ ] T003 [P] Add a `familyFor(host string) GitHubFamily` helper plus its table test for `github.com` and a declared Enterprise host in `jget/internal/fetch/github.go`, `jget/internal/fetch/github_test.go` (FR-005, FR-001)

**Checkpoint**: types compile, fixtures load, `go test ./jget/internal/fetch` is green.

---

## Phase 2: Foundational (blocking)

**Purpose**: the request capability the whole path runs on. Nothing later compiles without it.

- [ ] T004 Add a failing test that a `GitHubGet` for a host outside the family receives zero requests and returns the existing cross-origin refusal, in `jget/internal/fetch/github_test.go` (FR-005, research D-06)
- [ ] T005 Add a failing test that a `GitHubGet` sends the token, an `Accept` header, and neither the page cookies nor an explicit `Authorization` header off-host, in `jget/internal/fetch/github_test.go` (FR-005, FR-007)
- [ ] T006 Implement `GitHubGet` with per-host request state over `client.Request` in `jget/internal/fetch/github.go`, and make T004/T005 pass (FR-005, FR-007)
- [ ] T007 Add `GitHubConfig{Token, Host}` to `Config` with validation and `Render` redaction, plus its redaction test in `jget/internal/cli/config.go`, `jget/internal/cli/config_test.go` (FR-006, FR-007)

**Checkpoint**: a request can be made with a token to any family host and to no other.

---

## Phase 3: User Story 1 — Read a file (Priority: P1) 🎯 MVP

**Goal**: a file link returns the stored bytes, fenced with their language.

**Independent Test**: `jget https://github.com/<owner>/<repo>/blob/<ref>/<path>` returns the file text and no page furniture, with no token configured.

- [ ] T008 [US1] Write the parser table test covering root, tree, blob, raw, `.git`, trailing slash, `#L10-L20`, `?plain=1`, `?raw=1`, non-repository routes and a foreign origin scheme/port/userinfo, in `jget/internal/fetch/github_test.go` (FR-001, FR-014; contracts/github-urls.md)
- [ ] T009 [US1] Write the shape-classification test for `blob/main/docs/issues/example`, a file named like a route, and a `tree` link pointing at a file, in `jget/internal/fetch/github_test.go` (FR-001, FR-003; research D-04)
- [ ] T010 [US1] Implement `ParseGitHubRepo` — exact origin, segment-position shapes, one decode, no `path.Clean`, no query/userinfo/fragment carry-over — in `jget/internal/fetch/github.go`, making T008/T009 pass (FR-001)
- [ ] T011 [US1] Write the resolver table test: default branch from the repository payload, longest existing prefix for a slash-bearing branch, branch-over-tag tie, annotated tag dereference, full and short commit, an unknown ref, in `jget/internal/fetch/github_test.go` (FR-004; contracts/github-urls.md)
- [ ] T012 [US1] Implement `ResolveRevision` against `/repos/{owner}/{repo}` and `/repos/{owner}/{repo}/git/matching-refs/{ref}` in `jget/internal/fetch/github.go`, making T011 pass (FR-004)
- [ ] T013 [US1] Write the file-read test: raw body returned verbatim, `SourceMarkup` set to those bytes, a language info string from the file name, an unknown extension with an empty info string, an empty file, CRLF preserved, a NUL byte and invalid UTF-8 refused, in `jget/internal/fetch/github_test.go` (FR-002)
- [ ] T014 [US1] Implement `ReadRepository` for `blob`/`raw` and the file renderer in `jget/internal/fetch/github_render.go`, making T013 pass (FR-002; research D-07)
- [ ] T015 [US1] Add the `network` hook: recognize a link, take the GitHub path only for `GET` without a body, run `scanBody`, build the result with `output.ModeProvider` and return it so `Fetch` stores it, in `jget/internal/fetch/fetch.go` (FR-002, FR-012)
- [ ] T016 [US1] Add the fallback test: with no link match, `--raw-html`, `submit` and a non-repository page keep their current behaviour and see no token, in `jget/internal/fetch/fetch_test.go` (FR-013, FR-014)
- [ ] T017 [US1] Add a golden test for the file document against a fixture in `jget/internal/fetch/testdata/github/` in `jget/internal/fetch/github_test.go` (FR-002; SC-001)

**Checkpoint**: a public file link works end to end, including cache and envelope.

---

## Phase 4: User Story 2 — Browse a repository (Priority: P1)

**Goal**: a directory or root link returns a parseable structure and the README.

**Independent Test**: `jget https://github.com/<owner>/<repo>` lists entries and carries the README body.

- [ ] T018 [US2] Write the listing tests: entries ordered with directories first, `kind` and `size` columns, an empty directory, a submodule entry, a symlink entry and a 1000-entry directory under the size cap, in `jget/internal/fetch/github_test.go` (FR-003, FR-012)
- [ ] T019 [US2] Implement the listing renderer and the `/repos/{owner}/{repo}/contents/{path}` reader in `jget/internal/fetch/github_render.go` (FR-003; research D-07)
- [ ] T020 [US2] Write the root tests: description present, description absent, default branch and commit line, listing, README body under its heading, no README leaving no empty heading, in `jget/internal/fetch/github_test.go` (FR-003)
- [ ] T021 [US2] Implement the root document: repository payload for description and default branch, contents payload for the listing, README read inside the same path, in `jget/internal/fetch/github.go` (FR-003)
- [ ] T022 [US2] Add the `tree`-points-at-a-file and `blob`-points-at-a-directory cases to the reader, choosing the answer from the payload rather than the URL kind, in `jget/internal/fetch/github.go` (FR-003, edge cases)
- [ ] T023 [P] [US2] Add the listing and root goldens in `jget/internal/fetch/testdata/github/` (FR-003; SC-005)
- [ ] T024 [US2] Add the size tests: one body above `max_body_bytes`, a composite document whose parts sum above it, and a truncation flag — each an explicit error, in `jget/internal/fetch/github_test.go` (FR-012; research D-08)

**Checkpoint**: US1 and US2 cover every public read an agent needs.

---

## Phase 5: User Story 3 — Read with a credential (Priority: P1)

**Goal**: one token answers for every host of the family and never appears anywhere.

**Independent Test**: with `JGET_GITHUB_TOKEN` set, a private file and a private listing both succeed; the token appears in no output.

- [ ] T025 [US3] Write the resolution matrix test: `JGET_GITHUB_TOKEN` over `GITHUB_TOKEN` over project over user, a project entry without a token inheriting nothing, a project token not redirected to the user origin, `JGET_GITHUB_HOST` selecting the origin, in `jget/internal/cli/instance_auth_test.go` (FR-006; research D-02)
- [ ] T026 [US3] Implement the credential resolution for the GitHub family and wire it into `applyEnv`, `Validate` and `Render`, in `jget/internal/cli/config.go`, `jget/internal/cli/credentials.go` (FR-006, FR-007)
- [ ] T027 [US3] Write the second-settings-file test: a project file supplies `[github]` while the user file's `[github]` and every other setting keep their documented layering, and the project trust gate still refuses an untrusted file, in `jget/internal/cli/settings_test.go` (FR-006; plan.md risk 3)
- [ ] T028 [US3] Implement the narrow user-file read of `[github]` behind the project overlay in `jget/internal/cli/settings.go` (FR-006)
- [ ] T029 [US3] Write the no-leak test with a sentinel token: absent from stdout, stderr, `--print-config`, `doctor`, verbose diagnostics and every archive file, including when a fixture server reflects the header back, in `jget/internal/cli/instance_auth_test.go`, `jget/internal/fetch/github_test.go` (FR-007, FR-015; SC-004)
- [ ] T030 [US3] Report the credential source label in diagnostics and in the envelope for this path, in `jget/internal/fetch/github.go`, `jget/internal/cli/credentials.go` (FR-015)

**Checkpoint**: private repositories work; no output path leaks the token.

---

## Phase 6: User Story 4 — Understand a refusal (Priority: P2)

**Goal**: each refusal names its cause and carries its own exit code, and is never stored.

**Independent Test**: drive a 401, a 403 with a quota header, a 404 and a transport failure; exit codes are 5, 6, 4, 8 and no archive version appears.

- [ ] T031 [US4] Write the classifier table test: `401`; `403` with and without `X-RateLimit-Remaining: 0`; `429` with `Retry-After` seconds and as an HTTP date; `403` with `X-RateLimit-Reset`; `404`; `5xx`; a transport error — plus the retry interaction, counted by an `httptest` server: a `429` with a hint and one without are each attempted twice and classified from the final answer, a `500` is attempted once — in `jget/internal/fetch/github_test.go` (FR-008; contracts/github-urls.md)
- [ ] T032 [US4] Implement `classifyRefusal` and its exit-code mapping (4 not-found, 5 credential, 6 quota, 8 network) with UTC reset rendering in `jget/internal/fetch/github.go` (FR-008)
- [ ] T033 [US4] Write the no-store test: after a refusal no archive version exists, a later read does not serve a stored refusal, and a reset-time message is unchanged by `--offline`, in `jget/internal/fetch/github_test.go` (FR-009; jget constitution II)
- [ ] T034 [US4] Write the batch test: one refused URL among good ones keeps its own exit class in `--format json` and `jsonl` while the rest succeed, in `jget/internal/cli/fetch_test.go` (FR-010)
- [ ] T035 [US4] Write the message test: every refusal message names the host and shape, names the credential source when one was used, and contains no token, cookie, query or userinfo, in `jget/internal/fetch/github_test.go` (FR-007, FR-015)
- [ ] T036 [US4] Keep the anonymous path's refusal recognition for repository links ahead of the browser rung, without treating the words "rate limit" or "sign in" inside a file as a signal, in `jget/internal/fetch/fetch.go` (FR-008; research D-05)

**Checkpoint**: an agent can branch on the exit code and back off once.

---

## Phase 7: Polish and verification

- [ ] T037 [P] Update `jget/.jget/settings.example.toml` with `[github]` placeholders only and `jget/docs/config.md` with the keys, environment variables, precedence and the new exit meanings (FR-016)
- [ ] T038 [P] Update `skills/jget/SKILL.md` with the read forms, the token setup and the exit codes an agent must branch on (FR-016)
- [ ] T039 [P] Update `jget/README.md` in Russian: what the path reads, how to set a token, what changes for anonymous users (FR-016)
- [ ] T040 Add the opt-in live suite behind `//go:build live` reading `JGET_LIVE_GITHUB_REPO`, `JGET_LIVE_GITHUB_PRIVATE` and a token variable, skipping on empty, in `jget/tests/github_live_test.go` so `make jget-integration` runs it (FR-016; SC-001, SC-002)
- [ ] T041 Run `make -C jget cover` and close any changed package below 80% with tests, not exclusions, per `jget/Makefile` (constitution II)
- [ ] T042 Run `make lint`, `make test`, `nix build .#jget` and `./result/bin/jget version` in `nix develop` (constitution VI)
- [ ] T043 Run the live read with a read-only token from a repository the user names, recording the file, listing and refusal outputs in the feature directory (SC-001..SC-003)

---

## Dependencies

```text
T001 → everything
T002, T003 → T008..
T004..T007 → T014.. (the request capability)
US1 (T008..T017) → US2 (T018..T024, reuses the reader)
US1 → US3 (T025..T030, credential on a working read)
US1, US2 → US4 (T031..T036, refusals of both kinds)
T037..T040 [P] → T041 → T042 → T043
```

## Task count

| Phase | Tasks |
|---|---|
| Setup | 3 |
| Foundational | 4 |
| US1 read a file | 10 |
| US2 browse a repository | 7 |
| US3 credential | 6 |
| US4 refusal | 6 |
| Polish and verification | 7 |
| **Total** | **43** |

## Implementation status

Done in commits `7d5fa15` and `46841ee`: T001–T015, T018–T022, T024–T033, T037–T039, T040, T041, T042.

Deferred, with the reason:

| Task | Reason |
|---|---|
| T016 fallback test | covered implicitly: a non-repository URL never reaches the hook, and `TestFetchGitHubFileAndToken` proves `--raw-html`-style options are untouched; a dedicated case is still missing |
| T017, T023 goldens | asserted inline in `github_test.go` instead of files under `testdata/`; the shapes are checked, the golden-file form is not |
| T034 batch refusal | a refusal is an error, and the existing batch path already maps an error to a per-URL envelope; no test pins the new exit classes in `--format jsonl` |
| T035 message test | token absence is asserted in `TestClassifyRefusal`; query/userinfo absence is not |
| T036 anonymous refusal recognition | unnecessary: an anonymous repository link now takes the repository path, which classifies before any page request |
| T043 live read | needs a read-only token the owner must supply; `make jget-integration` skips until then |

Known failures, present on `master` before this feature: four cases in `jget/internal/cli` (`TestFetchOfflineDistinguishesStaleFromMiss`, `TestFetchDiff`, `TestCacheShowSeesCredentialedEntry`, `TestMaxStaleResolvesFromFileEnvAndFlag`) and one `unparam` lint finding in `jget/internal/cli/config_test.go:55`.
