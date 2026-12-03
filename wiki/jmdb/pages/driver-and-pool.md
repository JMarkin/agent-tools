---
title: One place decides the driver and the pool
type: decision
sources: [S004]
updated: 2026-12-03
---

# One place decides the driver and the pool

Pool sizing existed twice, byte-identical, in `postgres.go` and `clickhouse.go`,
and the CLI repeated the connect/close/error-classification steps, so the next
behaviour fix would land in one copy only (S004 — research R5, commit `37a9294`).

## Pool

- `poolLimiter` is a private per-driver hook; `OpenWithLimit` calls it and nothing
  else does (S004 — `jmdb/internal/driver/driver.go:98-101,140`).
- `capPool(db, maxConns)` sets max open and max idle connections;
  `maxConns < 1` keeps the `database/sql` defaults and a driver without a pool
  does not panic (S004 — `driver/driver.go:103-110`).
- Postgres and ClickHouse `limitPool` are now one-line calls to `capPool` (S004 —
  `driver/postgres.go:115`, `driver/clickhouse.go:144`).
- SQLite keeps its own rule on purpose: one connection whatever `maxConns` says,
  because SQLite serializes writers (S004 — `driver/sqlite.go:57-65`).

## Active driver

`openActiveDriver(cmd, open, fn)` holds the single path: resolve the active
connection, `dberr.NoConn()` when there is none, `dberr.Conn` on open failure and
on close failure (S004 — `jmdb/internal/cli/root.go:118-138`). `activeDriver` and
`activeDriverLimited` are one-line callers; the second passes
`driver.OpenWithLimit`, which keeps SQLite at one connection (S004 —
`cli/root.go:140-149`).

Two divergences stay and now carry a comment saying why: `openSaved` never falls
back to another alias, and completion never prompts or bootstraps (S004 —
`cli/analytics.go:365`, `cli/complete.go:73`).

## Engine detection

`Detect` maps a URL to a driver name and returns `""` for schemes the tool cannot
serve (mysql, mariadb, mssql, sqlserver, duckdb) instead of guessing; `Open`
renders `unsupported database url: %q` with the DSN redacted (S004 —
`driver/driver.go:81-93`). The refactor changed neither (S004).

## Why the tests came first

`limitpool_test.go` asserts the resolved driver name for every URL shape, the pool
value per engine, the `maxConns < 1` default, the pool-less driver and the
unsupported-URL error text; it ran green against the pre-refactor code, which is
what makes "identical behaviour" checkable instead of claimed (S004 — commit
`8667416`; tests `TestEngineResolution`, `TestLimitPoolCaps`,
`TestLimitPoolWithoutPool`, `TestOpenUnsupportedURLText`).

## Rejected

Putting `limitPool` on the `Driver` interface: the interface is about SQL and
metadata, pool sizing is an `*sql.DB` concern, and one engine must stay special
(S004 — research R5). Refactoring the CLI's connection resolution in the same
change was rejected too — it would mix a behaviour risk into a no-behaviour-change
task (S004).

## Related

- [The find command and its catalog contract](./find-command.md) — `Catalog()` is
  the other new method on the same interface
- [Secret scrubbing stays local](./scrubbing-stays-local.md) — driver error text
  is not scrubbed, and that follow-up lives in the same package
