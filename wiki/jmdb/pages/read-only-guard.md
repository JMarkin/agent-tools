---
title: Read-only connections
type: decision
sources: [S004]
updated: 2026-12-03
---

# Read-only connections

Agents point jmdb at production databases and sometimes write by accident. A per-connection
read-only setting, enforced by the engine rather than by classifying statement text, removes
that failure class (S004).

## The setting

A `config.toml` connection table takes an optional `readonly = true`. Absent means writable,
and `readonly = false` is written back as an absent key, so a pre-feature file round-trips
unchanged (S004). `jmdb connect <url> --as <alias> --readonly` sets it, a plain re-connect
keeps the stored value, `--readonly=false` clears it. There is no global default and no
runtime switch that turns a config-resolved connection writable (S004).

## How it is enforced

- Postgres runs every statement in `sql.TxOptions{ReadOnly: true}`; the server rejects a write
  with SQLSTATE 25006 (S004). The first draft appended a session GUC and was falsified:
  `SET default_transaction_read_only = off` succeeds in the same session, and `q`/`exec-file`
  send statements in order, so `SET …=off; INSERT …` wrote.
- SQLite opens `file:<path>?mode=ro` and keeps `PRAGMA query_only = ON` as a second barrier
  (S004). `query_only` alone was falsified the same way: `PRAGMA query_only = OFF; INSERT …`
  writes. A read-only connection to a missing path fails at connect instead of creating it.
- ClickHouse sets the handshake setting `readonly=1`. A session at that setting cannot raise
  it: `SET readonly = 0` itself fails with code 164 (S004).

## What the guard cannot see

- Read-only Postgres loses session state — each statement gets a fresh transaction, so
  `SET search_path = …; SELECT …`, temporary tables and `SET TIME ZONE …` do not carry over (S004).
- `mode=ro` is per file: `ATTACH '<other file>'` inside a read-only SQLite connection attaches
  a database that is not protected — but only after `PRAGMA query_only = OFF` in the same run;
  while the second barrier is on, a write into the attached file is refused like any other (S004).
- Refusals are matched by engine signature — SQLSTATE 25006, the word `readonly`, `code: 164` —
  so a changed engine message stops producing jmdb's own
  `connection "…" is read-only by configuration in "…"` line (S004).
- A server-side read-only role is stronger and complements the flag rather than replacing it (S004).

## Related

- [Lint gate](./lint-gate.md)
- [Nix toolchain, package and modules](./nix-toolchain.md)
