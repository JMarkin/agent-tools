# Tasks: Per-connection read-only providers in jmdb

Feature dir: `/projects/jmarkin/agent-tools/specs/jmdb-readonly-provider`. Inputs: [spec.md](./spec.md),
[plan.md](./plan.md), [research.md](./research.md), [data-model.md](./data-model.md),
[contracts/](./contracts/), [quickstart.md](./quickstart.md).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: can run in parallel (different file, no dependency on another open task)
- Every task names the requirement it satisfies and the file it touches.
- Constitution II is non-negotiable: a test task comes before the implementation task it covers.

## Path Conventions

Repo root `/projects/jmarkin/agent-tools`. Go code under `jmdb/internal/{store,driver,cli}`.

- Existing test files in `jmdb/internal/driver`: `audit_pool_test`, `clickhouse_test`, `decimal_test`,
  `hooks_test`, `identity_test`, `postgres_test`, `redact_test`, `sqlite_audit_test`, `sqlite_test`,
  `url_test`. Live suites live **in these files**, gated on `JMDB_TEST_{PG,CH}_URL` /
  `JMDB_TEST_SQLITE_PATH` — there is no `*_integration_test.go` convention in this repo.
- Existing test files in `jmdb/internal/cli`: `analytics`, `audit_internal`, `bootstrap`, `cli`,
  `complete`, `engines`, `version`, `write_internal`. Any other name is a **new file**.
- `jmdb/internal/cli` is exempt from the coverage gate (constitution II, wiring); `internal/store` and
  `internal/driver` are not.

---

## Phase 1: Foundational (blocking every story)

**Purpose**: carry the flag from config to an opened driver and give Postgres a place to run a transaction.
Nothing user-visible yet.

- [x] T001 [P] [FR-001, FR-011, SC-003] RED: tests for the config field — round-trip with and without
      `readonly`, an old file re-saves without gaining the key, `ReadOnly`/`ConfigPath` set for a stored
      alias and empty for `JMDB_URL` — `jmdb/internal/store/store_test.go` (new file)
- [x] T002 [FR-001, FR-011] Add `ReadOnly bool` (`json:"readonly,omitempty"`) to `store.Conn`, and
      `ReadOnly bool` + `ConfigPath string` to `store.Info`; populate both in `Active()` and `Lookup()`,
      leaving them zero in the `JMDB_URL` branch — `jmdb/internal/store/store.go`
- [x] T003 [P] [FR-012] Add `store.SaveReadOnly(alias, rawURL, drv string, readOnly bool)`; make `Save`
      delegate with `false` — its documented job is "save and activate", it has no opinion on protection —
      `jmdb/internal/store/store.go`
- [x] T004 [P] [FR-002, FR-009] RED: tests for the two URL-level mechanisms — read-only SQLite DSN shape
      (`file:` prefix, `mode=ro`, path escaping, existing query parameters preserved) and the ClickHouse
      settings map — `jmdb/internal/driver/url_test.go`
- [x] T005 [FR-002] Add `driver.Options{ReadOnly bool; MaxConns int}` and replace
      `Open(url)`/`OpenWithLimit(url, n)` with `Open(url string, opt Options)`, handing the policy to the
      driver before `Connect` the way `poolLimiter` works; update every caller, including all existing test
      call sites: `audit_pool_test.go:29,97,113,143`, `identity_test.go:63`, `sqlite_audit_test.go:36`,
      `sqlite_test.go:46,73,231,391`, `postgres_test.go:46`, `clickhouse_test.go:30` —
      `jmdb/internal/driver/driver.go` plus those test files
- [x] T006 [FR-002] Change `queryRows`, `queryRowsWithTypes` and `explainLines` to accept a `querier`
      interface (`Query`/`QueryRow`) instead of `*sql.DB`, so a `*sql.Tx` can be passed — a `*sql.DB`
      satisfies it, so no other call site changes behaviour — `jmdb/internal/driver/helpers.go`
- [x] T007 [P] [FR-002] Postgres: give the driver one policy-aware handle accessor and use it in `Query`,
      `Exec` **and** `Explain` — when the policy is read-only open
      `db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})`, read rows fully, then `Rollback`; `Sample` inherits
      through `Query`; metadata methods stay on `*sql.DB` **by design** — they only read, and the acceptance
      criteria are: `Query`, `Exec`, `Explain` are guarded, `Tables`/`Columns`/`Indexes`/`ForeignKeys`/
      `RowCount` are not, and T025 proves the metadata answers are unchanged — `jmdb/internal/driver/postgres.go`
- [x] T008 [P] [FR-002, FR-009] SQLite: build `file:<escaped-path>?mode=ro` for a read-only connection,
      keep `PRAGMA query_only = ON` and `foreign_keys` as they are — `jmdb/internal/driver/url.go`,
      `jmdb/internal/driver/sqlite.go`
- [x] T009 [P] [FR-002, FR-009] ClickHouse: set `opts.Settings["readonly"] = "1"` in `ClickHouseOptions(raw)`
      when the policy is read-only — `jmdb/internal/driver/url.go`
- [x] T010 [FR-002, FR-007] Pass the policy at every open site, each with its own source of the value:
      `activeDriver`/`activeDriverLimited` from `info.ReadOnly` (forwarding `MaxConns`); `cli/meta.go:23`
      (`connect`) from the flag or the stored value; `cli/analytics.go:373` (`openSaved`) from
      `conn.ReadOnly`; `cli/complete.go:124` (`openTables`) threaded from `info.ReadOnly` through
      `fetchTables`, including the `var listTables = openTables` seam at `complete.go:35` and its fake at
      `complete_test.go:34` — `jmdb/internal/cli/{root,meta,analytics,complete}.go`,
      `jmdb/internal/cli/complete_test.go`
- [x] T011 [FR-012] `connect --readonly` flag; when the flag was not changed, call `store.Lookup(alias)` and
      pass the stored `ReadOnly` to `SaveReadOnly` (a missing alias means `false`, and a `Lookup` error other
      than "unknown" is returned as-is); when it was changed, `--readonly=false` clears the flag —
      `jmdb/internal/cli/meta.go`

**Checkpoint**: a hand-edited `"readonly": true` already changes how every engine is opened; nothing is
refused gracefully yet.

---

## Phase 2: User Story 1 — Production connection that refuses writes (P1) 🎯 MVP

**Goal**: reads work, writes fail, nothing changes, and no statement can undo the protection.
**Independent test**: `quickstart.md` §3 (SQLite) alone proves the story, escape attempt included.

- [x] T012 [P] [US1] [FR-004, FR-014] RED: predicate tests — each engine's real refusal message matches; a
      syntax error and a permission error do not — `jmdb/internal/driver/readonly_test.go` (new file)
- [x] T013 [US1] [FR-004, FR-014] Implement the enforcement-violation predicate: SQLSTATE `25006` for
      postgres, message containing `readonly` for sqlite, `code: 164` for clickhouse —
      `jmdb/internal/driver/readonly.go` (new file)
- [x] T014 [US1] [FR-004, FR-006, FR-014] RED: refusal rendering — type tag appears once, alias and config
      path present, engine text on the second line behind `  > `, exit code `errs.SQL` (12), and a syntax
      error on a read-only connection stays single-line — `jmdb/internal/cli/readonly_test.go` (new file)
- [x] T015 [US1] [FR-004, FR-005, FR-006, FR-014] In `activeDriver`/`activeDriverLimited`, wrap a violation
      on a read-only `Info` into one `dberr.SQL` whose message is
      `connection "<alias>" is read-only by configuration in "<config path>"` plus `\n  > ` and the engine's
      verbatim text; leave every other error untouched — `jmdb/internal/cli/root.go`
- [ ] T016 [P] [US1] [FR-003, FR-007, FR-009, SC-001] Live SQLite, added to the env-gated suite: read
      succeeds; `INSERT`/`CREATE`/`DROP` refused; `PRAGMA query_only=OFF; INSERT …` still refused; row count
      and schema unchanged via a control read-write connection; a read-only connection to a missing path fails
      to connect and creates no file — `jmdb/internal/driver/sqlite_test.go`
- [ ] T017 [P] [US1] [FR-003, FR-013, SC-001] Live Postgres, added to the env-gated suite: read succeeds;
      `INSERT`/`UPDATE`/`DELETE`/`CREATE`/`TRUNCATE` refused; `SET default_transaction_read_only = off;
      INSERT …` refused at the INSERT; `Explain` on a read-only connection returns a plan (proving it takes
      the same guarded path); a control read-write connection confirms no change —
      `jmdb/internal/driver/postgres_test.go`
- [ ] T018 [P] [US1] [FR-003, FR-009, SC-001] Live ClickHouse, added to the env-gated suite: `SELECT`
      succeeds; `INSERT`/`CREATE` refused with code 164; then `SET readonly = 0` and a write — record whether
      the write is still refused; if it is not, update `research.md` R5 and require a read-only server user in
      the docs before release — `jmdb/internal/driver/clickhouse_test.go`
- [ ] T019 [P] [US1] [FR-003] Multi-statement: `q` and `exec-file` stop at the first refused statement, the
      statements before it leave nothing behind, and stdout holds only their output —
      `jmdb/internal/cli/write_test.go`

**Checkpoint**: story 1 demonstrable on all three engines, escapes included; the flag is settable with
`connect --readonly`.

---

## Phase 3: User Story 2 — Explicit refusal an agent can act on (P2)

**Goal**: the refusal is unambiguous, and the agent-facing docs describe it and the env-connection caveat.
**Independent test**: `quickstart.md` §1, §7 plus the contract test in T020.

- [ ] T020 [US2] [FR-006, FR-014, SC-005] Contract test: a refused single-statement write exits 12 with
      exactly two stderr lines (`^error:sql_error\|connection ".*" is read-only by configuration in ".*"$`,
      then `^  > `) and empty stdout; a multi-statement run prints only the earlier statements' rows;
      `status`/`q`/`tables` output for a writable connection is byte-identical to the pre-feature format —
      `jmdb/internal/cli/readonly_contract_test.go` (new file)
- [ ] T021 [P] [US2] [FR-005, FR-011, FR-014, SC-002] Document in the agent skill: the `readonly` field, the
      `connect --readonly` flag, both refusal lines, the `status` field, that a `JMDB_URL` connection is never
      read-only, and the two stated limits (no session state on read-only Postgres, SQLite `ATTACH`) —
      `skills/jmdb/SKILL.md`
- [ ] T022 [P] [US2] [SC-002] Document the `readonly` field in the user README (Russian) and add the wiki page
      mirroring `wiki/jmmail/pages/read-only-guard.md` — `jmdb/README.md`,
      `wiki/jmdb/pages/read-only-guard.md`, `wiki/jmdb/INDEX.md`

**Checkpoint**: an agent that has never seen this feature knows what the error means, what the field does,
which resolution path is unprotected, and what the mode does not cover.

---

## Phase 4: User Story 3 — Seeing which connections are read-only (P3)

**Goal**: read-only state visible before a statement is sent.
**Independent test**: `quickstart.md` §2.

- [ ] T023 [US3] [FR-010, FR-011, SC-003] RED: `status` tests — a read-only alias prints four fields, a
      writable alias prints exactly the current three, a `JMDB_URL` connection is never marked —
      `jmdb/internal/cli/meta_test.go` (new file)
- [ ] T024 [US3] [FR-010] Append `|readonly` to `status` output only when the resolved connection is
      read-only — `jmdb/internal/cli/meta.go`

**Checkpoint**: all three stories deliverable independently.

---

## Phase 5: Polish & Cross-Cutting

- [ ] T025 [FR-007, FR-008, SC-004] Read-parity on a read-only connection, per engine: `tables`, `schema`,
      `describe`, `indexes`, `fks`, `count`, `sample`, `explain`, `q -f json` all succeed with unchanged
      output — `jmdb/internal/cli/engines_test.go` (env-gated, already the live CLI suite)
- [ ] T026 [FR-012, FR-013] No-bypass and flag-preservation tests: no read-write override flag exists (grep
      `allow-write|force-write` finds nothing), a re-`connect` without `--readonly` keeps the stored value, and
      `--readonly=false` clears it — `jmdb/internal/cli/meta_test.go`
- [ ] T027 [Constitution II] Coverage ≥80 % for the two non-exempt changed packages:
      `go test ./jmdb/internal/store/... ./jmdb/internal/driver/... -cover` (live suites skipped, so measure
      the file that is reachable offline), close gaps with unit tests —
      `jmdb/internal/store/store_test.go`, `jmdb/internal/driver/url_test.go`, `readonly_test.go`
- [ ] T028 [Constitution VI] Quality gates green: `gofmt -l .`, `go vet ./...`, `golangci-lint run` (mind
      `gocognit` 15 / `gocyclo` 10 / `funlen` 100), `make jmdb-test`, `make jmdb-integration`,
      `nix build .#jmdb` — record the results in the PR body
- [ ] T029 [SC-002] Walk `quickstart.md` §1–§8 on a clean `JMDB_CONFIG` and fix whatever the walk contradicts
      in `contracts/cli-output.md` or `contracts/config-schema.md`

---

## Dependencies & Execution Order

- T001–T003 (store) and T004–T009 (driver: options, `querier`, three engines) are independent tracks; both
  must land before T010.
- T006 must land before T007 (`Explain` and `Query` need `querier`).
- T010 (open sites) blocks T015 and every live test.
- T011 (`connect --readonly`) is independent of T010 but is the only supported way to set the flag without
  hand-editing, so it ships with the MVP.
- T012→T013 and T014→T015 are red-green pairs; both must precede T020.
- T016–T019 (per-engine and multi-statement live tests) run in parallel once T010 and T015 land.
- T021–T022 (docs) depend on the final wording in T015; T022 also on T024.
- T025–T029 come after all stories.

## Requirement coverage

| Requirement | Tasks |
|---|---|
| FR-001 | T001, T002 |
| FR-002 | T004–T010 |
| FR-003 | T016, T017, T018, T019 |
| FR-004 | T012, T013, T014, T015 |
| FR-005 | T015, T021 |
| FR-006 | T014, T015, T020 |
| FR-007 | T010, T016, T017, T025 |
| FR-008 | T025 |
| FR-009 | T008, T009, T016, T018 |
| FR-010 | T023, T024 |
| FR-011 | T001, T002, T021, T023 |
| FR-012 | T003, T011, T026 |
| FR-013 | T017, T026 |
| FR-014 | T012, T013, T014, T015, T020 |
| SC-001 | T016, T017, T018 |
| SC-002 | T021, T022, T029 |
| SC-003 | T001, T020, T023 |
| SC-004 | T025 |
| SC-005 | T020, T028 |

## Notes

- Live tests skip on an empty env var (constitution II), so the unit suite stays green without docker.
- Every refusal must come from the engine, never from a statement-text classifier: the user asked for a
  read-only mode, not a SQL whitelist (research R3, R6).
- No new `dberr` type, no new exit code, no new command — the additions are one JSON field, one flag, one
  `status` field, one predicate file, one `querier` interface, and read-only transactions on Postgres.
- The two escape tests (postgres `SET …=off`, sqlite `PRAGMA query_only=OFF`) are not optional: the first
  design passed the happy path and failed both.
