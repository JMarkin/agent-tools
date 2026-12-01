---
title: Cache read and write handles
type: decision
sources: [S005]
updated: 2026-11-16
---

# Cache read and write handles

One connection served every command: opened read-write, it ran the schema DDL
and stamped `meta.schema_version` at each start, with no busy timeout and a
rollback journal. A sync holding its write transaction made every concurrent
`jmmail read` fail with `SQLITE_BUSY`, and the version probe could delete the
cache it could not read (S005).

## Shape

Two handles, two jobs (S005):

| Handle | Opened | Can write |
|---|---|---|
| `cache.Open` | every command, `file:…?mode=ro&_busy_timeout=…` | never — driver returns `SQLITE_READONLY` |
| `cache.OpenWriter` | sync and `Cache.WithWrite`, only after `flock` | yes, WAL journal |

- `cache.Open` runs no DDL, writes no `meta`, creates no file. A missing cache
  returns the existing "cache not synced" outcome, exit 5 (S005).
- `cache.OpenWriter` takes the exclusive lock, opens the write handle, applies
  the schema and stamps the version once per session (S005).
- Write methods live on `*cache.Writer` — `UpsertMessage`, `DeleteMessage`,
  `SetBody`, `SetMIME`, `PutAttachment`, `SavePayload`, `SaveFolder`,
  `DropFolder`, `SetMeta`, `Stamp` — so the read handle physically cannot write
  (S005).

## Best-effort write from a read command

`read` and `attachment` print the answer first, then call
`Cache.WithWrite(ctx, timeout, fn)` for the fetched body, MIME or payload. A busy
cache yields one `note:` line; stdout and exit code stay those of a successful
read (S005).

That write session opens with rebuild disabled: it fails with
`cache schema changed: run jmmail sync` instead of dropping a database another
command is reading (S005).

## Rebuild only after a definite probe

Deleting the database, `-wal` and `-shm` happens on the write path, under the
lock, and only when the version probe completed and read a different version.
A busy probe aborts with the busy error and deletes nothing (S005).

Probe failures name the real cause: `SQLITE_BUSY` or `SQLITE_LOCKED` after the
timeout stays "cache busy", anything else becomes `cache unreadable: <path>`, so
a damaged file (`file is not a database (26)`) is not reported as contention
(S005). Auto-sync reports `skipped: cache busy` instead of losing the cached
answer (S005).

## Rejected alternatives

- Read-write handle plus `_query_only=1`: creates a missing file, and any later
  statement can switch the pragma off (S005).
- Copying the cache before reading: correct but expensive and racy (S005).
- Keeping rebuild in the read path: a reader would still delete data it cannot
  write (S005).
- A separate `cache_read_timeout` key: one new knob for an event that should not
  happen; `cache_busy_timeout` covers both sides (S005).

## Related

- [One writer per cache](./single-writer-cache.md)
- [SQLite WAL and read-only DSN](./sqlite-wal-and-dsn.md)
- [Sync marker](./sync-marker.md)
- [Read-only by construction](./read-only-guard.md)
