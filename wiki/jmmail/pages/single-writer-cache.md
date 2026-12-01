---
title: One writer per cache
type: decision
sources: [S004, S005]
updated: 2026-11-16
---

# One writer per cache

Two `jmmail sync` runs on one account must not interleave writes, and an agent
that hits a busy cache must get an answer it can branch on. SQLite transactions
alone would let the second process block inside the driver with no message, so
the cache file gets its own lock (S004).

## Shape

- Lock file: `<cache>.lock` next to `<account>.db`.
- `flock(LOCK_EX|LOCK_NB)` in a loop with a 100 ms pause (S004).
- The holder writes its pid into the file once it owns the lock.
- Wait budget: `cache_busy_timeout`, default `10s`.
- On timeout: `jmmail: cache busy: pid <pid>`, exit 7.

## Why `flock` and not a row in SQLite

A lock row would need its own write, and the write is exactly what the second
process is waiting for. `flock` is released by the kernel when the holder dies,
so a crashed sync never leaves a stale lock; an SQLite row would need a
liveness check and a takeover rule.

## Two mechanisms, two jobs

`flock` decides *who* writes; WAL decides whether readers must wait, and they do
not. The write handle is opened only after the lock is held, in WAL mode with
the configured busy timeout, and every reader uses a separate `mode=ro` handle
(S005). Dropping the lock would trade a deterministic busy error for lock-wait
inside SQLite and lose the holder pid (S005).

Readers take no lock, so `list` and `read` answer while a sync runs — measured,
see [SQLite WAL and read-only DSN](./sqlite-wal-and-dsn.md).

The rebuild of a stale cache also happens here, under the lock, and only after
its version probe returned (S005).

## Consequence

Every write path goes through `Cache.WithLock`, and a command that only reads
never takes it. That keeps `list` and `read` fast on a warm cache while a long
sync runs, which is the common case for an agent polling its mailbox.

## Related

- [Cache read and write handles](./cache-handles.md)
- [SQLite WAL and read-only DSN](./sqlite-wal-and-dsn.md)
- [Sync marker](./sync-marker.md)
