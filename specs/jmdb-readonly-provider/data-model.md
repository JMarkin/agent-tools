# Data Model: Per-connection read-only providers in jmdb

Derived from [spec.md](./spec.md) FR-001…FR-014. No database schema changes: the only persisted
structure is jmdb's own JSON config, and the only runtime structures are the resolved connection and
the refusal.

## Entity: Saved connection (`store.Conn`)

One named entry in `connections.json`. Lives at `jmdb/internal/store/store.go:63`.

| Field | Type | JSON key | Rules |
|---|---|---|---|
| Alias | string (map key) | `connections.<alias>` | Unchanged. Unique, user-chosen, defaulted from the URL's last path segment (`cli/meta.go:41`) |
| URL | string | `url` | Unchanged. Secret-bearing; never printed unredacted (`store.Redact`) |
| Driver | string | `driver` | Unchanged. One of `sqlite`, `postgres`, `clickhouse` |
| ReadOnly | bool | `readonly,omitempty` | **New.** Absent or `false` → read-write. `true` → every statement on this connection runs under engine-enforced read-only |

**Validation** (mirrors FR-001, FR-012, FR-013):

- A file without the key loads as `false`; a file with `"readonly": false` behaves identically
  (FR-001, SC-003).
- Saving with `true` writes `"readonly": true`; saving with `false` writes no key at all
  (`omitempty`), so round-tripping an old file is byte-identical.
- No other value is accepted: the key is a JSON boolean, and a malformed file already fails
  `store.load()` before this feature (unchanged error path, `error:no_conn|…`).
- The flag belongs to the entry, not to the file: two aliases pointing at the same URL may differ.

**State transitions**

| From | Trigger | To |
|---|---|---|
| absent (`false`) | `connect <url> --as a --readonly` | `true` |
| `true` | `connect <url> --as a` (flag not passed) | `true` — a re-connect keeps protection (R7) |
| `true` | `connect <url> --as a --readonly=false` | `false` |
| `true` | hand-edited config / alias deleted | applied on the next invocation only; nothing is cached |

## Entity: Connection in use (`store.Info`)

The connection a single command resolved. Lives at `store.go:69`, resolved by `Active()`
(`store.go:106`) or `Lookup()` (`store.go:128`).

| Field | Type | Source | Rules |
|---|---|---|---|
| Alias | string | config active alias, or `env` | Unchanged |
| URL | string | config entry (password attached for a trusted store) | Unchanged |
| Driver | string | config entry, or `driver.Detect(url)` for env | Unchanged |
| ReadOnly | bool | config entry | **New.** `false` for `JMDB_URL`, which has no entry (FR-011) |
| ConfigPath | string | `lib/config.Location.Path` | **New.** Empty for `JMDB_URL`; may be a not-yet-existing path when bootstrapping |

**Invariants**

- `ReadOnly` is never inferred from the URL, the driver name, or a command flag (FR-013).
- `ReadOnly == true` implies `ConfigPath != ""`: a read-only connection always has a config file the
  refusal can point at (FR-005).
- `JMDB_URL` never yields `ReadOnly == true`, because there is no entry to carry the flag (FR-011).
- A read-only `Info` is the only thing that makes a driver open read-only; the driver keeps no opinion, so
  `diff --from a --to b` can mix one read-only and one writable connection.

## Entity: Read-only policy (driver side)

The value handed to `driver.Open` — `driver.Options{ReadOnly bool, MaxConns int}` — and consumed inside
each driver's `Connect`. Not persisted; derived per invocation from `Info`.

| Engine | Applied as | Engine error on a write |
|---|---|---|
| `postgres` | `db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` per statement | `cannot execute INSERT in a read-only transaction` (SQLSTATE 25006) |
| `sqlite` | file opened as `file:<path>?mode=ro`, plus `PRAGMA query_only = ON` | `attempt to write a readonly database` |
| `clickhouse` | connection setting `readonly=1` | `code: 164, message: Cannot execute query in readonly mode` |

State rule: the policy is fixed for the invocation and no statement can raise it (FR-002). A script that
issues `SET default_transaction_read_only = off` or `PRAGMA query_only = OFF` succeeds as a statement but
changes nothing: the next write is still refused, because Postgres opens a fresh read-only transaction per
statement and SQLite's `mode=ro` is a file-open flag. If a driver cannot apply its mechanism, `Connect`
fails with the existing `error:conn_error|…` — a connection that cannot be made read-only is never opened
writable (FR-009).

Side effect to keep: a read-only SQLite connection to a path that does not exist fails to connect instead
of creating an empty database.

## Entity: Refusal

The reported failure when a statement violates the policy (FR-004, FR-005, FR-006, FR-014).

| Part | Source | Example |
|---|---|---|
| Type tag | existing `dberr.SQL` | `sql_error` |
| jmdb line | alias + config path from `Info` | `connection "prod" is read-only by configuration in "/home/u/.config/jmdb/connections.json"` |
| Engine line | driver error, unchanged, indented `  > ` | `  > ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)` |
| Exit code | `errs.SQL` = 12, unchanged | `12` |

Rules:

- Exactly one refusal record per failed statement: the type tag appears once, on the jmdb line only.
- The engine's text is passed through verbatim; jmdb does not reword it (clarify Q3, option B).
- A failure that is not an enforcement violation (syntax error, missing table, permission denied) is
  reported exactly as today, with no read-only line — the predicate behind this lives in
  `research.md` R6.
- Nothing is retried: the statement is sent once, fails once.

## Relationships

```text
connections.json ──< Saved connection (alias) ──1:1──> Connection in use (per invocation)
                                                            │
                                                            ├─ Options{ReadOnly} ──> Driver.Connect
                                                            └─ alias + ConfigPath ──> Refusal line
```

A refusal is only produced when a *Connection in use with ReadOnly=true* received an
*enforcement violation* from a driver opened with the same policy — the two cannot disagree, because
both are derived from the same `Info`.
