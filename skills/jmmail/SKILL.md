---
name: jmmail
description: "Read a mailbox as compact text via the `jmmail` CLI (EWS + IMAP) — local SQLite cache, full-text search, offline answers. Use when reading email, searching messages, listing folders, checking unread counts, syncing an account, or pulling an attachment. Read-only — never marks mail read, never moves, deletes or sends."
---

# jmmail — read-only mail for agents (EWS + IMAP)

Read a mailbox as compact text for LLM agents: local SQLite cache, full-text
search, offline answers. Everything is **read-only**: jmmail never marks mail
read, never moves, deletes or sends.

Output is plain text by default (cheapest for tokens), `-f json`/`-f jsonl`
when a script needs structure. Errors are one line on stderr.

## Requirements

- A config file, found in this order:
  1. `--config <path>`
  2. env `JMMMAIL_CONFIG=<path>`
  3. `./.jmmail/config.toml` (project file, **untrusted**)
  4. `$XDG_CONFIG_HOME/jmmail/config.toml`
  5. `~/.config/jmmail/config.toml`
- A password, resolved in this order:
  1. the keyring: `rbw` (`rbw add jmmail user@example.com`), then the macOS keychain
     (`security add-generic-password -s jmmail -a user@example.com -w`)
  2. env `JMMMAIL_<ACCOUNT>_PASSWORD` (account name upper-cased, `-` → `_`)
  3. `password` in the account section (discouraged)

  Steps 1 and 2 apply only to a trusted config (`--config`, `JMMMAIL_CONFIG`,
  XDG or home). A file discovered in `./.jmmail/` can arrive with a cloned
  repository, so it gets no keyring or env secret: put `password` in that
  file, or move it and pass `--config`. A locked `rbw` vault is never unlocked:
  `auth status` reports `locked`, the diagnostic names `rbw unlock`, and the
  run continues on the next source.

Example config (`example.com` only, no real hosts):

```toml
default_account = "work"

[accounts.work]
protocol = "ews"
email = "user@example.com"
folders = ["Inbox", "Sent"]

[accounts.work.ews]
url = "https://mail.example.com/EWS/Exchange.asmx"
domain = "EXAMPLE"
auth = ["ntlm", "basic"]
```

```toml
[accounts.personal]
protocol = "imap"
email = "user@example.com"

[accounts.personal.imap]
host = "imap.example.com"
port = 993
tls = "implicit"
username = "user@example.com"
```

## Commands

### Config: `config` and `auth status`

```
jmmail config                   # = config show: path plus every value with its origin
jmmail config path              # the path only; creates nothing
jmmail config set accounts.work.body_days=14
jmmail config unset accounts.work.sync_interval   # absent key: notice on stderr, exit 0
jmmail config init              # asks account, protocol, email, endpoint, password
jmmail config edit              # $VISUAL, else $EDITOR; keeps comments and order
jmmail config show --global     # user file; --local is ./.jmmail/config.toml
jmmail auth status              # credential sources and their state, never a value
```

`config show` prints `path = <path>` first, then sorted `key = value # origin` lines, origins
`file`, `default`, `env`, `flag`; a password prints as `<masked>`. A missing file exits 0 with
the defaults. `--global` with `--local` is a usage error. `config set` applies its whole batch
or nothing and re-serialises the file, so comments and order are lost; `config edit` keeps
them. `config init` needs a terminal and refuses to overwrite an existing file.

`auth status` lists `rbw`, `security`, `env` and `file` per credential with `selected`,
`unavailable`, `locked`, `not applicable (untrusted config)` or `not tried`.

A missing config never prompts: an ordinary command reports `no config at <path>` with a
`jmmail config init` hint and creates nothing.

### Headers: `list` and `search`

```
jmmail list [--folder Inbox] [--unread] [--from STR] [--since ISO] [--until ISO] [--limit 20]
jmmail search QUERY [--field any|subject|sender|body] [--folder F] [--limit 20]
```

One line per message, columns in fixed order:

```
9f3c2a1 2026-11-12T09:14 [u] Ivan Petrov <ip@example.com>  Re: доступ к стенду
```

`shortId date [u|r] sender subject`. The id is 7 hex characters: pass it back to
`read` and `attachment` (any unique prefix works).

Both commands sync first when the cache is older than `sync_interval` and the
server answers; when it does not, they serve the cache and print
`sync: skipped: unreachable <endpoint>` on stderr, exit 0.

`--sync auto|never|force` (a persistent flag) decides whether a command syncs:
`auto` syncs a stale cache, `never` answers from the cache only, `force`
fails with exit 13 when the server is unreachable.

### One message: `read`

```
jmmail read 9f3c2a1 [--body-bytes 4000] [--no-attachments]
```

Header block plus plain-text body. HTML bodies are converted; a body longer than
`--body-bytes` is cut with `note:body truncated` on stderr. Attachment names and
sizes are listed, not downloaded.

### One attachment: `attachment`

```
jmmail attachment 9f3c2a1 report.pdf [--to /tmp/report.pdf]
```

Text/HTML, `pandoc` documents and `pdftotext` PDFs come back as text. Without a
converter, or for binary types, the answer is `convertible: false` with a
reason. `--to` writes the raw bytes instead.

### One conversation: `conversation`

```
jmmail conversation 9f3c2a1 [--limit 20] [-f text|json|jsonl]
```

Every cached member of the conversation, oldest first, then folder, then short
id, with members from all folders. The first line is a summary, always printed:

```
conversation 3 members, omitted:0, fallback:false, resync_required:false
9f3c2a1 inbox  Re: доступ к стенду  Ivan Petrov <ip@example.com>  2026-11-12T09:14
```

`omitted` counts members the cap cut (`--limit` default 20, hard maximum 100).
`fallback:true` means the providers carry no relationship identity for this
message, so only it is shown. `resync_required:true` means the cache was upgraded
from an older schema and a `jmmail sync` is needed to group older messages.

Grouping: the Exchange conversation id when present, otherwise a visited-set walk of
`In-Reply-To` against cached `Message-ID`s. A chain is returned whole whichever
member you ask from. The command answers from the cache only — it never contacts
the server, never marks mail read and needs no network.

### Cache: `sync`, `folders`, `status`

```
jmmail sync [--resync] [--since ISO] [--sync auto|never|force]
jmmail folders        # folder names with total/unread counts, no network
jmmail status         # account, protocol, endpoint, cache path, password source
```

### Live Exchange-only commands

```
jmmail calendar --start ISO --end ISO
jmmail contacts QUERY [--limit 20]
jmmail tasks
```

These need an `ews` account and never use the cache. On an `imap` account they
exit 14 (`unsupported`).

### One-call context: `snap`

```
jmmail snap [--limit 10]
```

Unread counts per folder, the latest messages and (on EWS) upcoming events in
one answer.

## Exit codes

| code | meaning |
|------|---------|
| 0 | ok, including an offline answer from the cache |
| 3 | missing or invalid config, account or password |
| 4 | not found (message, attachment, folder, ambiguous id prefix) |
| 5 | credentials rejected |
| 6 | cache busy: another sync holds the write lock |
| 13 | server unreachable (live commands, `--sync force`) |
| 14 | command not supported by the account's protocol |

stdout carries data only; every error is `jmmail: <message>` on stderr with
secrets scrubbed. A held cache lock waits `cache_busy_timeout` (default 10 s)
and then exits 6 with `jmmail: cache busy: pid <pid>`.

## Notes

- Cache: `${XDG_CACHE_HOME:-~/.cache}/jmmail/<account>.db`, attachments under
  `attachments/`. Delete the file to force a full resync.
- `JMMMAIL_BUDGET` caps rendered bytes (`-1` or empty = unlimited); a cut
  prints `note:body truncated` or `note:rows cut (budget)` on stderr.
- `-a/--account NAME` selects an account; otherwise `default_account` applies.
- `--config PATH` pins the config file (an explicit path counts as trusted).
- Bodies are cached for `body_days` (default 30). Older messages fetch their body
  on `read` when the server is reachable.
