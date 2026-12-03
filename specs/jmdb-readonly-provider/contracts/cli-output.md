# Contract: CLI surface for read-only connections

Everything an agent or script can observe. Lines marked **new** are additive; nothing existing changes
shape for a writable connection.

## 1. `jmdb connect`

```text
jmdb connect <url> [--as <alias>] [--readonly[=false]]
```

| Case | stdout | exit |
|---|---|---|
| new alias, `--readonly` | `connected:<alias>` | 0 |
| new alias, no flag | `connected:<alias>` | 0 |
| existing alias, no flag | `connected:<alias>` (stored value preserved) | 0 |
| existing alias, `--readonly=false` | `connected:<alias>` (flag cleared) | 0 |
| unusable URL | `error:conn_error|<msg>` on stderr | 13 |

Unchanged: `connected:<alias>` stays the only stdout line (FR-012 adds the flag, not the output).

## 2. `jmdb status`

```text
# writable connection (unchanged)
<alias>|<driver>|<redacted-url>

# read-only connection (new, additive 4th field)
<alias>|<driver>|<redacted-url>|readonly
```

Guarantees:

- The first three fields keep their meaning and order; a reader that splits on `|` and takes fields
  1–3 is unaffected (SC-005).
- The 4th field appears only when the connection is read-only, so a writable connection's output is
  byte-identical to today (FR-010, SC-003).
- A connection resolved from `JMDB_URL` is never marked, because it has no config entry (FR-011).

## 3. Statement refusal

One failed statement produces exactly these two stderr lines and nothing else:

```text
error:sql_error|connection "prod" is read-only by configuration in "/home/u/.config/jmdb/connections.json"
  > ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)
```

| Property | Value |
|---|---|
| First line | `error:<type>|<message>`, type is the existing `sql_error` (FR-006) |
| Message contains | the alias, the config file path, the words read-only by configuration (FR-004, FR-005) |
| Second line | the engine's own text, prefixed `  > `, otherwise verbatim (FR-014) |
| Exit code | `12` (`errs.SQL`), unchanged (FR-006) |
| stdout | nothing further is printed after the refused statement. A multi-statement run prints the rows of the statements **before** it — those statements succeeded and their output is real |
| stderr | two lines for a single-statement invocation; a multi-statement `q` may also have printed `note:budget spent…` or `note:rows …` for earlier statements |
| Retries | none |

Engine-specific second lines, all produced by the engine:

```text
  > ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)   # postgres
  > attempt to write a readonly database (SQLITE_READONLY)                     # sqlite
  > code: 164, message: Cannot execute query in readonly mode                   # clickhouse
```

A non-enforcement failure on a read-only connection keeps today's single-line output, with no
read-only line (syntax errors, missing tables, permission denied).

## 4. Unchanged for read-only connections

Every read path behaves as it does on a writable connection — same stdout, same formats, same exit
codes (FR-007):
```text
jmdb tables | schema <t> | describe <t> | indexes <t> | fks <t>
jmdb q "SELECT …" [-f csv|tsv|json|jsonl] [--pretty] [--limit N] [--file -]
jmdb sample <t> -n N
jmdb count <t>
jmdb explain "…"          # plan only, no execution
jmdb audit | diff --from a --to b | erd
```

Multi-statement runs (`q`, `exec-file`) stop at the first refused statement; statements executed
before it were reads and leave no trace (FR-003).

### Stated limits of the read-only mode

Two limits are documented rather than hidden, so an agent does not over-trust the flag:

1. **Postgres: no session state across statements.** Each statement runs in its own read-only transaction,
   which is what makes the mode unliftable. A script that relies on a previous statement —
   `SET search_path = …; SELECT …`, temporary tables, `SET TIME ZONE …` — does not carry over on a read-only
   connection. On a writable connection the behaviour is unchanged.
2. **SQLite: `ATTACH` is not covered.** `mode=ro` protects the file named in the connection URL; a statement
   that attaches another database file opens it writable.

Both limits are consequences of using the engine's own enforcement, which is what FR-002 requires.

## 5. No bypass for a config-resolved connection

For a connection resolved from the config there is no flag, environment variable or config default that
turns it writable for one invocation (FR-013). Statements cannot lift the protection either: on Postgres a
`SET default_transaction_read_only = off` succeeds as a statement but the next write is still refused,
and on SQLite `PRAGMA query_only = OFF` succeeds while the file stays opened read-only.

The only ways to write are:

1. `jmdb connect <url> --as <alias> --readonly=false`, or
2. editing `"readonly"` in the config file.

Both are explicit, persistent, and visible in `status` afterwards.

`JMDB_URL` is *not* a bypass of this rule but a different resolution path: it selects a connection with no
config entry at all, and such a connection is never read-only (FR-011, `contracts/config-schema.md`). The
skill doc states this, so nobody assumes the flag protects a connection picked that way.
