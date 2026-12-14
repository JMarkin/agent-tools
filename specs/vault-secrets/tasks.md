# Tasks: source references and Vault secret backend

**Input**: Design documents from `specs/vault-secrets/`

**Prerequisites**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [data-model.md](data-model.md), [contracts/](contracts/), [quickstart.md](quickstart.md)

**Tests**: included as first-class tasks. Constitution II is non-negotiable: tests are written
before the implementation they cover, and nothing in the default suite touches a live server.

**Organization**: one phase per user story. Every task names the requirement it serves and the
file it touches.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: parallel-safe — different files, no dependency on an incomplete task
- **[Story]**: US1..US6 from [spec.md](spec.md)
- Exit codes come from `lib/errs`; no code is added (research D7)

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: land the package skeleton and prove the baseline before any behaviour changes.

- [X] T001 Create the `lib/ref` package with the `Options` struct and the `Expand` signature only, no logic: `lib/ref/ref.go` (FR-001)
- [X] T002 Record the baseline: `make test` and `make lint` both exit 0, and note the output in the commit message; historical evidence is linked from `specs/vault-secrets/acceptance.md` (SC-004)

**Checkpoint**: repo still green, one empty package added.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: the grammar, the one seam, and the two shared struct fields every story reads.
**⚠️ No user story work starts before this phase is complete.**

- [X] T003 [P] Grammar: whole-value reference parse, `{{{` escape, space trimming, and the four config-error classes, decided before any I/O — `lib/ref/parse.go` with table tests in `lib/ref/parse_test.go` (FR-001, FR-004, FR-007)
- [X] T004 [P] Source adapters as a `switch` on the source name, `env` and `keyring` only, behind the existing `secret.Lookup` seam — `lib/ref/source.go` with tests in `lib/ref/source_test.go` (FR-002, FR-023)
- [X] T005 `Expand(key, value string, o Options) (string, error)`: literal pass-through, exactly-once expansion, `errs.Register` on every resolved value and on the vault token, no prompt path — `lib/ref/ref.go` with tests in `lib/ref/ref_test.go` (FR-003, FR-007, FR-014, FR-018)
- [X] T006 Trust gate inside `Expand`: `Options.Trusted=false` refuses `keyring:` and `vault:` before any lookup, proven with a counting fake — `lib/ref/ref.go` with cases in `lib/ref/ref_test.go` (FR-016)
- [X] T007 Add `Ref string` to `secret.Credential`, append the `vault` source constant, and give `Status` an injected resolver parameter `func(ref string) (string, error)` so `lib/secret` keeps zero imports and no cycle with `lib/ref` forms; `Status` reports the referenced source and skips the precedence walk when `Ref` is set, and `SourceStatus.Name` carries the reference text — `lib/secret/status.go`, its one caller `lib/configcmd/auth.go:65`, with tests in `lib/secret/status_test.go` and `lib/configcmd/auth_test.go` (FR-021, research D12)
- [X] T008 Add `Ref string` to `configcmd.Entry` and make `render` print the reference text, marked, still masked when the key is a credential — `lib/configcmd/configcmd.go`, `lib/configcmd/show.go` with tests in `lib/configcmd/show_test.go` (FR-020)

**Checkpoint**: `go test ./lib/ref/... ./lib/secret/... ./lib/configcmd/...` passes; no tool
behaviour changed yet.

---

## Phase 3: User Story 1 - Point a config key at a secret (Priority: P1) 🎯 MVP

**Goal**: `{{env:…}}` and `{{keyring:…}}` resolve at the five existing credential choke points,
with literals unchanged.

**Independent Test**: [quickstart.md](quickstart.md) scenario 1 — a reference in a trusted config
prints as a reference, and the command sees the resolved value with no vault anywhere.

- [X] T009 [P] [US1] Expand in `withPassword`, passing `trusted`, and give it an error channel: it returns `(string, bool)` today, so a failed reference cannot be reported — change the signature and its two callers `jmdb/internal/store/store.go:179` and `:199` — `jmdb/internal/store/store.go:229` with tests in `jmdb/internal/store/store_test.go` (FR-002, FR-005)
- [X] T010 [P] [US1] Expand in `accountPassword` — `jmmail/internal/cli/deps.go:46` with tests in `jmmail/internal/cli/deps_test.go` (FR-002)
- [X] T011 [P] [US1] Expand in `ResolveToken` — `jconf/internal/config/config.go:206` with tests in `jconf/internal/config/config_test.go` (FR-002)
- [X] T012 [US1] Expand in `resolveCodeHost` and thread `libconfig.Location.Trusted` from the app into it, the one new plumbing point; the stricter owner-and-mode gate in `jget/internal/cli/settings_trust_unix.go:12` stays unchanged — `jget/internal/cli/credentials.go:269`, `jget/internal/cli/root.go:118` with tests in the existing `jget/internal/cli/github_config_test.go` and `jget/internal/cli/codehosts_test.go` (FR-002, FR-016)
- [X] T013 [P] [US1] Expand in `InstanceEntry.authorization` — `jget/internal/cli/settings.go:166` with tests in `jget/internal/cli/settings_test.go` (FR-002)
- [X] T014 [US1] Fill `Entry.Ref` and `Credential.Ref` from the raw document in the four adapters — `jmdb/internal/cli/config_commands.go`, `jmmail/internal/cli/config_commands.go`, `jconf/internal/cli/config_commands.go`, `jget/internal/cli/config_commands.go`, with the matching `*_test.go` in each (FR-020, FR-021)
- [X] T015 [US1] Regression guard: a config with no reference makes no call of any kind — table test over the four adapters in `lib/configcmd/show_test.go` and per-tool `config_commands_test.go` (SC-004, FR-019)

**Checkpoint**: SC-001, SC-004 and SC-005 hold for `env` and `keyring`. MVP done.

---

## Phase 4: User Story 2 - Read from HashiCorp Vault (Priority: P1)

**Goal**: the `vault:` source resolves one field of one record over the KV HTTP API.

**Independent Test**: [quickstart.md](quickstart.md) scenario 2 — `go test ./lib/ref/... -run TestVault`
covers v1, v2, 404, empty field, 403, timeout and the redirect case with no server running.

- [X] T016 [P] [US2] Vault read client: KV v1 `GET /v1/{mount}/{path}` and KV v2 `GET /v1/{mount}/data/{path}`, `X-Vault-Token`, `X-Vault-Namespace` when set, `io.LimitReader`, GET only — `lib/ref/vault.go` with `httptest` cases in `lib/ref/vault_test.go` (FR-008, FR-009, FR-017)
- [X] T017 [US2] Bound and redirect policy: `vaultTimeout` default 5s with per-backend override as both `http.Client.Timeout` and a context deadline, `CheckRedirect` returning `http.ErrUseLastResponse`, asserted against a second `httptest` host — `lib/ref/vault.go` with cases in `lib/ref/vault_test.go` (FR-013)
- [X] T018 [P] [US2] Decode `[vault]` and `[vault.backends.*]` tables into backend structs, `kv` restricted to 1 or 2, a backend declarable only in a trusted file — `lib/ref/source.go` plus one decode-and-validate step per tool in `jmdb/internal/store/store.go` (in the config-command path, NOT in `load()` at `:299`, which `List()` runs on every shell completion and must make no request), `jmmail/internal/config/config.go`, `jconf/internal/config/config.go`, `jget/internal/cli/config.go`, with tests in each package (FR-009, FR-012, FR-019)
- [X] T019 [US2] Resolve the vault token through the existing credential chain only, never a flag, never persisted — `lib/ref/source.go` with cases in `lib/ref/source_test.go`; assert no `VAULT_ADDR` or `VAULT_NAMESPACE` is read from the environment (FR-011)
- [X] T020 [US2] Live vault test, opt-in and skipping on an empty variable — `jconf/internal/cli/vault_live_test.go` reading `JCONF_TEST_VAULT_ADDR` and `JCONF_TEST_VAULT_TOKEN`, wired into `jconf/Makefile` (FR-018)

**Checkpoint**: SC-001 and SC-003 hold for the vault source.

---

## Phase 5: User Story 3 - See which source answered (Priority: P1)

**Goal**: `config show` and `auth status` name the referenced source without printing a value.

**Independent Test**: [quickstart.md](quickstart.md) scenario 3 — an untrusted project file
holding `{{vault:…}}` reports not-applicable and issues zero requests.

- [X] T021 [US3] End-to-end report rendering per tool: reference text printed, secrets masked — `jmdb/internal/cli/config_commands.go`, `jmmail/internal/cli/config_commands.go`, `jconf/internal/cli/config_commands.go`, `jget/internal/cli/config_commands.go` with golden cases in the matching `*_test.go` (FR-020)
- [X] T022 [US3] `auth status` states for referenced credentials, using only the existing state vocabulary — `lib/configcmd/auth.go` with cases in `lib/configcmd/auth_test.go` (FR-021)
- [X] T023 [US3] Untrusted-config refusal reached from a real command, with the refusal stated on stderr — one integration test per tool in `jmdb/internal/cli/config_commands_test.go`, `jmmail/internal/cli/config_commands_test.go`, `jconf/internal/cli/config_commands_test.go`, `jget/internal/cli/settings_test.go` (FR-016)

**Checkpoint**: SC-002 and SC-005 hold; no report contains a resolved value.

---

## Phase 6: User Story 4 - Fail clearly when a source does not answer (Priority: P2)

**Goal**: timeouts and vault failures produce stable exit codes, and no secret reaches stderr.

**Independent Test**: [quickstart.md](quickstart.md) scenario 4 — a closed port returns inside the
configured timeout with code 13 and no token in the message.

- [X] T024 [US4] Failure taxonomy: miss versus failure mapped onto `Config` 3 and `Upstream` 13, diagnostics naming backend, mount and path, never the token or a body, and never falling through to another source — `lib/ref/ref.go`, `lib/ref/vault.go` with cases in `lib/ref/ref_test.go`, `lib/ref/vault_test.go` (FR-005, FR-013, FR-015)
- [X] T025 [US4] Close the jmdb reporting gaps: pass stderr through `errs.Scrub` before writing, and stop collapsing every shared error to `no_conn` so a vault failure exits 13 as `conn_error` — `jmdb/internal/cli/root.go:223` and `:99-110`, with tests in the existing `jmdb/internal/cli/cli_test.go` (`TestStatusWithoutConnection:123` is the nearest fixture) proving a registered secret does not print and a vault failure exits 13 (FR-014, FR-015)
- [X] T026 [US4] Close the jget gaps: export `Register`/`Scrub` from the shim, scrub the diagnostic writer, and append `Upstream` 13 to the code set — `jget/internal/errs/errs.go:10-30`, `jget/internal/output/render.go:91`, with tests in `jget/internal/output/render_test.go`; the documented set in `skills/jget/SKILL.md:253-262` gains rows for 3 and 13 (FR-014, FR-015, FR-022)
- [X] T027 [US4] No-request guard: a command that needs no credential issues no request, asserted with a counting fake across all four tools — `lib/ref/ref_test.go` plus one case in each tool's `config_commands_test.go` (FR-019)

**Checkpoint**: SC-002 and SC-003 hold for every failure mode in the taxonomy.

---

## Phase 7: User Story 5 - Use more than one vault (Priority: P3)

**Goal**: `{{vault.<backend>:…}}` picks a named backend, so two credentials can live in two mounts.

**Independent Test**: [data-model.md](data-model.md) — two backends configured, each reference
resolves from the backend it names.

- [X] T028 [US5] Named backend selection in source resolution, with an unknown backend name reported as a config error before any I/O — `lib/ref/source.go` with cases in `lib/ref/source_test.go` (FR-012); report both backends in `lib/configcmd/auth_test.go` (FR-021)

**Checkpoint**: all five stories independently functional.

---

## Phase 8: Polish & Cross-Cutting Concerns

**Purpose**: the agent-facing contracts and the final gate.

- [X] T029 [P] Document the reference syntax and the `[vault]` keys in the four Russian READMEs — `jmdb/README.md`, `jget/README.md`, `jmmail/README.md`, `jconf/README.md` config sections (FR-022)
- [X] T030 [P] Document the syntax, the token source and exit codes in the four skill files; `skills/jget/SKILL.md:253-262` needs rows for both 3 and 13, the others already document 3 — `skills/jmdb/SKILL.md`, `skills/jget/SKILL.md`, `skills/jmmail/SKILL.md`, `skills/jconf/SKILL.md` (FR-022)
- [X] T031 [P] Historical install/asset contract review of `llms.txt`; its no-change conclusion predates the final-review amendment and is superseded by T043 for version/verbosity and contract links (FR-022)
- [X] T032 Run every scenario in `quickstart.md` and paste the observed exit codes next to each expectation; this is the acceptance run for SC-001 through SC-006 — `specs/vault-secrets/quickstart.md`, historical evidence in `specs/vault-secrets/acceptance.md`; no source changes expected (SC-001..SC-006)
- [X] T033 Final gate: `make lint`, `make test`, and `go test ./lib/ref/... -cover` at or above 80% for the changed package; `nix build .#jmdb` stays green with the `vendorHash` untouched — no new module in `go.mod` (constitution VI, FR-010)

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: none.
- **Foundational (Phase 2)**: after Setup. BLOCKS every story — T005 needs T003 and T004, T014
  needs T007 and T008, and T015 needs T014's `Entry.Ref`.
- **US1 (Phase 3)**: after Foundational. T012 before T014. T009, T010, T011, T013 parallel.
- **US2 (Phase 4)**: after Foundational. T017 after T016; T018 after T016; T019 after T004;
  T020 last.
- **US3 (Phase 5)**: after US1, because it reports what US1 resolves.
- **US4 (Phase 6)**: after US2, because its failure modes are the vault's. T025 and T026 are
  independent of the vault and may run any time after Phase 2.
- **US5 (Phase 7)**: after US2.
- **Polish (Phase 8)**: after the stories it documents. T029, T030, T031 parallel; T032, T033 last.

### Within Each User Story

Tests come first in every task that lists them, per constitution II. Each task is one commit.

### Parallel Opportunities

- Phase 2: T003 and T004 in parallel; T007 and T008 in parallel with each other and with T005.
- Phase 3: T009, T010, T011, T013 in parallel — four different files.
- Phase 4: T016 before T017 and T018; T019 independent.
- Phase 8: T029, T030, T031 in parallel.

---

## Implementation Strategy

**MVP**: Phase 1 + 2 + 3. That alone removes literal secrets from config files for the sources
that exist today, changes no outbound behaviour, and ships a regression guard (T015).

**Incremental delivery**: US2 adds the store the requester asked for; US3 makes it visible to
agents; US4 makes its failures legible; US5 generalises it. Each phase is independently
testable and independently shippable.

**Suggested MVP scope**: Phases 1–3 (T001–T015).

---

## Requirement Coverage

| Requirement | Tasks |
|-------------|-------|
| FR-001 | T001, T003 |
| FR-002 | T004, T009, T010, T011, T012, T013 |
| FR-003 | T005 |
| FR-004 | T003, T024, T040, T041 |
| FR-005 | T009, T024, T038–T041 |
| FR-006 | T040, T041, T043 |
| FR-007 | T003, T005 |
| FR-008 | T016 |
| FR-009 | T016, T018 |
| FR-010 | T004, T016, T033 |
| FR-011 | T019 |
| FR-012 | T018, T028 |
| FR-013 | T017, T024 |
| FR-014 | T005, T025, T026, T034–T037 |
| FR-015 | T024, T025, T026, T036, T037 |
| FR-016 | T006, T012, T023 |
| FR-017 | T016 |
| FR-018 | T005, T020 |
| FR-019 | T015, T027 |
| FR-020 | T008, T014, T021 |
| FR-021 | T007, T014, T022, T028, T040, T041 |
| FR-022 | T029, T030, T031, T042, T043 |
| FR-023 | T004 |
| FR-024 | T034, T035 |
| FR-025 | T036, T037 |
| FR-026 | T038, T039 |
| FR-027 | T040, T041 |
| SC-001 | T009–T013, T016 (verified by quickstart scenario 1 and 2) |
| SC-002 | T006, T021, T022, T025, T026, T034–T041, T044 (quickstart scenarios 3, 8) |
| SC-003 | T017, T024 (quickstart scenario 4) |
| SC-004 | T002, T015 (quickstart scenario 5) |
| SC-005 | T003, T015 (quickstart scenario 1) |
| SC-006 | T029, T030, T043 (quickstart "what proves the feature works") |
| SC-007 | T034–T045 (quickstart scenario 8; pending) |
## Completion state

**Current gate**: T034–T045 are implemented and verified at code checkpoint `1ae6fbf`.
The owner approved implementation and option B; final independent review returned ship.
All five findings and the later implicit-host ambiguity regression are fixed. See the
current acceptance section for RED/GREEN, coverage and bounded verification claims.
Push/publication remains a human action, not an automatic result of these checks.

**Historical checkpoint**: T001–T033 and TD001–TD021 were completed. The then-current `make lint`, `make test`, scoped
race tests across 13 packages and `nix build .#jmdb` exit 0. Every changed non-wiring
package exceeds 80% offline coverage (82.4%–92.4%); no dependency or `vendorHash` changed.
See [acceptance.md](acceptance.md) for commands, observed codes and coverage.

The reviewer approved the trust, concurrency, diagnostics and safe logging corrections.
Parallel logging remains in place. The optional live Vault test explicitly skipped;
no live Vault read is claimed.

The owner approved TD019 implementation: Unix CA bundles use bounded owner-only file
reads and isolated verified TLS transports. TD021 supersedes the initial Windows refusal.
TD020 now stamps jmdb/jmmail and checks exact package-version output for all four tools.
The owner subsequently approved TD021: trust explicit Windows CA files without ACL/UID checks.
Live Vault and Windows runtime validation remain manual/unverified, not passing claims.

One deviation from the plan text: T014 fills `Entry.Ref` in `lib/configcmd`'s flattener
rather than in four adapters, and `Credential.Ref` in each adapter. Same output, one place
to keep in step.

---

## Tech Debt Tasks (Generated by /speckit.cleanup)

**Generated**: 2026-12-14
**Source**: Post-implementation cleanup of source references and Vault secret backend
**Priority**: Security blockers first; complete remaining work before feature acceptance.

A checked task requires implementation and current validation, not merely a debt entry.
TD001 and TD002 required remediation before later cleanup. Never treat task creation or
passing unit tests alone as security clearance (constitution I, II, IV, VI).
Write regression tests before each implementation fix. Preserve existing agent contracts.

### Security Blockers

- [X] TD001 Fix secret masking bypass in `lib/ref/parse.go:130` and `lib/configcmd/show.go:74`: `Reference` currently accepts any non-escaped string containing `{{`, and `render` prints it before checking whether the field is secret. Recognize only valid whole-value references for unmasked reporting; mask malformed secret values such as a synthetic `secret{{tail`. Public expansion and source-name diagnostics must also omit raw malformed credential values, covered in `lib/ref/completion_regressions_test.go`. Add regression cases in `lib/ref/parse_test.go` and `lib/configcmd/show_test.go`, including valid references and escaped literals (FR-014, FR-020; related T021).
- [X] TD002 Preserve config-origin trust through jget credential resolution in `jget/internal/cli/credentials.go:100,182`, `jget/internal/cli/settings.go` and `jget/internal/cli/root.go`. Passing owner/mode checks must not grant an automatically discovered project config access to keyring/Vault or allow it to declare trusted Vault backends. Thread the documented trust decision, retain the stricter file-permission checks and add command-level tests proving zero keyring/Vault calls for untrusted files, including owner-only files (FR-016; related T012, T018, T023).

### Behavior Defects

- [X] TD003 Remove eager credential expansion from jget startup in `jget/internal/cli/root.go:286` and `jget/internal/cli/credentials.go`. Separate declaration validation from token resolution; resolve only credentials needed by the requested operation. Prove `config path`, `config show` and unrelated-host operations make zero Vault requests even when another configured backend fails; retain required credential failure codes (FR-019; related T027).
- [X] TD004 Normalize the default Vault KV version consistently in `lib/ref/vault.go:73,143` and the backend adapters (`jmdb/internal/store/store.go:405`, `jget/internal/cli/config.go:116`). An omitted `kv` must use v2 for both request construction and response parsing; retain explicit v1 and invalid-version validation. Add default and named backend regression tests through the affected adapters (FR-009, FR-012; related T018, T028).
- [X] TD005 Replace syntax-only source selection in `lib/configcmd/auth.go:65` and `lib/secret/status.go:101` with availability reporting that honors US3 without introducing Vault HTTP requests. Check locally observable missing environment values, absent backend declarations and untrusted sources; preserve the existing state vocabulary and never print resolved values. Add production-resolver tests for missing env and unknown named backend, not only fake-resolver tests (FR-019, FR-021; related T022).

### Remaining Implementation Tasks

- [X] TD006 Complete T015: add no-reference regression guards in `lib/configcmd/show_test.go` and the four tools' `config_commands_test.go`. Prove literal configs preserve output and trigger no reference-source lookup or Vault request; use injected counters rather than live services (SC-004, FR-019).
- [X] TD007 Complete T020: add `jconf/internal/cli/vault_live_test.go` and wire `integration` in `jconf/Makefile` to the root `make jconf-integration` passthrough. Skip explicitly when required live variables are empty; keep the default unit suite offline. Exercise the live branch only with securely supplied credentials, never print tokens, and distinguish an unexecuted live branch from a passed integration run (FR-018; constitution II).
- [X] TD008 Complete T021 after TD001 and TD003: add command-level/golden reference-report cases in each tool's `config_commands_test.go`. Verify raw reference text, the documented reference marker and absence of resolved secrets; prove rendering makes no Vault request (FR-020, SC-002).
- [X] TD009 Complete T022 after TD005: add `auth status` reference-state coverage in `lib/configcmd/auth_test.go`, using the actual resolver wiring. Check configured, unavailable and untrusted sources, required-credential behavior, unchanged state names and masked output without Vault HTTP requests (FR-021).
- [X] TD010 Complete T023 after TD002 and TD003: add real-command untrusted-config refusal tests in `jmdb/internal/cli/config_commands_test.go`, `jmmail/internal/cli/config_commands_test.go`, `jconf/internal/cli/config_commands_test.go` and `jget/internal/cli/settings_test.go`. Assert the documented refusal on stderr and zero keyring/Vault calls; retain trusted-config positive cases (FR-016).
- [X] TD011 Complete T027 after TD003: add counting guards in `lib/ref/ref_test.go` and all four tools' `config_commands_test.go` for commands that need no credential. Include configured but unreachable Vault backends and prove zero requests through actual command startup paths, not only direct `Expand` calls (FR-019).
- [X] TD012 Complete T028 after TD004 and TD005: add successful default/named backend selection tests in `lib/ref/source_test.go` or `lib/ref/vault_test.go`, with distinct fake responses and request counters. Prove unknown backend names fail with Config before any source I/O, and report two named backends plus the default in `lib/configcmd/auth_test.go` without secrets (FR-012, FR-021).
- [X] TD013 Complete T029: finish and verify reference syntax, `[vault]`/`[vault.backends.*]` keys, token sources, defaults, trust rules and error codes in `jmdb/README.md`, `jget/README.md`, `jmmail/README.md` and `jconf/README.md`. Cross-check `skills/*/SKILL.md` and `llms.txt` against implementation and contracts. Preserve unrelated uncommitted documentation edits; do not sweep them into a cleanup commit (FR-022, SC-006).
- [X] TD014 Complete T032 after TD001–TD013 and TD015: replace placeholders and the nonmatching `-run TestVault` filter in `specs/vault-secrets/quickstart.md` with verified runnable commands, correct code expectations and remove the stash-based baseline step. Execute offline scenarios with synthetic secrets and record observed exit codes next to expectations; record the optional live scenario as passed or explicitly skipped. Re-run `make lint`, `make test`, changed-package coverage (minimum 80%, wiring exempt) and `nix build .#jmdb`; record results and close corresponding original tasks only on evidence (SC-001–SC-006; constitution II, VI).

### Review Revalidation

TD002, TD003 and TD005 passed revalidation after the 2026-12-14 review corrections:

- TD002 must also gate ordinary environment-token selection by the declared origin's trust. A project-supplied host/name must not acquire an external token merely because its environment variable exists.
- TD003 must protect lookup, expansion and publication during parallel `context` workers, and expose immutable entry snapshots. Add a race-detector regression; synchronizing only map writes is insufficient.
- TD005 must include `confluence.instances[].token` in the selected document's inventory, including malformed, unavailable and untrusted reference cases.

`TestReview*` and the race detector now cover these boundaries; the reviewer confirmed
that the fixes address the causes. None of these findings was waived.

### Acceptance Corrections

- [X] TD016 Complete the existing escape contract through `Expand`, `ExpandResolved` and the jconf/jmmail literal fallback paths. Return the parser's de-escaped literal exactly once; preserve ordinary source precedence and prove no reference-source I/O for the escaped literal in `lib/ref/ref.go`, `jconf/internal/config/config.go` and `jmmail/internal/cli/deps.go` (FR-003, reference-syntax contract).
- [X] TD017 Preserve a non-empty `vault.token` fallback in `lib/ref/vault.go` when the existing credential chain also reports a keyring failure. Fail only when no token answers; retain scrubbing and prove the returned token authenticates a fake read without leaking to diagnostics (FR-011, FR-014).

- [X] TD018 Raise offline `jmdb/internal/driver` coverage from the observed 53.1% to the constitution's 80% minimum after logging touched the package. Reuse existing SQL seams and offline fixtures; do not lower the threshold, exclude production code or enable live services to make the gate pass (SC-004; `jmdb/internal/driver/offline_execution_test.go`).

### Approved Custom CA Implementation

- [X] TD019 Implement the owner-approved `vault.ca_file` contract for default and named backends across all four tools. Load a bounded, current-owner, owner-only regular PEM file only during trusted credential resolution; reject unsafe files (Windows policy amended by TD021), clone transport/root pools without changing globals, and preserve hostname/redirect/timeout checks. Prove behavior with local TLS fixtures and adapter tests, without a live Vault (FR-022; `lib/ref/vault_ca_unix.go`, `lib/ref/vault_ca_test.go`; constitution I, IV; owner approval in chat).

### Explicit Windows CA Trust

- [X] TD021 Honor owner-approved explicit `ca_file` trust on Windows without UID/ACL verification. Keep Unix ownership/mode checks, trusted-config/selected-backend guards, readable regular-file and PEM validation, 1 MiB bounds, verified TLS/hostname, redirect refusal and private transport roots. Add portable local TLS and Windows loader regressions; document that the operator must protect the file from replacement. Windows cross-compilation is not runtime evidence (FR-022; `lib/ref/vault_ca_windows.go`, `lib/ref/vault_ca_windows_test.go`).

### Verified Packaging Follow-up

- [X] TD020 Stamp the existing jmdb/jmmail `cli.Version` variables through `flake.nix`, preserve jconf/jget wiring and version flags, and assert the exact `${pname} version ${version}` line during each package build. All four integrated Git-flake binaries report the same revision instead of `dev`/`unstable`; jget engine identity and the dependency/vendor hash remain unchanged (FR-022; `nix/package.nix`).

### Additional User Requirement

- [X] TD015 Preserve all parallel logging additions and add missing credential/reference resolution logs across the four CLIs, using the existing `lib/log` verbosity and stderr plumbing. Log source selection, trust refusal and operation outcome without credential values, Vault tokens, URL userinfo/query/fragment, raw response bodies or SQL text. Preserve transport events as metadata, use a shared safe-origin formatter and keep legacy EWS debug on the sanitized stderr logger instead of the SDK wire dump. Keep default command output unchanged, add opt-in logging/no-secret regressions, and run scoped tests and lint. Do not remove logs merely because another agent introduced them (FR-014, FR-015; `lib/log/log.go`; user request, 2026-12-14).

## Phase 9: User Story 6 — Final-review publication safeguards (Priority: P1)

**Status**: completed; T034–T041. Existing completed IDs above are historical checkpoints,
not clearance for these five newly discovered defects.

**Goal**: close the four production defects while preserving owner option B. The fifth
finding, flag documentation, is completed in Phase 10.

**Independent test**: quickstart section 8, synthetic fixtures only. Test cases must be
reviewed/approved and show behavioral RED before the corresponding defect fix; never
mark compilation failure or zero matching tests as behavioral proof. Minimal additive
metadata/DI declarations may accompany test setup only to make those tests executable.

- [X] T034 [P] [US6] Add `TestRenderVaultTokenSnapshot`, `TestPrintConfigVaultTokensRedacted` and `TestDoctorConfigVaultTokensRedacted` in `jget/internal/cli/redaction_test.go`, `jget/internal/cli/config_test.go` and `jget/internal/cli/diagnostics_test.go`; cover default/named/empty tokens, both streams, both wrappers, repeated rendering and unchanged original config/map. Use direct doctor wrappers rather than real probes; review tests and capture token-redaction RED without printing canaries (FR-024, FR-014, SC-002).
- [X] T035 [US6] After T034 approval/RED, mask non-empty default/named Vault tokens in `jget/internal/cli/config.go:Config.Render`, copying `Vault.Backends` before writes and reusing existing masks. Keep both wrappers and empty-token behavior; prove T034 GREEN and no config mutation or credential lookup (FR-024, FR-014).
- [X] T036 [P] [US6] Add `TestVaultSafeFailure` cases in `lib/ref/vault_test.go` for transport/read/401/403/other HTTP failures, direct malformed-address formatting and unchanged 404 classification. Use unregistered synthetic userinfo/base-path/query/fragment canaries; assert safe origin plus backend/target/reason and code 13 without dumping the raw error on assertion failure. Approve tests and capture RED (FR-025, FR-015, SC-002).
- [X] T037 [US6] After T036 approval/RED, format only displayed `backend.Address` through existing `lib/log/url.go:URLTarget` in `lib/ref/vault.go:failed`. Preserve request construction, typed codes, reason/backend/target, existing scrubbing and all TLS/CA/redirect/deadline rules; prove T036 GREEN (FR-025, FR-014, FR-015).
- [X] T038 [US6] Add `TestBrowserReference` regressions in new `jget/internal/cli/browser_reference_test.go` and use existing `jget/internal/cli/fingerprint_test.go` fixtures: missing/malformed/untrusted/upstream selected references, Config 3 / Upstream 13, zero browser construction/render/page calls, ordinary no-cookie success. If necessary add only a private forced-browser injection seam in `jget/internal/cli/fingerprint.go` so tests compile without a real browser; do not mistake ordinary fetch's factory for this path. Approve cases and demonstrate behavioral RED before moving credential calls (FR-026, FR-005, FR-016, SC-007).
- [X] T039 [US6] After T038 approval/RED, make `jget/internal/cli/fingerprint.go:doBrowser` resolve credentials and return any error unchanged before `a.browser()`/`Render`. Preserve normal no-cookie success and existing successful output; prove construction/render counters and error codes GREEN (FR-026, FR-005).
- [X] T040 [US6] Add `TestCodeHostStatus` cases in new `jget/internal/cli/codehost_status_test.go` and `jget/internal/cli/config_commands_test.go`; add `TestCredentialPreselected` in `lib/secret/status_test.go` and wiring regressions in `lib/configcmd/auth_test.go`. Cover B named/kind/vendor per peer, legacy GitHub, trimmed/empty env, ambiguity, duplicates, explicit/global/local document trust and backend scope; shadowed valid/malformed/unknown/embedded tokens never parse or touch keyring/Vault. Without env, check only the winning file token, selected misses/errors/locked/untrusted with no fallback, unrelated URLs, literal/escaped tokens, unchanged config-show metadata, and no secret-bearing returned status fields. Metadata-only literal/empty-file selection must not probe automatic keyring; unset metadata must preserve other tools' behavior. Approve tests and establish behavioral RED; only additive value-free metadata declarations may accompany setup (FR-004, FR-005, FR-006, FR-021, FR-027, SC-007).
- [X] T041 [US6] After T040 approval/RED, reuse existing selection in `jget/internal/cli/credentials.go` from `jget/internal/cli/config_commands.go` through `jget/internal/cli/codehost_inventory.go`, preserving effective peers, record identity, supplier trust and selected-document backend rules. Add optional preselected source/name/state handling in `lib/secret/status.go` before its generic walk; clear ConfigValue/ignored malformed text, set Selected only for selected metadata, and keep `lib/configcmd/auth.go`'s renderer and other tools' defaults. Do not duplicate env order, mutate global env, resolve overridden tokens or change stored config reporting. Prove T040 GREEN and retain lazy/concurrent per-origin caching (FR-004, FR-005, FR-006, FR-021, FR-027).

### US6 execution dependencies

| Task | Requires |
|------|----------|
| T035 | T034 approved and behaviorally RED |
| T037 | T036 approved and behaviorally RED |
| T039 | T038 approved and behaviorally RED |
| T041 | T040 approved and behaviorally RED |

T034/T035 and T036/T037 may run in parallel with separate file ownership. Keep browser,
status and CLI factory-mutating tests serial unless their isolation is proven. No task
may fix behavior before its regression is reviewed. US6 is not complete until Phase 10.

## Phase 10: Amendment polish and evidence

- [X] T042 Verify `--version` versus `-v/-vv/-vvv` with existing tests in `jmdb/internal/cli/version_test.go`, `jget/internal/cli/config_test.go` and `jconf/internal/cli/missing_config_test.go`; add the missing focused regression in new `jmmail/internal/cli/version_test.go`. Use isolated synthetic config/home fixtures and review tests before any behavior change; flag registration already works, so no artificial runtime failure is required for the docs-only correction (FR-022, SC-007).
- [X] T043 After T034–T042, fix `llms.txt` version/verbosity wording and contract links, and update `jget/README.md` plus `skills/jget/SKILL.md` for owner B, per-peer origin/trust/ambiguity, selection before parsing, no fallback after a selected-reference failure, and accurate status/report behavior. Do not change flags, install paths, other tools' ordering or repeat detailed config tables unnecessarily (FR-022, FR-006, FR-024–FR-027, SC-006, SC-007).
- [X] T044 After T034–T043, execute the new focused tests with nonzero matches, `make lint`, `make test`, scoped race, changed non-wiring >=80% coverage and four Nix builds using `specs/vault-secrets/quickstart.md` section 8. Record outcomes against `lib/ref`, `lib/secret`, `lib/configcmd` and any other changed non-wiring package; CLI exemption does not waive tests. Recheck CA/trust/no-source-I/O/other-tool regressions; no live credentials or services (SC-001–SC-007, FR-014–FR-019, FR-024–FR-027).
- [X] T045 After T044, record observed RED/GREEN/check output in `specs/vault-secrets/acceptance.md`, update `specs/vault-secrets/review.md` and `specs/vault-secrets/testing.md`, and obtain a fresh read-only security review. Preserve prior evidence as historical, distinguish unavailable Windows runtime/live Vault/protected-path scans from passes, and close T034–T045 only on observed evidence. No automatic push or publication; earlier ship verdicts do not clear this amendment (SC-002, SC-007, FR-014, FR-022).

**Current task counts**: 66 total, all completed (54 historical + 12 US6). Phases 1–8: 33;
historical TD001–TD021: 21; Phase 9 US6: 8; Phase 10 polish/evidence: 4.
**Current MVP**: T034–T041 closes the four production gaps, but publication still requires
T042–T045. T043 depends on all behavior/flag checks; T044 follows docs; T045 follows gates.
The owner approved implementation; final code checkpoint `1ae6fbf` passed all recorded
gates and fresh review. Documentation-only completion commits follow that checkpoint.
Live Vault/native Windows/protected-path scan limitations remain explicit; no push ran.
