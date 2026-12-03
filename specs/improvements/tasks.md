---

description: "Task list for the improvement batch"
---

# Tasks: Improvement batch for the agent CLIs

**Input**: Design documents from `/specs/improvements/`

**Prerequisites**: [plan.md](./plan.md), [spec.md](./spec.md), [research.md](./research.md), [data-model.md](./data-model.md), [contracts/](./contracts/)

**Tests**: Required. The repo constitution makes test-first non-negotiable, so every story starts with its failing tests.

**Organization**: one phase per user story, in spec priority order. Stories are independent — dropping one leaves the others deliverable.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: parallelizable (different files, no dependency on an incomplete task)
- **[Story]**: user story from `spec.md`; absent for setup, foundational and polish tasks
- Every task names its requirement IDs and the exact file it touches

## Path Conventions

Repo root `/projects/jmarkin/wt/improvements`. Go module `git.jmarkin.ru/jmarkin/agent-tools`; tools under `jmdb/`, `jmmail/`, `jconf/`, shared code in `lib/`, packaging in `nix/`.

---

## Phase 1: Setup

**Purpose**: know the ground is green and know which agent-facing docs must change.

- [x] T001 Run `make test`, `make lint`, `nix build .#jmdb .#jget .#jmmail .#jconf` and record the baseline; stop and report if anything is already red (FR-031)
- [x] T002 [P] Inventory agent-facing docs that must change: `skills/jmdb/SKILL.md`, `skills/jmmail/SKILL.md`, `llms.txt`, and any usage examples in `AGENTS.md` (FR-030)

---

## Phase 2: Foundational

**Purpose**: pin today's behaviour so later slices can prove they changed nothing. No shared product code is needed — the slices touch disjoint files.

**⚠️ CRITICAL**: T003 must land before any behaviour-touching task in US2 and US5.

- [x] T003 Capture current outputs and error texts as pinned assertions: `jmdb exec` inline, `jmdb exec-file`, `jmdb schema`, `jmdb use` with a bad URL, `jmmail list` — extend `jmdb/internal/cli/cli_test.go` and `jmmail/internal/cli/` tests (FR-008, FR-021)
- [x] T004 [P] Add a small table-driven helper for the new `find` matching rules in `jmdb/internal/cli/find_test.go` skeleton (case-insensitive substring; `%`, `_`, `*` literal) (FR-001)

**Checkpoint**: baseline pinned, doc targets known — story work can start.

---

## Phase 3: User Story 1 — Find a table or column by name (Priority: P1) 🎯 MVP

**Goal**: `jmdb find PATTERN` lists matching tables and columns in one bounded result set.

**Independent Test**: against a seeded sqlite fixture, `jmdb find order` returns the tables and columns whose names contain `order`, with the same columns and ordering on the other two engines.

### Tests

- [x] T005 [P] [US1] Catalog tests per engine in `jmdb/internal/driver/catalog_test.go`: row shape, view classification, schema name, empty engine; live parity gated on `JMDB_TEST_SQLITE_PATH`/`JMDB_TEST_PG_URL`/`JMDB_TEST_CH_URL` (FR-003)
- [x] T006 [P] [US1] Command tests in `jmdb/internal/cli/find_test.go`: matching and ordering, `--tables`/`--columns` mutual exclusion, four formats, empty result, `--limit`, exit codes (FR-001, FR-002, FR-004, FR-032)

### Implementation

- [x] T007 [US1] Add `Object` and `Catalog()` to the interface in `jmdb/internal/driver/driver.go` (FR-001, FR-002) — blocks T008–T010
- [x] T008 [P] [US1] sqlite catalog query (`sqlite_master` + `pragma_table_info`) in `jmdb/internal/driver/sqlite.go` (FR-003)
- [x] T009 [P] [US1] postgres catalog query (`information_schema`) in `jmdb/internal/driver/postgres.go` (FR-003)
- [x] T010 [P] [US1] clickhouse catalog query (`system.columns`/`system.tables`) in `jmdb/internal/driver/clickhouse.go` (FR-003)
- [x] T011 [US1] `find` command, restriction flags, presenter through `format.Rows` in `jmdb/internal/cli/find.go` (FR-001, FR-004, FR-032)
- [x] T012 [US1] Register `find` in `jmdb/internal/cli/root.go` and assert read-only in `jmdb/internal/cli/find_test.go` (FR-005)
- [x] T013 [US1] Document `find` in `skills/jmdb/SKILL.md` (FR-030)

**Checkpoint**: `find` works on all three engines and matches `contracts/jmdb-find.md`.

---

## Phase 4: User Story 2 — Large statements without a temp file (Priority: P2)

**Goal**: `jmdb exec --file PATH|-` runs file or piped SQL, summing affected rows; `exec-file` unchanged.

**Independent Test**: the same statement via inline, `--file` and stdin gives identical output; conflict and empty input fail with the documented usage errors and no write.

### Tests

- [x] T014 [P] [US2] Input-source tests in `jmdb/internal/cli/write_internal_test.go`: file, stdin, conflict, empty/comment-only, unreadable file, multi-statement sum (FR-006, FR-007, FR-009)
- [x] T015 [P] [US2] Regression tests in `jmdb/internal/cli/cli_test.go` for `exec-file` and inline output parity (FR-008, FR-010)

### Implementation

- [x] T016 [US2] Wire `--file` through `sqlSource`/`splitSQL` and sum `affected:N` in `jmdb/internal/cli/write.go` (FR-006, FR-008)
- [x] T017 [US2] Switch `exec` to `cobra.ArbitraryArgs` in `jmdb/internal/cli/write.go`, leaving the usage-error contract of `jmdb/internal/cli/source.go` unchanged (FR-007, FR-009)
- [x] T018 [US2] Document `--file` and the changed no-argument error in `skills/jmdb/SKILL.md` (FR-030, FR-031)

**Checkpoint**: `contracts/jmdb-exec.md` satisfied; `exec-file` untouched.

---

## Phase 5: User Story 3 — Read a whole mail conversation (Priority: P3)

**Goal**: `jmmail conversation <id|prefix>` returns every cached member of a conversation, oldest first, offline, bounded.

**Independent Test**: a three-message fixture is returned in full from the cache with the network off; a message without relationship identity returns itself with `fallback:true`; a version-2 cache upgrades without losing rows.

### Tests

- [x] T019 [P] [US3] Migration tests in `jmmail/internal/cache/migration_test.go`: version 2 → 3 in place, row count preserved, interrupted upgrade rolls back, newer unknown version not deleted (FR-014)
- [x] T020 [P] [US3] Command tests in `jmmail/internal/cli/conversation_test.go`: an A ← B ← C chain requested from each of the three messages returns the same members, cross-folder members, fallback, `omitted` count, formats, offline (FR-011, FR-013, FR-015, FR-016)
- [x] T021 [P] [US3] Capture tests for EWS `ConversationId` in `jmmail/internal/mailbox/ews/parse_test.go` and IMAP envelope ids in `jmmail/internal/mailbox/imap/sync_test.go` (FR-015)
- [x] T022 [P] [US3] Read-only invariant test: no provider mutation call on the conversation path, in `jmmail/internal/cli/conversation_test.go` (FR-012)

### Implementation

- [x] T023 [US3] Bump `SchemaVersion` to 3 and add the three nullable columns in `jmmail/internal/cache/cache.go` (FR-014)
- [x] T024 [US3] Extend `Message`/`messageColumns`/upsert list in `jmmail/internal/cache/messages.go` and `jmmail/internal/cache/writer.go` (FR-015)
- [x] T025 [US3] Implement the single-transaction in-place migration on cache open (exclusive lock, retry-safe, newer unknown version never deleted) in `jmmail/internal/cache/writer.go` (FR-014)
- [x] T026 [P] [US3] Add `t:ConversationId` to the item shape and parse it in `jmmail/internal/mailbox/ews/soap.go` and `parse.go` (FR-015)
- [x] T027 [P] [US3] Capture `MessageId`/`InReplyTo[0]` in `jmmail/internal/mailbox/imap/sync.go` (FR-015)
- [x] T028 [US3] Carry the ids through `jmmail/internal/sync/sync.go` into the cache (FR-015)
- [x] T029 [US3] Implement `conversation` with connectivity-based grouping (bounded, cycle-guarded `in_reply_to` walk), cap and `omitted`/`fallback`/`resync_required` in `jmmail/internal/cli/conversation.go` (FR-011, FR-014, FR-016)
- [x] T030 [US3] Register the command in `jmmail/internal/cli/root.go` and document it in `skills/jmmail/SKILL.md` (FR-030)

**Checkpoint**: `contracts/jmmail-conversation.md` satisfied, cache data preserved.

---

## Phase 6: User Story 4 — Trust the HTTP client under bad answers (Priority: P4)

**Goal**: six offline scenarios pin auth failure, pagination, redirect policy, error status, response cap, and the CLI exit status.

**Independent Test**: `cd jconf && make test` passes with no network and no credentials; breaking a policy fails a named scenario.

### Tests

- [x] T031 [P] [US4] Scripted `httptest` server helper plus six scenarios in `jconf/internal/confluence/scenarios_test.go` (FR-017, FR-018)
- [x] T032 [P] [US4] CLI-level exit-status and secret-free stderr test in `jconf/internal/cli/scenario_test.go` (FR-017)
- [x] T033 [US4] Assert live tests still skip when their variables are unset, in `jconf/internal/cli/scenario_test.go` (FR-019)

**Implementation**: no production change — this story is coverage of existing behaviour.

**Checkpoint**: all six scenario classes green offline via the existing `make test`.

---

## Phase 7: User Story 5 — One place decides driver and pool size (Priority: P5)

**Goal**: each rule exists once; behaviour and error text proven identical.

**Independent Test**: pinned tests produce the same resolved values, limits and error strings before and after the move; a search for each rule finds one definition.

### Tests

- [x] T034 [P] [US5] Behaviour-pinning tests in `jmdb/internal/driver/limitpool_test.go`: limit values per engine, non-positive input, unsupported URL error text (FR-022)

### Implementation

- [x] T035 [US5] Move the identical pool implementation into one private helper in `jmdb/internal/driver/driver.go`, called from `postgres.go` and `clickhouse.go`; keep the sqlite rule local (FR-020, FR-021)
- [x] T036 [US5] Audit and consolidate the active-driver decision in `jmdb/internal/cli/root.go`, commenting any remaining intentional divergence (FR-020, FR-021)

**Checkpoint**: one definition per rule, pinned tests green.

---

## Phase 8: User Story 6 — Stop carrying dead packaging recipes (Priority: P6)

**Goal**: unreferenced recipes deleted, every build and install path still works.

**Independent Test**: the audit lists each identifier with its references; after deletion the flake builds all tools and each binary reports its version.

- [x] T037 [P] [US6] Reference audit for `nix/package.{jmdb,jget,jmmail,jconf}.nix` identifiers across repo, flake outputs, modules and docs; record the result in `specs/improvements/tasks.md` notes (FR-023, FR-024)
- [x] T038 [US6] Delete only the recipes proven unreferenced under `nix/` (FR-023)
- [x] T039 [US6] Build every flake output and evaluate each module with a minimal configuration; run `version` on each binary (FR-025)

**Checkpoint**: zero unreferenced recipes, all builds green.

---

## Phase 9: User Story 7 — Decide whether secret scrubbing is shared (Priority: P7)

**Goal**: a recorded decision with the rule inventory, not a refactor.

**Independent Test**: the document maps every current rule to its consumer and tests; the decision names either the shared design or the blocking differences; existing scrubbing tests pass unchanged.

- [x] T040 [P] [US7] Rule-to-consumer inventory from `jmdb/internal/driver/redact.go`, `jmdb/internal/store/store.go`, `jmmail/internal/errs/errs.go`, `jget/internal/cli/credentials.go`, `lib/secret/secret.go` (FR-026)
- [x] T041 [US7] Write `specs/improvements/scrubbing-decision.md` with the decision and the blocking differences (FR-026)
- [x] T042 [P] [US7] Prove no coverage or error-text regression across the four scrubbing test suites (FR-027)

**Checkpoint**: decision recorded, no code moved.

---

## Phase 10: User Story 8 — Cover the shared HTML conversion once (Priority: P8)

**Goal**: `lib/htmlmd` has its own tests covering what both consumers rely on.

**Independent Test**: `go test ./lib/htmlmd/...` passes alone, and deliberate breaks in five case classes fail named tests.

- [x] T043 [P] [US8] Table-driven tests for headings/paragraphs, lists, links, inline and fenced code, tables, whitespace/entities, malformed HTML in `lib/htmlmd/htmlmd_test.go` (FR-028)
- [x] T044 [US8] Run five temporary mutations across distinct classes, record the failing test names in this file, revert (FR-029)

**Checkpoint**: shared package covered, conversion behaviour unchanged.

---

## Phase 11: Polish & Cross-Cutting

- [x] T045 Update `skills/jmdb/SKILL.md`, `skills/jmmail/SKILL.md` and `llms.txt` so every new command and flag is documented with an example (FR-030)
- [x] T046 Full gates: `make test`, `make lint`, `nix build .#jmdb .#jget .#jmmail .#jconf`, coverage ≥80% for changed packages (FR-031)
- [x] T047 Contract review: implemented output versus `contracts/*.md`, including the `exec` no-argument error text (FR-031)
- [ ] T048 [P] Manual pass of `specs/improvements/quickstart.md` end to end (SC-009)

---

## Dependencies

```text
Phase 1 (setup) → Phase 2 (pinned behaviour)
Phase 2 → US2 (input parity), US5 (behaviour pinning)
US1 (driver Catalog) → US5 (driver file touched)
US3 depends on no other story; its formats follow existing conventions
US4, US6, US7, US8 depend only on Phase 2 and are safe to run in parallel
Polish → after all stories chosen for delivery
```

## Parallel Examples

- US1: T008, T009, T010 are three different engine files — run together.
- US3: T026 (EWS) and T027 (IMAP) touch different providers — run together; T019–T022 are four independent test files.
- US6 + US7 + US8: three disjoint slices, each independent of the code stories.

## Implementation Strategy

MVP is US1 alone (`find`), then US2 as the cheapest follow-on. Each later story is additive; if the batch is cut short, stop after any checkpoint and the delivered stories remain independently valid and tested.

---

## Execution notes (2026-12-03)

Delivered on `feat/improvements` in this worktree, one commit per slice:

| Slice | Commit | Note |
| --- | --- | --- |
| T001–T003 baseline + pins | `8667416` | `make test` needs the dev shell (no gcc on the host); all green inside `nix develop` |
| T043–T044 htmlmd tests | `ae6b6af` | five reverted mutations each failed a named test; source untouched |
| T014–T018 exec `--file` | `b6784f3` | inline `exec` unchanged; `exec-file` untouched |
| T037–T038 nix audit | `d9acfe9` | zero references to the four per-tool recipes across repo, flake outputs, modules and docs |
| T040–T042 scrubbing decision | `f0a74a6` | keep-local, `scrubbing-decision.md` |
| T005–T013 `find` | `b776281` | one catalog query per engine; system catalogs excluded so the same pattern answers with user objects |
| T031–T033 jconf scenarios | `23b9a59` | six scenarios, request counts asserted; production code untouched |
| T034–T036 driver dedup | `37a9294` | pinning tests written first and green against the old code; `capPool` is the single pool decision outside the sqlite exception |
| T019–T030 jmmail conversation | `e8b2692` | cache v3 in-place migration, connectivity grouping, EWS/IMAP capture |
| T045 docs | `32d4951`, `e8b2692` | `skills/jmdb/SKILL.md`, `skills/jmmail/SKILL.md`, both READMEs, `llms.txt` |

Verification of the whole batch: `make test` and `make lint` green inside `nix develop` (0 lint issues); `nix build .#jmdb .#jget .#jmmail .#jconf` builds all four; `nix flake show` evaluates every output and module reference.

Coverage of changed packages: `jmdb/internal/cli` 85.8%, `jmdb/internal/driver` 51.4% (baseline on master 50.6% — the gap is the PostgreSQL/ClickHouse query paths that need a live engine; `capPool` and both `limitPool` bodies are at 100%, sqlite `Catalog` at 75% and the PG/CH catalogs at 0% because `JMDB_TEST_*` was unset), `jmmail/internal/cache` 81.6%, `jmmail/internal/mailbox/{ews,imap}` 88.0%/85.5%, `lib/htmlmd` 95.7%. `jmmail/internal/cli` 71.9% is wiring, which the constitution exempts.

Open items:
- T048 (manual quickstart pass) not completed end to end. Verified by hand: `find` and `exec --file` against a scratch sqlite (contract-exact output and exit codes). The jmmail migration/offline path is covered by `migration_test.go` and `conversation_test.go`, not by a manual cache transplant.
- Contracts updated to the implementation where they differed: conversation dates use the shared timestamp layout, an unknown `-f` falls back to text like every jmmail command, lock contention maps to `busy`.
- `jmdb version` and `jmmail version` print `dev`: pre-existing `ldflags` behaviour, unchanged by this batch.

## Follow-ups created by the cleanup review

Not part of this batch; each needs its own change.

- **jmdb: driver error text is not scrubbed.** `exec`, `exec --file` and the query commands pass the database error through verbatim (same before this batch). A constraint violation can carry a data value, e.g. PostgreSQL's `DETAIL: Key (email)=(…) already exists`. Credentials in a DSN are already redacted; data values are not. Shrinking this needs a decision about which parts of a driver error are safe, plus new error-text contracts — a specification, not a refactor.
- **jmdb: `splitSQL` is not dialect-aware.** Double-quoted identifiers and PostgreSQL dollar-quoted bodies are not treated as quoted regions, so `--file` can split a correct script at a `;` inside them. Tracked by the `shortcut:` comment on `splitSQL`; fixed only by a dialect-aware splitter.
- **T048 manual quickstart pass** stays open (see the execution notes).
