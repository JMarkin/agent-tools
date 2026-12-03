# Review: per-connection read-only providers in jmdb (jmdb-readonly-provider)

**Spec**: [spec.md](./spec.md) — `specs/jmdb-readonly-provider`
**Branch**: `master`
**Date**: 2026-12-03
**Feature flag**: `[NO FLAG]` — this repo has no flag registry. The behaviour is gated by one optional
config field, absent by default: `store.Conn.ReadOnly` with `json:"readonly,omitempty"`
(`jmdb/internal/store/store.go:66`). An untouched `connections.json` therefore keeps the old behaviour.

## What was done

### Problem

`jmdb` could not protect a saved connection. One mistyped `exec` — or an agent acting on a stale
instruction — writes to a production database, and nothing in the tool stopped it (spec.md, User Story 1).

### Solution

A saved connection may carry `"readonly": true`. When the resolved connection is read-only, jmdb hands the
policy to the driver through `driver.Open`, and each engine enforces it with its own mechanism: a
per-statement read-only transaction on Postgres, `mode=ro` on the SQLite file open, the handshake setting
`readonly=1` on ClickHouse. A write then fails inside the engine; the CLI wraps that one failure into the
contract's two-line `error:sql_error` and nothing else. No new command, no new exit code, no new error type,
no runtime override for a config-resolved connection.

### Commits

| Commit | Scope |
|---|---|
| `3aedf49` | T001–T015: config field, `driver.Options`, three engine mechanisms, refusal predicate and rendering |
| `68de098` | T016–T019: env-gated live suites per engine plus the multi-statement stop test |
| `3c60319` | T020–T024: `status` field, contract tests, `jmdb/README.md`, `skills/jmdb/SKILL.md`, wiki page |
| `d64373d` | T025–T029: read parity per engine, no-bypass tests, gates, quickstart walk |

### Changed files by area

#### 1. store — the field and its resolution

- [`jmdb/internal/store/store.go:62-76`](../../jmdb/internal/store/store.go) — `Conn` gains
  `ReadOnly bool` (`json:"readonly,omitempty"`); `Info` gains `ReadOnly` and `ConfigPath`. `omitempty` is
  what makes an existing file re-save byte-identically (SC-003).
- [`jmdb/internal/store/store.go:83-97`](../../jmdb/internal/store/store.go) — `SaveReadOnly` is the new
  writer; `Save` delegates with `false`, so its documented job ("save and activate") does not silently
  claim protection.
- [`jmdb/internal/store/store.go:112-133`](../../jmdb/internal/store/store.go) — `Active()`: the `JMDB_URL`
  branch stays zero-valued (`ReadOnly: false`, empty `ConfigPath`), the config branch fills `ConfigPath`
  from `location.Path`. This is where FR-011 is encoded: an env-selected connection has no entry, so no
  policy.
- [`jmdb/internal/store/store.go:164-174`](../../jmdb/internal/store/store.go) — `contents.pick` copies
  `conn.ReadOnly` into `Info`, so both resolvers (`Active`, `Lookup`) see the same value.
- [`jmdb/internal/store/store_test.go:294-411`](../../jmdb/internal/store/store_test.go) — round-trip,
  key-omitted-on-plain-save, old-file-resave, env-zero.

#### 2. driver — options, three mechanisms, one predicate

- [`jmdb/internal/driver/driver.go:85-101`](../../jmdb/internal/driver/driver.go) — `Options{ReadOnly,
  MaxConns}` and the unexported `policySetter` hook, mirroring the existing `poolLimiter`. The policy is
  handed to the driver *before* `Connect` (`driver.go:116-121`), so a driver never opens writable when it
  was asked for read-only.
- [`jmdb/internal/driver/helpers.go:19-24`](../../jmdb/internal/driver/helpers.go) — `querier`
  (`Query`/`Exec`), satisfied by both `*sql.DB` and `*sql.Tx`; `queryRows`, `queryRowsWithTypes` and
  `explainLines` (`helpers.go:94`) take it instead of `*sql.DB`.
- [`jmdb/internal/driver/postgres.go:114-132`](../../jmdb/internal/driver/postgres.go) — `stmtHandle`:
  `BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` under the policy, always `Rollback`, never `Commit`.
  Used by `Query` (`postgres.go:245-265`), `Exec` (`postgres.go:267-282`) and `Explain`
  (`postgres.go:288-295`); `Sample` (`postgres.go:284-286`) inherits through `Query`. Metadata methods stay
  on the pool by design (`postgres.go:134-243`, comment at `:134`).
- [`jmdb/internal/driver/url.go:28-41`](../../jmdb/internal/driver/url.go) — `SQLiteReadOnlyDSN` builds
  `file:<escaped-path>?mode=ro`, keeping any `_pragma` parameters the URL already carried.
- [`jmdb/internal/driver/sqlite.go:26-50`](../../jmdb/internal/driver/sqlite.go) — read-only opens use that
  DSN; `PRAGMA query_only = ON` is kept as the second barrier (`sqlite.go:39-46`).
- [`jmdb/internal/driver/clickhouse.go:64-104`](../../jmdb/internal/driver/clickhouse.go) —
  `ClickHouseOptions(raw, readOnly)` sets `opts.Settings["readonly"] = "1"` (`:100-102`), the only guard
  this driver offers because its `BeginTx` is a no-op.
- [`jmdb/internal/driver/readonly.go:1-33`](../../jmdb/internal/driver/readonly.go) — `ReadOnlyViolation`:
  SQLSTATE `25006`, the word `readonly`, `code: 164`. The drivers never see an alias or a config path, so
  detection lives here and rendering lives in the CLI.

#### 3. cli — the five open sites, the flag, the status field

- [`jmdb/internal/cli/root.go:117-157`](../../jmdb/internal/cli/root.go) — `activeDriver` and
  `activeDriverLimited` forward `info.ReadOnly` (and `MaxConns`) to `driver.Open`; those two helpers carry
  15 call sites (14 `activeDriver`, one `activeDriverLimited` at `analytics.go:190`).
- [`jmdb/internal/cli/root.go:159-170`](../../jmdb/internal/cli/root.go) — `readOnlyRefusal`: only when
  `info.ReadOnly` *and* the error is an enforcement violation, one `dberr.SQL` whose message is
  `connection "<alias>" is read-only by configuration in "<path>"` plus `\n  > ` and the engine's verbatim
  text. Everything else — syntax errors, missing tables, permission denials — passes through untouched and
  single-line.
- [`jmdb/internal/cli/meta.go:14-54`](../../jmdb/internal/cli/meta.go) — `connect --readonly`
  (`meta.go:51-52`); when the flag was not given, the stored value is read back with `store.Lookup`
  (`meta.go:27-34`), so a plain re-connect keeps protection and `--readonly=false` clears it. The URL probe
  opens under the policy it is about to save (`meta.go:35-40`), which is why a read-only connection to a
  missing SQLite path fails at `connect` instead of being stored and failing later.
- [`jmdb/internal/cli/meta.go:85-106`](../../jmdb/internal/cli/meta.go) — `status` appends `|readonly`
  only for a protected connection (`meta.go:98-102`), so a writable line stays byte-identical.
- The three open sites outside the two helpers: [`meta.go:37`](../../jmdb/internal/cli/meta.go) (connect
  probe), [`analytics.go:373`](../../jmdb/internal/cli/analytics.go) (`openSaved`, from `conn.ReadOnly`),
  [`complete.go:124`](../../jmdb/internal/cli/complete.go) (`openTables`, threaded through
  `fetchTables`/`listTables` at `complete.go:85,104-112`).
- Tests: [`cli/readonly_test.go:1-94`](../../jmdb/internal/cli/readonly_test.go) (rendering),
  [`cli/readonly_contract_test.go:1-108`](../../jmdb/internal/cli/readonly_contract_test.go) (two lines,
  earlier rows kept, writable output unchanged), [`cli/meta_test.go:38-186`](../../jmdb/internal/cli/meta_test.go)
  (status fields, no-bypass grep, reconnect preservation, env connection writable),
  [`cli/write_test.go:64-106`](../../jmdb/internal/cli/write_test.go) (multi-statement stop),
  [`cli/engines_test.go:198-310`](../../jmdb/internal/cli/engines_test.go) (read parity per engine).

#### 4. docs — user README, agent skill, wiki

- [`jmdb/README.md:34-56`](../../jmdb/README.md) — the flag, the refusal example, the `status` field, both
  limits, the `JMDB_URL` caveat (Russian, user-facing).
- [`skills/jmdb/SKILL.md:44-96`](../../skills/jmdb/SKILL.md) — the agent contract: flag, per-engine
  mechanism, refusal shape, `status` field, `JMDB_URL` caveat, both limits; command table rows at
  `SKILL.md:237-239`; the "assuming `--readonly` protects a `JMDB_URL` connection" pitfall at `SKILL.md:298`.
- [`wiki/jmdb/pages/read-only-guard.md`](../../wiki/jmdb/pages/read-only-guard.md) — decision page,
  indexed at [`wiki/jmdb/INDEX.md:11`](../../wiki/jmdb/INDEX.md), registered as `S004` in
  [`wiki/jmdb/sources.md`](../../wiki/jmdb/sources.md).

## Design decisions falsified and replaced

Two mechanisms from the first draft passed the happy path and were broken by their own escape attempt. Both
are kept in [research.md](./research.md) with the evidence so nobody reintroduces them.

### 1. Postgres: session GUC → per-statement read-only transaction

The first draft appended `options=-c default_transaction_read_only=on` to the DSN. `default_transaction_read_only`
has `context = user` in `pg_settings`, so a statement can turn it off; and `q`/`exec-file` send their
statements in order on one session, so `SET default_transaction_read_only = off; INSERT …` wrote
(research.md R3). Replacement: `sql.TxOptions{ReadOnly: true}` per statement
(`jmdb/internal/driver/postgres.go:119-132`). A preceding `SET` cannot lift a transaction that has not
started yet; the server answers SQLSTATE `25006`.

Price, documented rather than hidden: session state does not survive between statements on a read-only
connection. Measured on the live suite container:
`SET search_path = pg_catalog; SELECT count(*) FROM users;` succeeds on a read-only connection (the `SET` is
rolled back, the read runs under the default path) and fails on a writable one with
`error:not_found|ERROR: relation "users" does not exist (SQLSTATE 42P01)`. That inversion is the limit
stated in [contracts/cli-output.md](./contracts/cli-output.md) §4.1.

### 2. SQLite: `PRAGMA query_only` → `mode=ro`

The first draft relied on `PRAGMA query_only = ON` alone. `query_only` is a session setting, so
`PRAGMA query_only = OFF; INSERT …` in one script wrote (research.md R4). Replacement: `file:<path>?mode=ro`
(`jmdb/internal/driver/url.go:31-41`), a file-open flag no statement can clear. `query_only` is kept as a
second barrier (`jmdb/internal/driver/sqlite.go:41-46`).

Consequence, kept on purpose: a read-only connection to a path that does not exist fails at `connect`
(`error:conn_error|enable sqlite foreign keys: unable to open database file (14)`, exit 13) instead of
creating an empty file.

### Alternatives rejected (not revisited)

A SQL-text classifier (`readonly.go`'s predicate is a *post-hoc* check of the engine's refusal, not a
parser), a second `OpenReadOnly` constructor (a way to open a connection that forgets the policy), a new
`dberr` type (new prefix and exit code — breaks FR-006 and every agent that maps exit codes), and a
`jmdb readonly on|off` command (rejected in clarify Q1). See research.md R1, R6, R7.

## Verified behaviours

### Automated

Run on 2026-12-03 against `HEAD = d64373d`, with the compose stack of `jmdb/docker-compose.yml` up
(`jmdb-it-postgres-1` on `55432`, `jmdb-it-clickhouse-1` on `19000`).

| Command | Result |
|---|---|
| `CGO_ENABLED=0 JMDB_TEST_PG_URL= JMDB_TEST_CH_URL= JMDB_TEST_SQLITE_PATH= go test ./jmdb/... -count=1` | PASS — every jmdb package with tests ok, live suites skipped |
| `CGO_ENABLED=0 go test ./jmdb/internal/store/... ./jmdb/internal/driver/... -cover` (live blanked) | store **82.6 %**, driver **51.3 %** (the live half of the driver suite is skipped) |
| same, with `JMDB_TEST_PG_URL=postgresql://jmdb:jmdb@127.0.0.1:55432/shop JMDB_TEST_CH_URL=clickhouse://jmdb:jmdb@127.0.0.1:19000/shop JMDB_TEST_SQLITE_PATH=$PWD/jmdb/testdata/sqlite/shop.db` | store **82.6 %**, driver **83.8 %** (T027 recorded 83.7 %; same suite, re-measured, the difference is rounding) |
| `gofmt -l jmdb lib` | PASS — no output |
| `CGO_ENABLED=0 go vet ./jmdb/...` | PASS |
| `CGO_ENABLED=0 golangci-lint run ./jmdb/...` | PASS — 0 issues (the sandbox has no C compiler, so the cgo typecheck path needs `CGO_ENABLED=0`) |

Live suites that carry the behaviour proof (`sqlite_test.go:447-546`, `postgres_test.go:190-295`,
`clickhouse_test.go:168-247`, `cli/write_test.go:64-106`, `cli/engines_test.go:198-310`) each hold three
cases: the read that must work, the write that must be refused, and the escape attempt that must also be
refused, plus a control connection proving nothing changed.

### Manual walk (`./bin/jmdb`, throwaway `JMDB_CONFIG`)

Every step below was executed; the printed text is what came back.

| Check | Observed |
|---|---|
| `connect --readonly` then `grep -c readonly` on the config | `1`; a plain save on another alias adds no key |
| SQLite write refused | `error:sql_error\|connection "guarded" is read-only by configuration in "…/connections.json"` / `  > attempt to write a readonly database (8)`, exit 12, `count users` still 4 |
| SQLite escape `PRAGMA query_only=OFF; INSERT …` via `exec-file` | refused, exit 12, same two lines, table unchanged |
| SQLite read-only to a missing path | `error:conn_error\|enable sqlite foreign keys: unable to open database file (14)`, exit 13, file not created |
| Postgres write refused | `  > ERROR: cannot execute CREATE TABLE in a read-only transaction (SQLSTATE 25006)`, exit 12 |
| Postgres escape `SET default_transaction_read_only = off; INSERT …` | `SET` accepted, `INSERT` refused with `… INSERT in a read-only transaction (SQLSTATE 25006)`, exit 12 |
| Postgres `explain` on a read-only connection | plan printed (`Seq Scan on users …`), exit 0 |
| ClickHouse write refused | `  > code: 164, message: jmdb: Cannot execute query in readonly mode`, exit 12 |
| ClickHouse escape `SET readonly = 0` | `  > code: 164, message: Cannot modify 'readonly' setting in readonly mode`, exit 12; a later write still refused |
| `status`, read-only vs writable | `guarded\|sqlite\|sqlite:///tmp/seed.db\|readonly` vs `plain2\|sqlite\|sqlite:///tmp/seed5.db` |
| `JMDB_URL=… jmdb exec 'INSERT …'` | write succeeds — env connection carries no policy (FR-011) |
| `exec --help \| grep -i readonly` / `connect --help \| grep -i readonly` | `0` / `--readonly    Open this connection read-only` |
| metadata on a read-only SQLite connection | `tables`, `schema`, `describe`, `indexes`, `fks`, `explain`, `sample users 2`, `count users` all succeed |

### Stated limits, re-checked

1. Postgres session state — see above; reproduced both ways.
2. SQLite `ATTACH` — reproduced, with one precondition the contract does not spell out: the attached file
   only becomes writable after `PRAGMA query_only = OFF` in the same run. `exec-file` with
   `PRAGMA query_only = OFF; ATTACH '/tmp/att3.db' AS o; INSERT INTO o.t(x) VALUES (1);` returned
   `affected:1`, exit 0, and the row was present in the attached file; a write to the *main* file in the
   same conditions is still refused with `attempt to write a readonly database (8)`. So `mode=ro` protects
   the file named in the URL and nothing else, exactly as documented.

## Docs drift found while walking the contract

Reported, not fixed here ([contracts/](./contracts/), [quickstart.md](./quickstart.md), [plan.md](./plan.md)
and [research.md](./research.md) are inputs of this feature and stay untouched):

1. `contracts/cli-output.md` §3 and `quickstart.md` §3 show the SQLite engine line as
   `attempt to write a readonly database (SQLITE_READONLY)`. `modernc.org/sqlite v1.64.0` prints the numeric
   extended code: `attempt to write a readonly database (8)`. The jmdb-authored first line is unaffected.
2. `contracts/cli-output.md` §3 shows the ClickHouse engine line without the client product prefix; the
   actual line is `code: 164, message: jmdb: Cannot execute query in readonly mode`. The predicate matches on
   `code: 164`, so detection is unaffected.
3. `plan.md` (Project structure) and `research.md` R5 place the ClickHouse setting in
   `driver/url.go`'s `ClickHouseOptions(raw)`; the code has `ClickHouseOptions(raw, readOnly)` in
   `driver/clickhouse.go:67`. Behaviour matches the decision, only the location and signature in the docs are stale.
4. `quickstart.md` §6 has no note that a `q` argument containing `;` is sent as a *single* statement
   (`cli/source.go:19`), and that a multi-statement `q` needs `--file`/`-` plus `--limit 0` — otherwise
   `applyLimit` (`cli/query.go:136-142`) appends `LIMIT` to the write statement and the user sees a syntax
   error instead of the refusal. Both behaviours predate this feature; the `--limit 0` requirement is pinned
   in `readonly_contract_test.go:62-76`. `exec-file` is unaffected.

## Requirement coverage

| Requirement | Where it is satisfied |
|---|---|
| FR-001 | `store.go:66,89-97`; `store_test.go:330-389` |
| FR-002 | `driver.go:106-121`, `postgres.go:119-132`, `sqlite.go:28-46`, `clickhouse.go:100-102` |
| FR-003 | live suites per engine; `write_test.go:64-106` |
| FR-004, FR-005, FR-014 | `root.go:159-170`, `readonly.go:19-33`, `readonly_contract_test.go:26-58` |
| FR-006 | `readonly_contract_test.go:46-58` (exit 12, `sql_error` prefix, two lines) |
| FR-007 | `engines_test.go:198-310` (parity per engine) |
| FR-008 | metadata untouched on `*sql.DB` (`postgres.go:134-243`); parity cases `tables`…`explain` |
| FR-009 | `readonly.go`, plus the engine-specific mechanisms above |
| FR-010 | `meta.go:98-102`; `meta_test.go:38-87` |
| FR-011 | `store.go:115-117`; `meta_test.go:89-118,172-186`; `SKILL.md:79-80` |
| FR-012 | `meta.go:27-34,51-52`; `meta_test.go:150-168` |
| FR-013 | `meta_test.go:120-136` (no `allow-write`/`force-write`), `postgres_test.go:190-295` (escape) |
| SC-001 | live suites, control connection reads back unchanged |
| SC-002 | `skills/jmdb/SKILL.md:44-96`, `jmdb/README.md:34-56`, this file and [testing.md](./testing.md) |
| SC-003 | `store_test.go:359-389`; `readonly_contract_test.go:78-107` |
| SC-004 | `engines_test.go:198-310` |
| SC-005 | `readonly_contract_test.go:78-107` |

## Not covered / residual risk

- ClickHouse `readonly=1` was verified against `clickhouse/clickhouse-server:24.8-alpine` only. A proxy that
  rewrites settings, or a cluster that overrides them per user profile, needs a re-check before release
  (plan.md Risks).
- Refusal detection is signature-based (SQLSTATE, the word `readonly`, `code: 164`). If an engine changes its
  text, the guard still holds but jmdb's own first line stops appearing and the agent sees the raw engine
  error — the same failure mode as before the feature, never a write.
- Nothing here is a security boundary: a user who can edit `connections.json`, or who runs
  `JMDB_URL=… jmdb exec`, is unrestricted by design. A read-only database role remains the complement.
