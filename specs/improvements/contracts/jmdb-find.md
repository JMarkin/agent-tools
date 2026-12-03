# Contract: `jmdb find`

Status: NEW command (additive; no existing command changes here).

## Usage

```
jmdb find PATTERN [--tables | --columns] [-f csv|tsv|json|jsonl] [--limit N] [--pretty]
```

- `PATTERN` — one positional argument, required. Case-insensitive literal substring; `%`, `_` and `*` are literal characters, not wildcards.
- `--tables` — return only table/view matches. `--columns` — return only column matches. Neither flag → both. Both together → usage error.
- `-f/--format` — same four formats and the same `csv` default as `q`/`query`.
- `--limit` — maximum result rows, default 20, `0` = unlimited. Reuses the query commands' row budget and truncation note.
- `--pretty` — json/jsonl only, as in the query commands.

## Output

Header row: `kind,schema,object,column,type`.

| column | table/view match | column match |
| --- | --- | --- |
| `kind` | `table` or `view` | `column` |
| `schema` | owning schema, empty when the engine has none | owning schema |
| `object` | object name | owning table or view name |
| `column` | empty | column name |
| `type` | empty | column type |

Matching: object matches compare the pattern with `object`; column matches compare it with `column`. Qualified search (`schema.object`) matches `object` as it is reported, so a dotted pattern does not silently become a schema filter.

Empty result → header row only (json: `[]`), exit 0.

## Exit codes

| situation | code | error tag |
| --- | --- | --- |
| success, including no matches | 0 | — |
| missing `PATTERN`, both restriction flags | usage | `usage` |
| unknown format, `--pretty` with a non-json format | usage | `usage` |
| no active connection | config | `no_conn` |
| connection failure | upstream | `conn_error` |
| catalog query failure | sql | `sql_error` |

## Invariants

- Read-only: the statement set is limited to catalog reads; no data or schema changes.
- Same output columns, same matching semantics, same meaning on sqlite, postgres and clickhouse.
- Result order: tables before columns, then schema, then object, then column — stable for a given catalog.
- No dependency on TTY, locale or elapsed time.
