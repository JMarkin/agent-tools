# Implementation Plan: Per-connection read-only providers in jmdb

**Branch**: `master` (no feature branch hook configured) | **Date**: 2026-02-14 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/jmdb-readonly-provider/spec.md`

## Summary

A saved connection may be marked read-only in `connections.json`. When it is, `jmdb` enforces read-only
with the engine's own mechanism and nothing a later statement does can lift it: Postgres runs each
statement in `sql.TxOptions{ReadOnly: true}`, SQLite opens the file with `mode=ro` (URI), ClickHouse sets
the connection setting `readonly=1`. A refused write is reported as one
`error:sql_error|connection "<alias>" is read-only by configuration in "<path>"` line followed by the
engine's unchanged text. The flag is set with `connect --readonly`, persists in the config, is visible in
`status`, and cannot be bypassed for a config-resolved connection. Design rationale, including the two
mechanisms falsified by live checks, is in [research.md](./research.md).

## Technical Context

**Language/Version**: Go 1.24+ (`go.mod` module `git.jmarkin.ru/jmarkin/agent-tools`)

**Primary Dependencies**: `jackc/pgx/v5 v5.13.0` (stdlib adapter), `ClickHouse/clickhouse-go/v2 v2.51.0`,
`modernc.org/sqlite v1.64.0`, `spf13/cobra`; shared `lib/config`, `lib/errs`

**Storage**: JSON config `connections.json` (path resolution via `lib/config.Locate`: `--config`,
`JMDB_CONFIG`, `./.jmdb`, XDG, `~/.config/jmdb`, `~/.jmdb`)

**Testing**: `make jmdb-test` (unit, live env vars blanked), `make jmdb-integration` (docker compose,
`-p 1`), live variables `JMDB_TEST_PG_URL`, `JMDB_TEST_CH_URL`, `JMDB_TEST_SQLITE_PATH`

**Target Platform**: Linux/macOS CLI, `CGO_ENABLED=0`

**Project Type**: single CLI tool inside a Go monorepo; `jmdb` code never imported by other tools

**Performance Goals**: no measurable slowdown for read-write connections; a read-only Postgres connection
adds one `BEGIN`/`ROLLBACK` per statement (sub-millisecond, same round trip count as an implicit
transaction), SQLite and ClickHouse add nothing per statement

**Constraints**: no new exit codes or error type prefixes (existing agent contract); existing
`connections.json` files must load and re-save unchanged; no bypass flag for config-resolved connections;
a read-only SQLite connection to a missing file must fail rather than create it

**Scale/Scope**: 3 engines, ~8 production files touched, 1 new config field, 1 new driver file, 0 new commands

## Constitution Check

`.specify/memory/constitution.md` is in force and its principles are NON-NEGOTIABLE. Checked against this
plan:

| Principle | Status | Where |
|---|---|---|
| I. Agent contract is the interface — a change needs a spec, stdout payload only, no new shapes | PASS | this spec + `contracts/`; FR-006 forbids new error types and exit codes; refusals stay on stderr |
| II. Test-first (red-green-refactor); no live server in the default suite; ≥80 % coverage for changed packages, `cli` wiring exempt | AT RISK → tasks are ordered test-first (T001, T004, T012, T014, T023 are red before their implementation tasks), live suites are env-gated, and T027 enforces the coverage gate for `internal/store` and `internal/driver` | tasks T001…T029 |
| III. One module, one library boundary | PASS | only `jmdb/internal/{store,driver,cli}` changes; no `lib/` addition, no cross-tool import |
| IV. Security: no secrets in logs, errors scrubbed | PASS | the refusal prints the alias and config *path*, never the URL; `store.Redact` stays the only URL renderer |
| V. Commit convention, no agent `git push` | PASS | implementation stops at the gate; commits are the user's action |
| VI. Quality gates: `make lint`, `make test`, `nix build .#jmdb`, complexity `gocognit` 15 / `gocyclo` 10 / `funlen` 100 | AT RISK → T028 runs all of them; the two changed packages stay small, but the `Open` signature change touches many files, so the complexity check is part of the task, not an afterthought | task T028 |

Neither AT RISK item is a violation yet; both are gates that must be green before the work is called done.

## Project Structure

### Documentation (this feature)

```text
specs/jmdb-readonly-provider/
├── plan.md              # this file
├── research.md          # Phase 0: decisions, falsified mechanisms, rejected alternatives
├── data-model.md        # Phase 1: config field, resolved connection, refusal
├── quickstart.md        # Phase 1: runnable validation per engine, incl. escape attempts
├── contracts/           # Phase 1: CLI surface agents depend on
│   ├── config-schema.md
│   └── cli-output.md
└── tasks.md             # Phase 2 (speckit-tasks)
```

### Source Code (repository root)

```text
jmdb/
├── internal/store/store.go          # +Conn.ReadOnly, Info.ReadOnly/ConfigPath, SaveReadOnly
├── internal/driver/driver.go        # +Options{ReadOnly, MaxConns}, Open signature
├── internal/driver/helpers.go       # queryRows/queryRowsWithTypes take a querier, not *sql.DB
├── internal/driver/postgres.go      # per-statement BeginTx(ReadOnly) in Query/Exec
├── internal/driver/sqlite.go        # mode=ro URI + PRAGMA query_only
├── internal/driver/url.go           # +ClickHouseOptions readonly setting, +SQLiteReadOnlyDSN
├── internal/driver/readonly.go      # +violation predicate per engine (new)
├── internal/cli/root.go             # +policy passed to Open, +refusal wrapping
├── internal/cli/meta.go             # +connect --readonly, +status field
├── internal/cli/analytics.go        # +policy in openSaved/diff/erd
├── internal/cli/complete.go         # +policy through the listTables seam
└── internal/cli/*_test.go           # unit + live tests (some new files)

skills/jmdb/SKILL.md                 # flag, refusal shape, env-connection caveat
wiki/jmdb/pages/read-only-guard.md   # new page, mirrors wiki/jmmail/pages/read-only-guard.md
jmdb/README.md                       # connections.json field documented (Russian)
```

## Phase 0: Research

Complete — see [research.md](./research.md). Open questions: none blocking. One item to prove live during
implementation: whether a ClickHouse session at `readonly=1` can raise it (R5); the docs fall back to a
read-only server user if it can.

## Phase 1: Design

1. **Data model** — [data-model.md](./data-model.md): config field, resolved-connection carrier, policy,
   refusal, and the state rules that keep existing files valid.
2. **Contracts** — [contracts/config-schema.md](./contracts/config-schema.md) and
   [contracts/cli-output.md](./contracts/cli-output.md): the JSON field, the `connect --readonly` surface,
   the refusal lines, and the `status` extension, each with what stays unchanged.
3. **Quickstart** — [quickstart.md](./quickstart.md): per-engine validation runnable by hand, including the
   three escape attempts that broke the first design.

## Key design decisions (summary)

| Decision | Choice | Why (detail in research.md) |
|---|---|---|
| Enforcement point | Each driver, reached through `driver.Open` | Covers all open sites incl. completion and `diff` (R1) |
| Postgres | per-statement `BeginTx(ReadOnly: true)`; `querier` in `helpers.go` | session GUC verified bypassable via `SET …=off` (R3) |
| SQLite | `file:<path>?mode=ro` URI + `PRAGMA query_only` | pragma alone verified bypassable via `PRAGMA query_only=OFF` (R4) |
| ClickHouse | `opts.Settings["readonly"] = "1"` | `BeginTx` ignores `ReadOnly`; settings are the only route (R5) |
| Refusal shape | one `dberr.SQL` with a newline, engine text as `  > ` line | Two lines, no new type or exit code (R6) |
| Setting the flag | `connect --readonly`, stored value preserved on plain re-connect | No bypass, no signature churn (R7) |
| Visibility | `status` gains a 4th field only when read-only | Existing consumers unaffected (R8) |

## Complexity Tracking

Two pieces of complexity are deliberate:

1. `driver.Open` gains an options parameter (5 call sites + 6 test call sites) instead of a second
   `OpenReadOnly` constructor — a second constructor leaves a way to open a connection that forgets the
   policy.
2. `helpers.go`'s row readers take a `querier` interface instead of `*sql.DB` — the only way to run a
   Postgres statement inside a read-only transaction without duplicating the row-scanning code.

## Risks

- **ClickHouse `readonly=1`** — verified live: `SET readonly = 0` fails with code 164 and a later write is
  still refused, so the setting is a real barrier on this cluster. Still worth re-checking on a proxy-fronted
  cluster at release time.
- **SQLite `mode=ro`** changes one behaviour on purpose: a read-only connection to a non-existent path now
  fails to connect instead of creating a file. Contract and docs state this.
- **Postgres metadata reads and `Explain`**: `Explain` runs inside the same read-only transaction as
  `Query`/`Exec`; the remaining metadata methods only read, and if one ever needs to write it must go through
  `Query`/`Exec` or opt into the transaction explicitly.
- **Session settings do not survive on a read-only Postgres connection**: each statement gets a fresh
  transaction, so `SET search_path = …; SELECT …` in one run no longer works there. Documented in
  `contracts/cli-output.md` §4 as a stated limitation, because a barrier no statement can lift costs this.
- **SQLite `ATTACH`** opens an extra database that `mode=ro` does not cover — confirmed live: `ATTACH` and a
  `CREATE TABLE` inside the attached file both succeed on a read-only connection. Stated as a limit in the
  contract rather than claimed closed.
- **`JMDB_URL`** resolves a connection with no config entry, so it is unprotected by design; the skill doc
  and contract say so explicitly, because the spec's "no bypass" claim is scoped to config connections.
