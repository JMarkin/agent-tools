---
title: SQLite WAL and read-only DSN
type: reference
sources: [S005]
updated: 2026-11-16
---

# SQLite WAL and read-only DSN

Measured on `modernc.org/sqlite` v1.61.1, Go 1.26, macOS, one temp file, two
handles, no live mail account (S005). These facts decide whether a reader can
answer while a writer holds its transaction.

## Journal mode decides reader availability

| Journal mode | Writer state | Reader result |
|---|---|---|
| WAL | write transaction open, uncommitted | `count(*)` returned instantly, no busy |
| rollback (`delete`) | `BEGIN EXCLUSIVE` held | `database is locked (5) (SQLITE_BUSY)` after the full busy timeout |

WAL is the requirement. A busy timeout alone only postpones the error: it cannot
free a read blocked by a long write transaction (S005).

## DSN facts

- URI parameters apply only when the DSN starts with `file:`; the driver
  otherwise ignores them and opens with `SQLITE_OPEN_READWRITE|CREATE` (S005).
- `mode=ro` and `immutable` are SQLite URI parameters. `_busy_timeout`,
  `_journal_mode`, `_query_only` and `_synchronous` are driver keys (S005).
- The driver applies busy timeout first, then `_pragma` values, then the rest,
  with `_query_only` last, so `_journal_mode=WAL` reaches a database still in
  `delete` mode (S005).
- `mode=ro` handle, write attempt: `attempt to write a readonly database (8)`
  (`SQLITE_READONLY`) — a hard guarantee, not a convention (S005).
- `mode=ro` on a missing file: `unable to open database file (14)`
  (`SQLITE_CANTOPEN`), so "never synced" must be detected before opening (S005).
- A `mode=ro` reader on a WAL database with no `-wal`/`-shm` recreates those
  side files, so the cache directory must stay writable; a read-only home is a
  documented edge case (S005).
- Write side: `_journal_mode=WAL&_synchronous=NORMAL`. `NORMAL` survives
  application crashes, and a rebuildable cache tolerates losing one transaction
  (S005).

## Pitfalls

- Concatenating a path into a `file:` DSN rewrites paths containing `%`, `?` or
  `#`. Escape them (`%25`, `%3F`, `%23`) or the extra text becomes URI
  parameters (S005).
- Mapping every probe failure to "busy" hides real corruption: `file is not a
  database (26)` then looks like contention and blocks self-healing. Map only
  `SQLITE_BUSY`/`SQLITE_LOCKED` to busy (S005).
- `immutable=1` skips locking but returns stale or corrupt data once the writer
  changes pages — unusable next to a live writer (S005).

## Related

- [Cache read and write handles](./cache-handles.md)
- [One writer per cache](./single-writer-cache.md)
