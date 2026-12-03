# Research: Per-connection read-only providers in jmdb

Feature: `specs/jmdb-readonly-provider/spec.md`. Every claim below was checked against the code
and the vendored module sources at the versions in `go.mod` (`pgx/v5 v5.13.0`,
`ClickHouse/clickhouse-go/v2 v2.51.0`, `modernc.org/sqlite v1.64.0`). Two mechanisms from the first
draft were falsified by live checks and were replaced; the rejected versions are kept below with the
evidence, so nobody reintroduces them.

## R1. Where the read-only policy must reach

**Decision**: Carry the policy through `store` → `cli` helpers → `driver.Open`, and apply it inside each
driver — per statement for Postgres, at open time for SQLite and ClickHouse.

**Rationale**: All 5 `driver.Open` / `OpenWithLimit` call sites sit behind two helpers —
`cli/root.go:117` `activeDriver` (14 call sites: `meta.go:97`, `query.go:46/159/182`,
`schema.go:19/53/105/127`, `write.go:20/41`, `plan.go:20`, `analytics.go:26/66/132`) and
`cli/root.go:139` `activeDriverLimited`. Three more places open a driver directly and must be covered
individually: `cli/meta.go:23` (`connect` validates the URL — no `Info` exists yet), `cli/analytics.go:373`
(`openSaved` has a `store.Conn`), `cli/complete.go:124` (`openTables(url)` receives only a URL, and the
seam `var listTables = openTables` at `complete.go:35` plus its fake in `complete_test.go:34` must carry
the policy too). A guard placed only in `activeDriver` would miss metadata reads
(`driver/helpers.go`, `postgres.go:112-221`, `sqlite.go:76-228`, `clickhouse.go:143-220`) and the
completion path.

**Alternatives considered**:
- Guard only in `cli/query.go` and `cli/write.go` — misses `sample`, `count`, `explain`, `diff`,
  `audit`, `erd`, `complete`; rejected as unsound.
- Guard inside `Query`/`Exec` of each driver only — the drivers never learn the alias or config path, so
  the refusal message (FR-005) would have to be built elsewhere anyway; two mechanisms instead of one.

## R2. How the flag is stored

**Decision**: New field on `store.Conn`: `ReadOnly bool` with `json:"readonly,omitempty"`. Propagate
into `store.Info` as `ReadOnly bool` plus `ConfigPath string` taken from the resolved
`lib/config.Location.Path`. `JMDB_URL` (env) yields `ReadOnly: false` and an empty `ConfigPath`,
because there is no config entry to read.

**Rationale**: `store.Conn` is the only persisted shape (`store.go:63`), root object at
`store.go:75`. `omitempty` keeps every existing `connections.json` byte-identical after the upgrade
(SC-003). Unknown-key loss on save (`json.Unmarshal` into `contents`, then rewrite) means the field
must live on `Conn`, not beside it. `Active()` (`store.go:106`) and `Lookup()` (`store.go:128`) are
the two resolvers, so `Info` is the natural carrier; `ConfigPath` comes free from `store.Locate()`
already called in both.

**Alternatives considered**:
- Separate top-level map `readonly: [alias...]` — a second source of truth that can drift from
  `connections`, and unknown-key rewrite would drop it.
- Encode in the URL (`?readonly=1`) — leaks into `store.Redact`/`status` output, and would be
  silently shared by any other tool reading the same URL.

## R3. PostgreSQL enforcement

**Decision**: Run every statement Postgres receives inside a transaction opened with
`sql.TxOptions{ReadOnly: true}`. `PostgresDriver.Query`/`Exec` call
`db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` when the policy is on, defer `Rollback`, and hand the
`*sql.Tx` to the row reader. `queryRows` / `queryRowsWithTypes` (`helpers.go:25-31`) take a small
`querier` interface (`Query`/`QueryRow`), which both `*sql.DB` and `*sql.Tx` satisfy, so untouched call
sites keep compiling and metadata methods (`postgres.go:112-221`) stay on `*sql.DB` — they only read.

**Rationale**: The first draft appended a session GUC
(`options=-c default_transaction_read_only=on`) to the DSN. A live PostgreSQL 17.5 check falsified it:
`default_transaction_read_only` has `context = user` in `pg_settings`, so
`SET default_transaction_read_only = off` succeeds in the same session; and because `q`/`exec-file` split
scripts and send statements in order on one session (`cli/query.go:80`, `cli/write.go:45`),
`SET …=off; INSERT …` writes on a supposedly read-only connection. A per-statement read-only transaction
cannot be lifted by a preceding `SET`: pgx maps `ReadOnly` to `pgx.AccessMode = pgx.ReadOnly`
(`pgx/v5 stdlib/sql.go:489-491`) and the server rejects a write inside it with SQLSTATE `25006` —
`cannot execute INSERT in a read-only transaction`.

Consequence for FR-007, stated in [contracts/cli-output.md](./contracts/cli-output.md): because every
statement gets a fresh transaction, session state set by an earlier statement in the same `q`/`exec-file` run
does **not** carry over on a read-only Postgres connection — `SET search_path = …; SELECT …` returns
`relation does not exist` where it works today. That is the price of a barrier no statement can lift, and it
is documented rather than hidden. `Explain` is a third door and takes the same transaction: `explainLines`
(`helpers.go:87`) takes a `querier`, and `PostgresDriver.Explain` (`postgres.go:263`) opens the read-only
transaction like `Query`/`Exec`. `Sample` builds a `SELECT` and goes through `Query`, so it inherits the guard.

**Alternatives considered**:
- Session GUC (`default_transaction_read_only=on` via DSN or `SET`) — verified bypassable in one script.
- `SET SESSION` after connect on a pooled `*sql.DB` — lands on one pooled connection only.
- Statement-text classification to refuse `SET` — a parser per dialect, still blind to `DO $$ … $$`.
- Read-only database role — stronger, but needs server-side changes; documented as the complement.

## R4. SQLite enforcement

**Decision**: Open the database through a read-only URI — `file:<path>?mode=ro`, path URL-escaped —
built in `driver/url.go` alongside `SQLitePath`, and keep `PRAGMA query_only = ON` as a second barrier.

**Rationale**: The first draft relied on `PRAGMA query_only=ON` alone. A live check falsified it:
`query_only` is a session setting, so `PRAGMA query_only = OFF` in the same session succeeds and the next
`INSERT`/`CREATE` succeeds too — and `q` splits statements (`cli/query.go:80`), so
`PRAGMA query_only=OFF; INSERT …` reaches it. `mode=ro` is a file-open flag: no SQL statement can clear it,
and every write attempt then fails with `attempt to write a readonly database`. The driver opens with
`SQLITE_OPEN_URI` (`modernc.org/sqlite conn.go:136-138`) and keeps a `file:` DSN's query string
(`conn.go:92-99`), so the mode survives.

Consequence, documented in the contract: a read-only connection to a path that does not exist fails at
connect with `error:conn_error|…` instead of creating an empty database. That is what we want — a read-only
connection must not create files — and a task covers it.

Known limit, not closed: `mode=ro` is per *file*, so `ATTACH 'other.db' AS o` inside a read-only connection
attaches a second database that is not itself read-only. jmdb does not open `ATTACH` paths itself; the
contract states the limit instead of claiming the guard covers it.

**Alternatives considered**:
- `PRAGMA query_only` only — verified bypassable by the same session.
- DSN `_pragma=query_only(1)` — same lowerable setting, plus verbatim pragma execution (`conn.go:185`),
  i.e. an injection surface when a user URL is concatenated.
- OS-level read-only file permissions — outside jmdb's control and breaks a writable alias on the same file.
- `sql.TxOptions{ReadOnly:true}` — `modernc.org/sqlite` only uses the flag to skip the begin mode
  (`tx.go:27`); no enforcement.

## R5. ClickHouse enforcement

**Decision**: Set the server setting on the connection options in `driver/url.go`'s
`ClickHouseOptions(raw)`: `opts.Settings["readonly"] = "1"`.

**Rationale**: `clickhouse-go/v2 v2.51.0` has no `ReadOnly` field and its `BeginTx` ignores
`driver.TxOptions`, returning a no-op transaction (`clickhouse_std.go:222`), so a transaction-based guard
cannot work there. `Options.Settings` (`clickhouse_options.go:173`) is sent as connection settings at
handshake (`conn.go:171-196`); the driver's `Options.fromDSN` would already turn an unrecognized
`readonly=1` DSN parameter into a setting (`clickhouse_options.go:385-398`), but jmdb builds options from
`ParseDSN` explicitly, so setting the map directly is the deterministic path. Writes fail with
`code: 164, message: Cannot execute query in readonly mode`.

Unverified: whether a session at `readonly=1` can raise it back to `0`. The setting's documented semantics
(0/1/2) say level `1` is fixed for the session, but no live cluster was reachable during research. The first
task for this engine proves or disproves it against `jmdb/docker-compose.yml`; if a raise is possible, the
docs require a read-only server user instead of claiming the setting is enough.

**Alternatives considered**:
- Append `readonly=1` to the URL string — works only while the parse path keeps forwarding unknown
  parameters; fragile if the URL is re-encoded elsewhere.
- Read-only user/role on the server — requires server-side changes; documented as the complement.

## R6. Producing jmdb's own refusal line

**Decision**: In `cli/root.go`, when the resolved `Info.ReadOnly` is true and the driver reports an
enforcement violation, render one `dberr.SQL` error whose message is
`connection "<alias>" is read-only by configuration in "<config path>"` plus a second line with the
engine's own text, indented with `  > `.

**Rationale**: `dberr.Error` renders `error:<type>|<msg>` (`dberr/dberr.go:36`, type table
`dberr/dberr.go:22-27`) and that shape is an agent contract (constitution I, non-negotiable). Embedding a
newline in `Msg` gives FR-014's two-line shape from a single `dberr.SQL` record, so the exit code stays
`errs.SQL` (12) and the prefix stays `error:sql_error`. The engine's text passes through unchanged, as the
user chose (clarify Q3, option B).

To avoid labelling unrelated failures (a syntax error on a read-only connection) as refusals, the
violation is detected per engine by one small predicate over the error: SQLSTATE `25006` for Postgres,
message containing `readonly` for SQLite, `code: 164` for ClickHouse.

**Alternatives considered**:
- New `dberr` type such as `read_only` — new prefix and exit code; breaks FR-006 and every agent that maps
  exit codes.
- Prefix every error on a read-only connection — misleading for syntax or permission failures.
- Have the drivers emit the refusal — they do not know the alias or the config path.
- Statement-text classification — R3 shows why parsed text is the wrong barrier.

## R7. Setting the flag when saving

**Decision**: `connect` gains `--readonly`. `store.Save` keeps its signature and delegates to a new
`store.SaveReadOnly(alias, url, drv string, readOnly bool)`. When `--readonly` was not passed,
`connect` reads the stored entry with `store.Lookup(alias)` and passes the value it finds, so a plain
re-connect keeps protection; a missing alias simply means `false`.

**Rationale**: `store.Save` has 9 test callers in `complete_test.go` and one production site
(`cli/meta.go:34`); keeping the signature avoids churn, and delegating with `false` is correct because
`Save`'s documented job is "save this connection and make it active" — protection is dropped only where a
caller genuinely has no opinion. `store.Lookup` already exists (`store.go:128`) and returns the stored
`Conn`.

**Alternatives considered**:
- `readonly` as a required flag on every write command — contradicts FR-013 and the spec's config-first
  framing.
- A separate `jmdb readonly <alias> on|off` command — rejected by the user in clarify Q1 (option A).
- Making `Save` take a bool — 9 test call sites updated for no behavioural gain.

## R8. Visibility in status

**Decision**: `status` prints a fourth field, `readonly`, only for read-only connections:
`alias|driver|redactedURL|readonly`. Writable connections keep the current three fields.

**Rationale**: `meta.go:86` currently emits `info.Alias+"|"+info.Driver+"|"+store.Redact(info.URL)`.
Appending a field conditionally keeps every existing `status` consumer working for writable connections
(SC-005) while making the flag discoverable (FR-010).

**Alternatives considered**:
- Always emit four fields with `readonly`/`read-write` — a contract change for every user at once.
- Put it in `connect`/`use` output — those do not run on the connection in use.

## R9. Verification approach

**Decision**: Unit tests without a live database (config round-trip, flag propagation, URI/options
construction per engine, refusal formatting, `status` output) plus live integration tests gated by the
existing variables `JMDB_TEST_PG_URL`, `JMDB_TEST_CH_URL`, `JMDB_TEST_SQLITE_PATH` (env names from
`jmdb/Makefile` and the repo AGENTS.md test matrix; `make jmdb-integration`). Each live suite also holds
the escape test for its engine — `SET default_transaction_read_only = off; INSERT …` (postgres),
`PRAGMA query_only = OFF; INSERT …` (sqlite), `SET readonly = 0` (clickhouse) — because a happy-path write
refusal proved nothing in round one.

**Rationale**: The mechanisms are engine-level, so the only proof that a write is refused is a live run per
engine: a read that succeeds, a write that fails, an escape attempt that still fails, and a control
connection opened read-write confirming nothing changed. Unit tests alone would only prove the string
handed to the driver.

**Alternatives considered**:
- Unit-only coverage — cannot prove SC-001 (zero changes) for any engine.
- Live-only coverage — puts the whole feature behind docker, leaving config and formatting untested in
  `make test`.
