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
jmmail read 9f3c2a1 --toc
jmmail read 9f3c2a1 --section "Summary"
jmmail read 9f3c2a1 --lines 120:140
jmmail read 9f3c2a1 --lines 2:6 --sync never
```

Header block plus plain-text body. HTML bodies are converted; a body longer than
`--body-bytes` is cut with `note:body truncated` on stderr. Attachment names and
sizes are listed, not downloaded.

Only `read` accepts one `--lines` range: N, A:B, :B or A:, one-based
and inclusive. Count blank lines in decoded plain text, not headers or
attachments. Alternatively use `--toc` or `--section NAME`, never together.
Count Markdown headings and HTML h1–h6, not inferred prose titles.
The outline body is empty without headings. Sections include descendants.
Missing or duplicate exact case-sensitive names and invalid ranges exit 2.
HTML navigation requires original MIME. If only converted text is cached,
allow a lazy load or expect exit 4 under `--sync never`.
With a selector, `--sync never` forbids even lazy downloads (missing or
empty body: 4). An ordinary read without lines may still load missing MIME.
Other sync modes can fetch the full message and cache it after successful
output. A late line beyond byte 4000 is selectable before the body cap.

`--body-bytes 0` removes the body cap. `JMMMAIL_BUDGET` also limits the
encoded response, including metadata and newline. If headers and attachment
metadata cannot fit, exit 3. Check stderr and `message.truncated` for actual
shortening, not selection. A failed output write exits 1 without a lazy save.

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
| 3 | missing or invalid config, account or password; malformed/untrusted reference, source miss, Vault 404 or missing/empty field |
| 4 | not found (message, attachment, folder, ambiguous id prefix) |
| 5 | credentials rejected |
| 6 | cache busy: another sync holds the write lock |
| 13 | server unreachable (live commands, `--sync force`); Vault network/timeout, 401/403, redirect, sealed server or 5xx |
| 14 | command not supported by the account's protocol |

stdout carries data only; every error is `jmmail: <message>` on stderr with
secrets scrubbed. A held cache lock waits `cache_busy_timeout` (default 10 s)
and then exits 6 with `jmmail: cache busy: pid <pid>`.

### References in the config

`accounts.<name>.password` may hold a reference instead of a password.

Use `{{env:NAME}}`, `{{keyring:SERVICE/ACCOUNT}}`, `{{vault:MOUNT/PATH#FIELD}}`,
or `{{vault.dev:MOUNT/PATH#FIELD}}`. Keyring splits at the first `/`;
the account may contain `/`. A reference must fill the whole value.
Expansion runs once, never recursively or inside a longer string. Vault requires `#FIELD`.
A leading `{{{` escapes one opening brace: `{{{env:NAME}}` becomes literal `{{env:NAME}}`.

Only trusted config may resolve references: an explicit `--config` or tool config-path
environment variable, or the user's XDG/home config. An automatically discovered project
config gets no env, keyring or Vault secrets and cannot declare usable `[vault.*]` backends.

```toml
[vault]
address = "https://vault.example.com"
namespace = "team"
kv = 2
timeout = "5s"

[vault.backends.dev]
address = "https://vault-dev.example.com"
kv = 1
timeout = "5s"
```

`vault:` selects `[vault]`; `vault.dev:` selects `[vault.backends.dev]`.
Each backend has its own `address`, `namespace`, `kv`, `timeout` and `ca_file`.
An address configures the backend; namespace defaults to empty, KV to 2, timeout to `5s`.
Only KV 1 and 2 work. Vault reads never follow redirects.
`ca_file = "/path/to/vault-ca.pem"` adds public PEM certificates to system roots for that
backend, including named backends; it does not inherit from `[vault]`. Hostname checks stay on.
On Unix require a current-owner regular non-symlink file with no group/other permissions
(e.g. 0600/0400), at most 1 MiB. The literal path is cwd-relative, not config-relative;
prefer an absolute path. Invalid/unreadable/unsafe files fail with Config 3, never fallback.
Windows trusts explicit `ca_file` without owner/ACL checks; the operator must prevent replacement.
Replacing this trust bundle can enable Vault token interception. Regular-file/PEM/TLS checks remain.
Reports and commands without credential resolution never read the CA file.

The shared Vault token chain is keyring (`rbw`, then macOS keychain, service `vault`,
account `token`), then `VAULT_TOKEN`, then `vault.token`. Named backend token fields do
not select a separate token. Supply the token through a secure environment or keyring;
these examples store none. No Vault-token flag exists, and reference resolution never
persists the token. `VAULT_ADDR` and `VAULT_NAMESPACE` are ignored.

`config show` never resolves references: credential fields print `<masked>` even for
references; non-secret fields retain the raw reference with origin `file`.
`auth status` names the reference and checks local availability only. A Vault `selected`
state means the backend is configured, not reachable or authenticated. It makes no Vault
request and does not check the Vault token. Diagnostics scrub resolved secrets and tokens.

| Reference failure | Exit code |
| --- | --- |
| Malformed syntax, unknown backend, untrusted source | 3 |
| Empty/unset env, absent or locked keyring entry, unavailable Vault token | 3 |
| Vault 404, missing, empty or non-scalar field | 3 |
| Vault network/timeout, 401/403, redirect, sealed server or 5xx | 13 |

A failed reference stops the operation without falling back to another source.

`cache_busy_timeout`
is a duration with a unit (`30s`, `1m`), never a bare number.

## Notes

- Cache: `${XDG_CACHE_HOME:-~/.cache}/jmmail/<account>.db`, attachments under
  `attachments/`. Delete the file to force a full resync.
- `JMMMAIL_BUDGET` caps rendered bytes (`-1` or empty = unlimited); a cut
  prints `note:body truncated` or `note:rows cut (budget)` on stderr.
- `-a/--account NAME` selects an account; otherwise `default_account` applies.
- `--config PATH` pins the config file (an explicit path counts as trusted).
- Bodies are cached for `body_days` (default 30). Older messages fetch their body
  on `read` when the server is reachable.

## Operation logs

`-v` / `--verbose` enables info, `-vv` debug and `-vvv` trace. Default: warn/error.
Events use stderr as `jmmail: <level>: <message>`; stdout and exit codes stay unchanged.
Logs carry metadata, never credentials, response/message bodies or SQL text.
`JMMMAIL_DEBUG` enables safe EWS trace metadata, not raw HTTP dumps.
