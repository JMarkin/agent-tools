---
title: exec and its input sources
type: component
sources: [S004]
updated: 2026-12-03
---

# exec and its input sources

`jmdb exec` takes SQL inline, from `--file PATH`, or from stdin as `--file -`
(S004). The input plumbing already existed for the read commands; the write path
was simply never wired to it (S004 — research R2, commit `b6784f3`).

## Resolution order

`sqlSource` decides before any driver work (S004 —
`jmdb/internal/cli/source.go:13-33`):

| input | result |
|---|---|
| no argument, no `--file` | `error:usage\|requires SQL or --file`, exit 2 |
| inline argument | one statement, joined with spaces, **never split** |
| `--file` plus arguments | `error:usage\|--file and SQL arguments are exclusive`, exit 2 |
| `--file PATH` / `--file -` | file or stdin read whole, then `splitSQL` |
| whitespace- or comment-only input | `error:usage\|empty SQL input`, exit 2 |

(S004)

No statement runs on a refusal: every usage path returns before the driver opens
(S004 — `cli/write.go:14-36`). `cli_test.go:603-756` proves it by querying after
the refusal and finding no row.

## Running

`execStatements` runs the statements in order, stops at the first failure, sums
the affected rows and prints one `affected:N` line (S004 — `cli/write.go:40-50`).
The failure is reported untouched — a statement body can carry credentials, so
none is echoed — the run exits 12 and prints no summary (S004).

Inline `exec` keeps its old behaviour exactly: arguments are joined and not
split, so a two-statement inline call still reports the last statement's count
(S004 — `cli/write_internal_test.go:76`). `exec-file` is untouched (S004).

## Invariants

- `--file` output equals `exec-file` for the same file, and `--file -` equals the
  file form (S004 — `cli/cli_test.go:698-732`).
- A 5,000-line piped statement runs with no temporary file created by the tool
  (S004 — `cli/write_internal_test.go:158`).
- Read-only connections: this batch adds no refusal for `--file`; the new path
  inherits whatever the tool does for inline statements, because the
  per-connection work lives in `specs/jmdb-readonly-provider/` (S004 —
  `specs/improvements/contracts/jmdb-exec.md`).

## Known limit

`splitSQL` splits on `;` outside `'...'` literals and `--` / `/* */` comments
only: double-quoted identifiers and PostgreSQL `$tag$` bodies are not quoted
regions, so a `;` inside them splits the script. It is recorded as a `shortcut:`
comment on the function and fixed only by a dialect-aware splitter (S004 —
`cli/write.go:76-81`, `specs/improvements/tasks.md` follow-ups).

## Related

- [The find command and its catalog contract](./find-command.md)
- [One place decides the driver and the pool](./driver-and-pool.md)
