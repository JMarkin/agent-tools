# Contract: `jmdb exec` input sources

Status: CHANGED (additive flag; one usage-error text changes).

## Usage

```
jmdb exec <sql>                     # unchanged: one unsplit statement
jmdb exec --file PATH               # new: every statement in the file, in order
jmdb exec --file -                  # new: same, reading stdin
```

Unchanged: `jmdb exec-file <path>` keeps its current behaviour, flags and output.

## Rules

- Inline arguments stay **one** statement — they are joined with spaces and never split. Unchanged behaviour.
- `--file` resolves through the same helper the query commands use: `-` reads stdin, the text is split by the existing splitter (literals and comments respected).
- Inline SQL plus `--file` → usage error `--file and SQL arguments are exclusive`.
- Neither inline SQL nor `--file` → usage error `requires SQL or --file`.
- Empty or comment-only input via `--file` → usage error `empty SQL input`, no statement executed.
- Statements run in order; the first failure stops the run and is reported as-is.

## Output

`affected:N` — one line, the sum of affected rows across all statements. Identical to `exec-file` today, identical to inline `exec` for a single statement. Nothing is printed on failure.

## Exit codes

| situation | code | error tag |
| --- | --- | --- |
| success | 0 | — |
| both input sources, no input, empty input, unreadable file, bad flag | usage | `usage` |
| statement rejected by the database | sql | `sql_error` |
| no active connection / connection failure | config / upstream | `no_conn` / `conn_error` |

## Safety

- Error messages never echo the statement body (statements can carry credentials).
- Empty and conflicting input paths execute nothing, so no write can occur.
- A read-only connection, once that feature exists, refuses `--file` statements exactly as it refuses inline ones — no separate rule here.
