# Contract: store errors and the legacy refusal

**Status**: extends the existing `error:<type>|<message>` envelope; adds no new type
**Owner**: `jmdb/internal/store` (sentinel) + `jmdb/internal/cli/root.go:86-92` (classification)
**Requirement coverage**: FR-009, FR-010, FR-014, FR-018, FR-019, FR-021

## Envelope (unchanged)

One line on stderr, `error:<type>|<message>`, no trailing content on stdout, exit code from
`lib/errs` (`OK` 0, `Usage` 2, `Config` 3, `NotFound` 4, `SQL` 12, `Upstream` 13).

| Situation | Line | Exit |
| --- | --- | --- |
| New-format store missing, no terminal, not explicit | `error:no_conn|no config at <path>` | 3 |
| New-format store is not valid TOML | `error:sql_error|parse <path>: <parser detail>` | 12 |
| Old-format store present | `error:no_conn|<refusal text>` | 3 |

The parse line keeps its current classification: `store.load` returns a plain `fmt.Errorf`,
`dberr.classifyType` finds no known needle and falls back to `sql_error`. FR-014 forbids
changing that, so it is restated here rather than "fixed". The refusal line is new and becomes
`no_conn` via `classify` — the same type `dberr.Config` already uses for a missing or
unreadable store.

## Refusal text

Shape, one line, no embedded newline (it is spliced after the `|`):

```text
error:no_conn|previous-format store .jmdb/connections.json; move it aside, then re-add each alias with "jmdb connect <url> --as <alias>" (add --readonly to keep a read-only entry), then delete it
```

Replaced by a shorter line if it gets unwieldy, but it MUST contain: the old file's path, the
word `connect`, the alias flag `--as`, the instruction to move the file aside (first), and the
instruction to delete it (last). It MUST NOT contain a URL, a password, or the contents of any
connection.

Moving aside first is not cosmetic: the refusal blocks every store access, so `jmdb connect`
cannot succeed while the old file still sits at a searched location.

## Behaviour

| Given | Then |
| --- | --- |
| Old file in a searched location, no new file | refused, exit 3, nothing created |
| Old file and new file in the same directory | new file used, no refusal |
| Old file and new file both present (any precedence) | new file used, no refusal |
| Old file lower precedence than the resolved new file | no refusal |
| Old file passed with `--config` / `JMDB_CONFIG` | refused, naming the explicit path |
| Explicit path with any other name, file exists | read as the store, never refused |
| Explicit path missing | `no config at <path>`, exit 3, unchanged |
| Only `version`, `help`, or a command that never touches the store | no refusal |
| Refusal | no file is created, overwritten, renamed or deleted |
| `__complete` with an old store present | completion offers nothing (existing behaviour of `completeUse`, which ignores store errors) |

## Invariants that must not change

- Exit codes: `no_conn` = 3, `usage` = 2, `not_found` = 4, `sql_error` = 12, `conn_error` = 13.
- stdout stays empty on a refusal.
- The read-only refusal for a protected connection keeps its two-line form.
- `JMDB_URL` still beats the stored `active` alias.
