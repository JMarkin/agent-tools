# Data Model: jmdb Connection Store

**Feature**: `specs/jmdb-toml-config/spec.md`
**Format contract**: `contracts/config-schema.md`

## Entities

### Connection

One saved database address, keyed by alias.

| Field | Type | Required | Notes |
| --- | --- | --- | --- |
| alias | string (the table name) | yes | What `jmdb use`, `jmdb status` and `JMDB_<ALIAS>_PASSWORD` use. Stored as `[connections.<alias>]`; a dot or other non-bare character is quoted by the encoder. |
| `url` | string | yes | Connection URL. May carry a password; a URL password wins over env and keychain. |
| `driver` | string | no (defaults to empty) | Informational only: engine detection uses the URL (`driver.Detect`). Empty on a hand-written entry is normal. |
| `readonly` | bool | no | Absent means writable. `true` makes every statement run under the engine's own read-only guard. |

Identity: the alias. Writing an existing alias replaces its `url`, `driver` and `readonly` in
place and makes it active.

### Store (the file)

The whole document.

| Field | Type | Required | Notes |
| --- | --- | --- | --- |
| `active` | string | no | Alias activated on start. Absent → no active connection. An alias that does not exist is treated as no active connection, not an error. |
| `connections` | table of connections | no | Missing or empty → zero connections, never a parse failure. |

Go types today (`jmdb/internal/store/store.go`): `Conn{URL, Driver string; ReadOnly bool}`,
`contents{Connections map[string]Conn; Active *string}`. The structs keep their shape; only
the tags change from `json:` to `toml:` (`readonly,omitempty` keeps the flag out of a writable
entry).

## Validation and behaviour rules

| Rule | Source |
| --- | --- |
| Empty file (zero bytes) is a store with zero connections, not a parse error | FR-011 |
| Non-TOML content (including JSON at the new path) is a parse error naming the file; the file is not modified | FR-010 |
| Unknown keys are tolerated | FR-013 |
| Comments and blank lines are allowed on read; a write normalises the file and drops them | FR-005, research D8 |
| `readonly` absent = writable; hand-editing can set or clear it | FR-004 |
| File is written `0600` inside a `0750` directory; `CreateNew` stays atomic through the shared writer, the incremental save path keeps its current plain write | FR-012 |
| A project-directory store is listed in `<project>/.jmdb/.gitignore` (new name and temp names), even when the ignore file still lists the old name | FR-020 |
| A URL whose password a commit would publish is stored without the password, with the existing hint | FR-012, `lib/config.SecretAllowed` |
| The store in `./.jmdb/` is untrusted: no env or keychain password | FR-008 |

## State transitions

```text
(no file) --connect--> file with one connection, active = alias
file --connect--> connection added or replaced, active = alias
file --use <alias>--> active = alias (unknown alias: unchanged, exit 4, error:not_found)
file --connect --readonly--> readonly = true ; --readonly=false --> key removed
old-name file only --any store access--> REFUSED (error:no_conn, exit 3), nothing written
old-name file --convert manually--> new-name file ; old file deleted by the operator
both files present --any store access--> new-name file used, old file ignored, no error
```

## Resolution order (unchanged)

1. `--config <path>`
2. `JMDB_CONFIG=<path>`
3. `./.jmdb/config.toml` (untrusted)
4. `$XDG_CONFIG_HOME/jmdb/config.toml`
5. `~/.config/jmdb/config.toml`
6. `~/.jmdb/config.toml` (legacy)

An explicit path (1, 2) never falls through. Only 1, 2, 4, 5 and 6 may receive an env or
keychain password.
