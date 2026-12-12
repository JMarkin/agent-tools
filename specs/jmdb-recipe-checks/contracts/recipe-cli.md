# Contract: `jmdb recipe` CLI

**Feature**: `specs/jmdb-recipe-checks` | **Date**: 2025-12-04

Agent-facing contract. Changing anything here needs a new spec, per `AGENTS.md`.

## Commands

| Command | Flags | Needs connection | Needs config |
| --- | --- | --- | --- |
| `jmdb recipe list` | `--json`, `--pretty` (JSON only), `--engine NAME` | no | no |
| `jmdb recipe show <name>` | none | no | no |
| `jmdb recipe run <name>` | `-f csv\|tsv\|json\|jsonl` (default `csv`), `--pretty`, `--limit N` (default 20) | yes | yes |

`run` reuses `queryOptions()` and `renderResult()` unchanged, so the format, budget and truncation notes behave exactly as `jmdb q`.

## stdout

**`list` (text)**: one line per recipe, sorted by name, TAB-separated:

```text
<name>\t<engines csv>\t<origin>\t<cost>\t<description>[\toverrides=<origins csv>]
```

```text
pg_seq_scans	postgres	shipped	light	Tables read by sequential scans more than indexes
pg_statements	postgres	shipped	light	Top statements by total execution time	overrides=shipped
```

**`list --json`**: one JSON document, one array, sorted by name:

```json
[
  {
    "name": "pg_statements",
    "engines": ["postgres"],
    "origin": "project",
    "path": ".jmdb/recipes/pg_statements.sql",
    "overrides": ["shipped"],
    "description": "Top statements by total execution time",
    "cost": "light",
    "min_version": 0,
    "requires": ["pg_stat_statements"],
    "source": "dataegret/pg-utils sql/query_stat_time.sql @dc2abfe, MIT",
    "sql": "SELECT ..."
  }
]
```

`--pretty` indents the same document. `sql` is always present so an agent can read a recipe from `list --json` alone.

**`show`**: the header fields one per line, then a blank line, then the body verbatim:

```text
name: pg_strange_fk
engines: postgres
origin: shipped
cost: light
description: Foreign keys whose column types differ from their target column
source: dataegret/pg-utils sql/check_strange_fk.sql @dc2abfe, MIT

SELECT ...
```

**`run`**: rows only, in the chosen format. Nothing else on stdout.

## stderr

| Situation | Line | Exit |
| --- | --- | --- |
| resolved recipe is not shipped | `note:recipe <name> from <path>` — append ` (overrides <origins csv>)` when it shadowed anything | unchanged |
| any load problem | `recipe <path>: <detail>` (one per problem) | see below |
| truncation | existing `note:rows 20+ (limit)` / `note:rows 12/20 (budget)` | unchanged |

## Exit codes

| Code | Name | Cases |
| --- | --- | --- |
| 0 | ok | successful list/show/run, including zero rows returned |
| 2 | usage | bad flag, engine mismatch, version floor unmet, extension missing, `show` with no name, `run` with no name |
| 3 | no_conn | `run` with no active connection (existing behavior) |
| 4 | not_found | unknown recipe name in `show`/`run` |
| 12 | sql_error | the server rejected the recipe SQL: `recipe <name>: <server error>` |
| 13 | conn_error | the connection could not be opened (existing behavior) |
| 1 | config | malformed file, unreadable directory, duplicate name in one directory, body not read-only, body not a single statement, `run` with no config file, `run`/`show` naming a recipe whose own file failed to load |

**Config problems never hide healthy recipes**: `list` and `show` print every healthy recipe to stdout and still exit 1 when any problem was reported. `run` of a healthy recipe exits 0 with rows even when unrelated files are broken — the problems go to stderr, and the run's own exit code describes the run. `run` or `show` of a recipe whose own file is the broken one exits 1 with that file's `recipe <path>: <detail>` on stderr, and names the hint `hint: jmdb recipe list` so the caller can pick a loadable name.

## Invariants

- `list` and `show` never open a database connection and never read a keyring; they also never read `config.toml`, so they work on a machine with no connection configured.
- No recipe name is ever interpreted as a flag: `--` terminates flag parsing, and names are validated against `^[a-z][a-z0-9_]*$` at load so a name can never look like a flag.
- stdout carries data only; every diagnostic goes to stderr, so `--json` output always parses.
- A run prints rows or an error, never both, and never partial rows.
- `run` treats a recipe exactly like `jmdb q` with a known SQL body: same limits, same budget, same read-only policy from the connection.
