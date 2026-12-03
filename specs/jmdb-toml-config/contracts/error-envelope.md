# Contract: store errors and the legacy refusal

**Status**: extends the existing `error:<type>|<message>` envelope; adds no new type
**Owner**: `jmdb/internal/store` (sentinel) + `jmdb/internal/cli/root.go:86-92` (classification)
**Requirement coverage**: FR-009, FR-010, FR-014, FR-020, FR-021

## Envelope (unchanged)

One line on stderr, `error:<type>|<message>`, no trailing content on stdout, exit code from
`lib/errs`.

| Situation | Line | Exit |
| --- | --- | --- |
| New-format store missing, no terminal, not explicit | `error:no_conn|no config at <path>` | 3 |
| New-format store is not valid TOML | `error:no_conn|parse <path>: <parser detail>` | 3 |
| Old-format store present | `error:no_conn|<refusal text>` | 3 |

The parse and refusal lines become `no_conn` because the store layer's error is wrapped by
`dberr.Config` (or, for the refusal, by `classify`). Today a plain `fmt.Errorf` from `load`
classifies as `sql_error`; the wrap is part of this change so the type stays stable.

## Refusal text

Shape, one line, no embedded newline (it is spliced after the `|`):

```text
error:no_conn|previous-format store .jmdb/connections.json; convert it once: re-add each alias with "jmdb connect <url> --as <alias>" (add --readonly to keep a read-only entry), then delete that file
```

Replaced by a short pointer if the line gets unwieldy, but it MUST contain: the old file's
path, the word `connect`, the alias flag `--as`, and the instruction to delete the old file.
It MUST NOT contain a URL, a password, or the contents of any connection.

## Behaviour

| Given | Then |
| --- | --- |
| Old file in a searched location, no new file | refused, exit 3, nothing created |
| Old file and new file in the same directory | new file used, no refusal |
| Old file passed with `--config` / `JMDB_CONFIG` | refused, naming the explicit path |
| Old file in a lower-precedence location while a new file exists higher up | no refusal (the resolved new file wins) |
| Only `version`, `help`, or a command that never touches the store | no refusal |
| Refusal | no file is created, overwritten, renamed or deleted |

## Invariants that must not change

- Exit codes: `no_conn` = 3, `usage` = 5, `not_found` = 4, `sql_error` = 2, `conn_error` = 6.
- stdout stays empty on a refusal.
- The read-only refusal for a protected connection keeps its two-line form.
- `JMDB_URL` still beats the stored `active` alias.
