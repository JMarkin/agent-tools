# Contract: CLI surface

**Feature**: `specs/tool-config-auth/spec.md` | **Date**: 2026-02-14

Applies identically to `jmdb`, `jget`, `jmmail`, `jconf`. `<tool config.Tool>` supplies the directory, file name and environment variable. Exit codes come from each tool's existing error package (`lib/errs`, `dberr`, per-tool `errs`), never a new numbering.

## Shared flags

| Flag | Applies to | Meaning |
|---|---|---|
| `--global` | `config`, `config show`, `config path`, `config set`, `config unset`, `config init`, `config edit` | Force the user-level config path |
| `--local` | same list | Force `./<tool.Project>/<tool.File>` |
| `--config <path>` | existing flag, unchanged | Explicit file; conflicts with either scope flag |

## `config` (default action) and `config show`

Payload on stdout:

```text
path = /home/user/.config/jconf/config.toml
default = "work" # file
targets.work.timeout = "30s" # default
targets.work.token = <masked> # file
```

- `path = <path>` is always the first line.
- Then flattened keys, sorted lexicographically, `key = value # origin` with origins `file`, `default`, `env`, `flag`.
- Masked values print `<masked>`; no prefix or suffix of the value is kept.
- Unknown keys stay visible with masked `(<masked, unknown key>)` when the key name matches the conservative secret pattern.
- Exit 0 even when the file is missing: defaults are the payload. Exit non-zero only when the file exists and cannot be read or parsed.

## `config path`

Prints the path and a newline, nothing else. Exit 0. Never creates anything.

## `config set <key>=<value> [...]`

- No payload. No notice on success.
- Accepts one or more assignments; the whole batch applies or none does. A batch containing a credential that cannot be written is refused as a whole, with the environment-variable hint and the offending key named; the user reruns without it.
- Rejects an empty key, a malformed key, traversal through a scalar and an out-of-range array index with the tool's usage exit code.
- Refuses a credential for a destination that git would publish, with the environment-variable hint.
- Managed (read-only) destination: configuration exit code, message names the managed path and advises `--config` or `--local`.
- Unparsable existing file: configuration exit code, file untouched.

## `config unset <key>`

- No payload. Absent key: notice on stderr, exit 0, file untouched.
- Removing a key never removes its parent table.

## `config init`

- Interactive. Requires a controlling terminal (`lib/config.OpenConsole`); without one: the tool's existing configuration exit code and today's "no config at <path>" style diagnostic.
- Prompts and notices on stderr; no payload on stdout.
- Refuses to overwrite an existing file, naming the path it kept.
- Cancellation: exit with `libconfig.ErrCancelled` semantics, nothing created.

## `config edit`

- Opens `$VISUAL`, else `$EDITOR`, split on whitespace, no shell.
- No editor or no terminal: usage exit code, nothing touched.
- Validates the file after the editor exits; a parse error is a configuration exit code and the file stays as the editor left it.
- No payload.

## `auth status`

Payload on stdout, one block per configured credential:

```text
credential: targets.work.token (required)
  rbw: jconf/work - locked
  security: jconf/work - unavailable
  env: JCONF_WORK_TOKEN - selected
  file: targets.work.token - not tried
```

- Source names are the exact lookup names (`rbw`/`security` service and account, the environment variable, the dotted config key).
- Statuses: `selected`, `unavailable`, `locked`, `not applicable (untrusted config)`, `not tried`. `locked` means the backend exists but refuses until it is unlocked; the command never unlocks it.
- A credential value never appears, in any truncation, prefix or hash.
- `required` follows spec FR-018: the active `jmdb` connection whose URL carries no password, the default `jconf` target token, the `jmmail` account password. Everything else prints as `optional`.
- Exit 0 when every required credential has a `selected` source, and also when nothing is required or nothing is configured. Non-zero (the tool's configuration code) only when a required credential has no source.
- A command line credential (jconf `--token`) is not a status source: the command cannot observe another invocation's flags.

- `auth status` is read-only: it never unlocks, so a locked backend is reported as `locked` and the next source is tried without it.
- The tools never unlock a keyring at all, in any command. The diagnostic names the manual fix (`rbw unlock` in the user's own terminal) and the run continues on the environment or the file.

## Missing configuration

An ordinary command that needs a config and finds none keeps its current diagnostic and adds one hint line naming `<tool> config init`. It never prompts and never creates a file, regardless of whether a terminal is available.

## Invariants

- Payload on stdout only; prompts, warnings and diagnostics on stderr.
- No output depends on TTY detection, except the two interactive commands (`config init`, `config edit`), which check for a terminal instead of guessing.
- Existing command names, flags, environment variables and output formats are untouched, apart from the packaged-config removal in `spec.md` FR-024 and the implicit-setup removal in FR-015.
