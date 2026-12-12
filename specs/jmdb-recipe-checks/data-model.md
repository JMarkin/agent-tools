# Data Model: jmdb SQL Recipes

**Feature**: `specs/jmdb-recipe-checks` | **Date**: 2025-12-04

All types live in `jmdb/internal/cli` (package `cli`), unexported on purpose: the recipe subsystem is CLI-internal, and `lib/` must not learn about recipes.

## Recipe

```go
type recipe struct {
	Name        string   // header name, equals file stem
	Engines     []string // "postgres" | "sqlite" | "clickhouse"
	Description string   // one line, no trailing period
	MinVersion  int      // 0 = no floor; server_version_num encoding (120000 = 12.0)
	Requires    []string // extension names; only valid when Engines == ["postgres"]
	Cost        string   // "light" | "medium" | "heavy", default "light"
	Source      string   // provenance line, e.g. "dataegret/pg-utils sql/x.sql @<sha>, MIT"
	Tags        []string // free-form, not used for behaviour in v1
	SQL         string   // body after the header block, trailing ';' kept
	Origin      origin   // shipped | user | project
	Path        string   // file path for user/project; empty for shipped
	Overrides   []origin // sources this entry shadowed, in ascending precedence order
}
```

**Invariants**

- `Name` is unique inside the resolved catalog; `Origin` is the highest-precedence source that defined it.
- `Overrides` lists the sources that lost, so `list` can mark substitution without rescanning.
- `SQL` contains exactly one statement and passes `checkBody`.
- `MinVersion` and `Requires` are non-zero only when `Engines` is exactly `["postgres"]`.
- `Cost` is one of three values; anything else is a load problem, not a runtime surprise.

## Origin

```go
type origin uint8
const (
	originShipped origin = iota // embedded in the binary
	originUser                  // <user config dir>/recipes/<name>.sql
	originProject               // ./.jmdb/recipes/<name>.sql
)
```

Ordering *is* precedence: a higher value replaces a lower one during merge. `String()` renders `shipped`, `user`, `project` for output and JSON.

## Problem

```go
type problem struct {
	Path   string // file path, or directory path for a directory-level failure
	Detail string // "line 4: unknown key \"min-version\" (want …)"
}
```

A problem never aborts loading. One bad file removes only that file from the catalog; commands print every problem to stderr. `list` and `show` still print the healthy recipes and exit with the config code; `run` exits 0 with rows for a healthy recipe regardless of unrelated problems, and exits with the config code only when the recipe it was asked for is the one that failed to load.

## Catalog

```go
type catalog struct {
	Recipes  map[string]recipe // keyed by name, resolved across all three sources
	Problems []problem         // sorted by path
}
```

**Resolution order**: `embeddedCatalog()` → `loadDir(userDir, originUser)` → `loadDir(projectDir, originProject)`. Every step may append problems and never returns an error itself; only `//go:embed` failure is fatal (a build problem, not a user one).

**Duplicate inside one directory**: both files are dropped, one problem names both paths. Two different directories never collide — precedence resolves them.

**Determinism**: `list` output is sorted by name; `Problems` sorted by path. Directory reads use `os.ReadDir` (already sorted).

## Refusal

A refusal is not a type; it is an error raised by `preflight` and rendered by the existing `dberr` table.

| Check | When | Message shape | Exit |
| --- | --- | --- | --- |
| Engine mismatch | before connecting | `recipe <name> needs engines postgres, active connection is sqlite` | 2 |
| Version floor | after connect, before SQL | `recipe <name> needs PostgreSQL 12 or newer, server is 11.9` | 2 |
| Extension missing | after connect, before SQL | `recipe <name> requires extension pgstattuple (not installed); CREATE EXTENSION pgstattuple;` | 2 |
| Unknown name | before connecting | `unknown recipe <name>\nhint: jmdb recipe list` | 4 |
| Requested recipe unloadable | at load | `recipe <path>: <detail>` + `hint: jmdb recipe list` | 1 |
| Bad file | at load | `recipe <path>: <detail>` | config |
| Server rejected SQL | after execution | `recipe <name>: <server error>` | 12 |

## Load pipeline

```text
embed recipes/*.sql ─┐
<userdir>/recipes ───┼→ loadDir(origin) → parseRecipe → parseHeader → checkBody
./.jmdb/recipes ─────┘        │                    │
                              │ problem            │ recipe
                              └──→ catalog.Problems └──→ catalog.Recipes[name] = recipe (with Overrides)
```

`parseRecipe` runs header validation first and body validation second, so a file with both faults reports the header fault (the cheaper fix). Body validation is skipped entirely when the header fails: the file is unusable either way, and the header message is the specific one.

## Run pipeline

```text
name → catalog.Recipes[name] → engine gate (driver.Detect on the active URL)
     → openActive(info) → version probe (SHOW server_version_num)
     → extension probe (SELECT extname FROM pg_extension) → d.Query(recipe.SQL)
     → renderResult(opts) → exit 0
```

Any step before `d.Query` leaves the database untouched; any error after it is a `sql_error` carrying the recipe name and no rows.
