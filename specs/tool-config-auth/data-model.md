# Data Model: shared `config` and `auth status` commands

**Feature**: `specs/tool-config-auth/spec.md` | **Date**: 2026-02-14

Everything here is in-memory, plus the config document on disk. No database, no migration.

## Location

Where a tool reads or writes its config.

| Field | Type | Meaning |
|---|---|---|
| `Path` | string | Absolute file path |
| `Explicit` | bool | Named by `--config` or the tool's config env variable: never prompt, never create implicitly |
| `Missing` | bool | No candidate exists on disk |
| `Trusted` | bool | Environment, keyring and keychain credentials may be attached |

Rules: `Trusted` is false for a config found in the project directory, because a cloned repository would otherwise receive the user's credentials. An explicit or environment-chosen missing path never triggers implicit setup.

## Scope

The destination choice of a `config` write.

| Value | Destination |
|---|---|
| `default` | Whatever the tool would read: explicit, environment, project, XDG, home, legacy, in that order |
| `global` | User-level config directory (`$XDG_CONFIG_HOME/<tool>/<file>`, else `~/.config/<tool>/<file>`) |
| `local` | `./<tool.Project>/<tool.File>` |

Conflicts: `global`+`local`, and either scope flag with an explicit path or config environment variable ⇒ usage error before any filesystem change.

## Setting entry

One flattened key of the effective configuration.

| Field | Type | Meaning |
|---|---|---|
| `Key` | string | Dotted path; array elements use `[n]`, for example `code_hosts[0].token` |
| `Value` | any | Effective value: from the file, from an environment or flag override, or the tool's default |
| `Origin` | enum | `file`, `default`, `env`, `flag` |
| `Secret` | bool | Mask before printing; set by the tool's predicate, a conservative name pattern, or userinfo in a URL value |

Ordering: lexicographic by `Key`, so output is stable.

## Document

The config file as data, not as a struct: a tree of tables, arrays of tables and scalars.

Rules:

- Unknown keys are data, not errors: a write keeps them unchanged.
- A dotted assignment creates missing intermediate tables, never replaces a sibling table.
- Traversal through a scalar is an error, and so is an out-of-range array index; array elements are never created implicitly.
- A batch either applies completely or not at all.
- Serialization order and comments are not preserved; the editor path is the way to keep them.

## Credential

One secret the tool may need, described without its value.

| Field | Type | Meaning |
|---|---|---|
| `Name` | string | Configured identity, for example `accounts.work.password` or `targets.work.token` |
| `EnvName` | string | Exact environment variable that would answer |
| `Service` | string | Keyring/keychain service, for example `jmmail`, `jmdb`, `jconf` |
| `Account` | string | Keyring account: the e-mail, alias or target name |
| `ConfigKey` | string | Dotted key whose value is the last resort |
| `ConfigValue` | string | Present but never printed: used only to answer "does a value exist" |
| `Trusted` | bool | False ⇒ environment and keyring are reported `not applicable (untrusted config)` |
| `Required` | bool | True for the credentials spec FR-018 defines as required; drives the exit code, never the masking |

## Source and source status

| Source | Lookup | Note |
|---|---|---|
| `rbw` | `rbw get <service> <account>` | Bounded to 2 s, own process group, no stdin; a failed read is classified with `rbw unlocked` (locked vs unavailable); the tools never unlock |
| `security` | macOS keychain | Same bound and rule, no unlock step |
| `env` | `os.Getenv(<EnvName>)` | Skipped when the config is untrusted |
| `file` | config value | Always eligible |

A command-line credential (for example jconf's `--token`) is an explicit override that resolves before this chain; it is not a status source, because the status command cannot observe another invocation's flags. `config show` still reports it as the `flag` origin of a setting.

Status values per source: `selected`, `unavailable`, `locked`, `not applicable (untrusted config)`, `not tried`. `locked` means the backend exists and refuses until it is unlocked. Resolution stops at the first hit, so later sources are `not tried`, never `unavailable`. The status result holds no credential value.

## Locked state

Locked is reported, never acted on.

| Field | Meaning |
|---|---|
| Trigger | A keyring read failed with empty stdout, and `rbw unlocked` reports locked or agent-missing |
| Action | None. The source is marked `locked` and the next source answers |
| Hint | One line naming the manual unlock command, printed with the diagnostic |
| Measurement | Unlocking from a child process rejects correct passwords and leaves the terminal without echo (research R-06) |

Rules: `auth status` and `config show` resolve through `Status`, which reports `locked` and never prompts. A pinentry "cannot prompt here" message is `unavailable`, not `locked`. No command unlocks, in any environment.

## Setup field

One question of the interactive setup.

| Field | Type | Meaning |
|---|---|---|
| `Key` | string | Stable identifier used by the builder |
| `Label` | string | Printed text, identical to today's prompts |
| `RetryLabel` | string | Printed on the second attempt after a validation failure |
| `Default` | string | Pre-filled answer; empty means none |
| `Secret` | bool | Read with echo off |
| `Validate` | func(string) bool | Reject an answer; the runner asks again once, then cancels |

Rules: the runner collects every answer before creating any directory, so a cancellation leaves nothing behind. A required field with no answer cancels setup.

## Per-tool key spaces and credential identities

| Tool | Top-level keys | Credential keys | Env name | Keyring service/account |
|---|---|---|---|---|
| jmdb | `active`, `connections.<alias>.{url,driver,readonly}` | password inside a connection URL, and `connections.<alias>.url` userinfo | `JMDB_<ALIAS>_PASSWORD` | `jmdb` / `<alias>` |
| jconf | `default`, `targets.<name>.{url,token,timeout,max_download}` | `targets.<name>.token`, plus `--token` | `JCONF_<NAME>_TOKEN` | `jconf` / `<name>` |
| jmmail | `default_account`, `accounts.<name>.{email,password,protocol,keychain_service,folders,body_days,sync_interval,cache_busy_timeout,max_cached_mime,ews.*,imap.*}` | `accounts.<name>.password` | `JMMMAIL_<NAME>_PASSWORD` | `keychain_service` of that account (default `jmmail`) / account e-mail |
| jget | all `Config` fields, `github.*`, `code_hosts[*].*`, `confluence.instances.*`, sessions | `token` fields, `GITHUB_TOKEN`/`GITLAB_TOKEN`, `JGET_LOGIN_<SESSION>_{USER,PASSWORD}`, cookie sessions | as listed | `jget` where already used |

`<ALIAS>`, `<NAME>` and `<SESSION>` are uppercased and non-alphanumerics become `_`, matching the existing helpers (`store.PasswordEnv`, `config.TokenEnv`, `Account.EnvPasswordName`).

## State transitions of a write

1. Resolve destination (`default`/`global`/`local`), refusing conflicting selection.
2. Read existing document or start empty; an unparsable file stops here.
3. Apply assignments in memory.
4. Create a missing local directory (`0700`) and its ignore file, so the secret check below can see the coverage this command just created.
5. Classify every affected secret; refuse the write when the destination is unsafe, and remove the directory and ignore file this command created when it refuses.
6. Publish atomically: temp file in the same directory, then rename; for a new file, refuse to replace an existing one.
7. On any failure after directory creation, remove what this command created, never a pre-existing path.
