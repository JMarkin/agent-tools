# SQL input from a file or stdin for every SQL-taking command

**Status**: todo
**Type**: CLI usability / bounded change
**Affected**: `internal/cli/query.go`, `internal/cli/plan.go`, `internal/cli/write.go`,
`internal/cli/root.go` (arg validation), README, `skills/jmdb/SKILL.md`

## Problem

Every SQL-taking command reads SQL from argv only:

- `q <sql>` / `query <sql>` — `internal/cli/query.go:29`
- `explain <sql>` — `internal/cli/plan.go:13`
- `exec <sql>` — `internal/cli/write.go:16` (file case covered separately by `exec-file <path>`)

Two consequences.

1. **Hard size limit.** Linux caps a single argv string at `MAX_ARG_STRLEN` (128 KB). Longer
   SQL fails before `jmdb` even starts: `Argument list too long` (E2BIG). Reproduced while
   explaining a query with a literal array of 40 000 uuids (~1.5 MB). No workaround inside
   `jmdb`, because no command accepts stdin (`jmdb q -` → `syntax error at or near "-"`).
2. **Quoting and escaping.** Multi-line SQL with `'single quoted'` literals, `$1`, `$$` and
   double quotes needs careful shell quoting; a tool that already takes `--format` should not
   make users escape SQL by hand.

## Proposal

One universal input flag, one code path, every SQL-taking command:

```
jmdb q --file query.sql [-f tsv]
jmdb explain --file plan.sql
cat huge.sql | jmdb q --file -
cat big.explain | jmdb explain --file -
jmdb exec --file migrations/001.sql      # replaces exec-file, keep exec-file as alias
```

Rules:

- `--file <path>` reads the whole file; `--file -` reads stdin to EOF.
- Positional SQL and `--file` are mutually exclusive: both given → usage error
  (`usage:cannot combine <sql> with --file`). Neither given → existing
  `MinimumNArgs(1)` behaviour replaced by "need <sql> or --file".
- No SQL splitting for read-only commands: the file text goes to the driver as one string, the
  same thing the current `strings.Join(args, " ")` produces. `exec` keeps `splitSQL` and its
  running total, so `exec --file` == today's `exec-file`.
- `-f` stays `--format` on `q` (documented as `-f json|tsv|csv|jsonl`, wide use). New flag gets
  no short form; do not repurpose `-f`.
- Read error → `dberr.Usage` with the path, as `exec-file` does today
  (`internal/cli/write.go:37`), so exit code and error prefix stay unchanged.
- `exec-file <path>` stays as a thin alias so existing scripts and skill docs keep working;
  mark it deprecated in help text.

## Non-goals

- Query templating, variables or parameter binding from flags.
- Splitting multi-statement input for `q`/`explain` (an `EXPLAIN` of several statements is
  invalid anyway; drivers already reject it).
- Changing `sample`, `count <table> [where]`, `profile`, `schema`, `describe`.

## Implementation sketch

- Shared helper in `internal/cli` (e.g. `sqlSource(cmd, args) (string, error)`): returns
  positional join when no `--file`, reads file/stdin otherwise; binds the flag.
- Register the flag in `newQueryCmd`, `newExplainCmd` (and `exec`/`exec-file` reuse the reader).
- Keep `emit`/`emitLines` untouched — output contract does not change.

## Tests

`internal/cli`: table-driven tests next to the existing command tests.

- `q --file <tmp>` returns same rows as `q "<sql>"`.
- `q --file -` reads stdin.
- `explain --file <tmp>` on a query larger than 128 KB succeeds (regression for E2BIG).
- `<sql>` plus `--file` → usage error, non-zero exit, message pinned.
- No sql and no `--file` → usage error.
- Missing path → `usage:` error naming the path.
- `q --file x.sql -f tsv` still honours the format flag (no short-flag collision).
- `exec --file` applies every statement; `exec-file` alias gives identical output.

## Docs

- README command table: add `--file <path>|-` to `q`, `explain`, `exec`; note `exec-file` is an
  alias.
- `skills/jmdb/SKILL.md`: one line in Quick Start ("long SQL or `EXPLAIN` → `--file -`") plus
  the command table row.

## Acceptance

- `printf 'select 1 as x' | jmdb q --file -` prints `x` / `1`.
- `jmdb explain --file big.sql` works for a 1.5 MB query (today: E2BIG).
- Argv and `--file` cannot be combined; error text and exit code pinned by tests.
- `-f json|tsv|csv|jsonl` behaviour unchanged.
- `exec-file` still works.
