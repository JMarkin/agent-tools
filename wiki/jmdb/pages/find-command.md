---
title: The find command and its catalog contract
type: component
sources: [S004]
updated: 2026-12-03
---

# The find command and its catalog contract

`jmdb find PATTERN` answers "which schema, table or column holds this name"
without dumping the schema (S004). It exists because `schema` with no argument
lists every table's full column list, and `Tables()` + `Columns()` cannot name a
view or a schema and costs one round trip per table (S004 — research R1).

## Contract

- Header, every engine and format: `kind,schema,object,column,type`, `kind` one
  of `table`, `view`, `column` (S004 — `jmdb/internal/cli/find.go:11`).
- `--tables` and `--columns` are mutually exclusive (exit 2 otherwise);
  `-f/--format` defaults to `csv` (csv, tsv, json, jsonl); `--limit` defaults to
  20; `--pretty` indents json/jsonl (S004 — `find.go:24-58`).
- A table or view match is emitted once, with empty `column` and `type`; a column
  match carries its owning object and the engine's type string (S004 —
  `find.go:77-101`).
- Order: tables and views before columns, then schema, object, column (S004 —
  `find.go:108-131`). `TestFindOrder` pins it.
- No match is an empty result with exit 0; `-f json` prints `[]` (S004).
- Rendering goes through `format.Rows`, so `find` inherits the query commands'
  limit, byte budget and truncation note instead of a fifth output shape (S004).

## Matching

Case-insensitive literal substring, evaluated in Go over one catalog read, once
for every engine: `%`, `_` and `*` stay literal, where SQL `LIKE` would read them
as wildcards with per-dialect escaping (S004 — `find.go:73-75`).

## Catalog contract

One driver method, `Catalog() ([]Object, error)`, on the `Driver` interface;
`Object{Schema, Object, Kind, Column, Type}` is one row per column and `Kind`
comes from the catalog, never from the name (S004 —
`jmdb/internal/driver/driver.go:44-61`). Every engine maps its query onto the
same five columns through one helper (S004 — `driver/helpers.go:105-121`):

| engine | query | notes |
|---|---|---|
| sqlite | `sqlite_master` joined to `pragma_table_info()` | empty schema literal, `sqlite_%` excluded (S004 — `driver/sqlite.go:76-90`) |
| postgres | `information_schema.tables` LEFT JOIN `information_schema.columns` | class from `table_type`; joining from the tables side keeps a column-less table (S004 — `driver/postgres.go:48-60`, `3373e76`) |
| clickhouse | `system.columns` joined to `system.tables` | class from `engine` (`View`, `MaterializedView`), system databases excluded (S004 — `driver/clickhouse.go:34-40`) |

No persistence and no cache: every call reads the live catalog (S004).

## Read-only

`find` accepts no SQL, so it cannot write, and `TestFindIsReadOnly` asserts the
sqlite file is byte-identical after a search (S004 — `cli/find_test.go:233`).

## Known limits

- Parity across live engines is not proven by the default suite: the postgres and
  clickhouse catalog tests are gated on `JMDB_TEST_PG_URL` / `JMDB_TEST_CH_URL`
  (S004 — `driver/catalog_test.go:116,185`).
- Engine permissions can hide objects from the single catalog query; the driver
  method is the seam that absorbs a per-engine correction (S004 — research R1).
- A `--limit`-cut answer reports the truncation through the shared format path,
  not with a total count (S004 — `cli/find_test.go:131`).

## Related

- [exec and its input sources](./exec-input-sources.md)
- [One place decides the driver and the pool](./driver-and-pool.md)
