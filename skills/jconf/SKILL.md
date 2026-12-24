---
name: jconf
description: "Confluence Server / Data Center CLI for agents: pages, comments, attachments, labels and CQL search with token-cheap text output, JSON on demand and stable exit codes. Use when driving a wiki from a shell instead of an MCP tool."
---

# jconf

stdout carries the payload, stderr the diagnostics, the exit code the verdict. One binary, no
server to run. Server and Data Center only, with a personal access token sent as a bearer header.

Read stderr before trusting output: it names truncation, dropped elements and a stopped walk.

## Config

`$JCONF_CONFIG`, else `./.jconf/config.toml`, else `$XDG_CONFIG_HOME/jconf/config.toml`
(default `~/.config/jconf/config.toml`).

```toml
default = "prod"

[targets.prod]
url = "https://confluence.internal"   # http(s), no /rest/api suffix
token = "..."                         # keep it out: see the token sources below
timeout = "30s"                       # per request; default 30s
max_download = "52428800"             # bytes per attachment; default 50 MiB
```

| env | effect |
|---|---|
| `JCONF_CONFIG` | config file path |
| `JCONF_<TARGET>_TOKEN` | that target's token, wins over `token`; trusted configs only |

`<TARGET>` is upper-cased, with `-` and `.` turned into `_`: target `prod-eu` → `JCONF_PROD_EU_TOKEN`.

The token comes from the first source that has one:

1. `--token`, which is never stored anywhere,
2. the keyring: `rbw` (`rbw add jconf <target>`), then the macOS keychain,
3. `JCONF_<TARGET>_TOKEN`,
4. `token` in the file.

Sources 2 and 3 apply only to a trusted config: one named by `--config` or `JCONF_CONFIG`, or
found under the XDG directory or `$HOME`. A config discovered in `./.jconf/` arrives with a
clone, so it never reaches outside its own file; put the token in the file, or name it with
`--config`. A token-less discovered config fails with exit code 3 and names the alternatives.
A locked `rbw` vault is never unlocked: `auth status` reports `locked`, the diagnostic names
`rbw unlock`, and the run continues on the next source.

A missing config never prompts: an ordinary command exits 3 with `no config at <path>` and a
`jconf config init` hint, and creates nothing. `config init` asks the URL, the token and the
target name, needs a terminal, and refuses to overwrite an existing file.

```sh
jconf config                    # = config show: path plus every value with its origin
jconf config path               # the path only; creates nothing
jconf config set targets.prod.timeout=30s
jconf config unset targets.prod.max_download   # absent key: notice on stderr, exit 0
jconf config init               # asks the URL, the token and the target name
jconf config edit               # $VISUAL, else $EDITOR; keeps comments and order
jconf config show --global      # user file; --local is ./.jconf/config.toml
jconf auth status               # credential sources and their state, never a value
```

`config show` prints `path = <path>` first, then sorted `key = value # origin` lines, origins
`file`, `default`, `env`, `flag`; a token prints as `<masked>`. `--global` with `--local` is a
usage error. `config set` applies its whole batch or nothing, refuses a credential for a
git-published destination, and re-serialises the file, so comments and order are lost;
`config edit` keeps them.

`auth status` lists `rbw`, `security`, `env` and `file` per credential with `selected`,
`unavailable`, `locked`, `not applicable (untrusted config)` or `not tried`. It exits 0 when
the default target's token has a source, and 3 when it has none. A value never appears.

A token shorter than 3 characters fails with exit code 3 as well: it cannot be masked in a
diagnostic, so the tool refuses it instead of risking a leak. Every error message masks the token
and any user-info section in a URL before it reaches stdout or stderr, in every format.

## Global flags

Every command takes these.

| flag | default | meaning |
|---|---|---|
| `-f`, `--format` | `text` | `text`, `json` or `jsonl` |
| `--max-bytes` | `20000` | cap on stdout bytes; `0` disables it |
| `--config` | from `JCONF_CONFIG` | config file |
| `--target` | the file's `default` | which instance to talk to |
| `--token` | from the env, keychain or file | access token, at least 3 characters; wins over every other source |
| `--timeout` | the target's `timeout` | per-request HTTP timeout |
| `-v`, `--version` | | binary version |

## Page references

Every command that names a page takes one of:

| form | example |
|---|---|
| numeric id | `123456789` |
| page URL | `https://wiki.internal/wiki/spaces/DEV/pages/123456789/Runbook` |
| viewpage URL | `.../pages/viewpage.action?pageId=123456789` |
| short link | `.../wiki/x/AbCdEf` |
| title lookup | `--space DEV --title Runbook` (always both together) |

`<ref>` and `--space`/`--title` are mutually exclusive. A bad or missing reference exits 2
before any request.

Flags shared across the commands that read or write:

| flag | meaning |
|---|---|
| `--body-format markdown\|storage` | body representation; default `markdown` |
| `--body S` / `--body-file PATH` / `--body-file -` | body source, exactly one; `-` is stdin |
| `--dry-run` | build the request, print it, send nothing, exit 0 |
| `--limit N` / `--all` | pagination; default `--limit 25` |
| `--force` | required by `page delete` and `attachment delete` |

## Read locally first

```sh
jconf page get 123 --path
jconf page get 123 --offline --toc
jconf page get 123 --offline --section Deploy
jconf page get 123 --offline --lines 2:6
```

Start with `--path`, then use read-only local tools on the returned complete
Markdown file. Never edit, stage or share the snapshot. Use separate targets
per server and account. Revocation does not erase private copies.
Normal reads probe the version. Check `:miss`, `:hit`, `:refreshed`,
`:offline` or `:no-cache`. Disclose `:stale` and its `:error:...` reason,
even on exit 0 (including 401/403/404). Never turn stale or offline text
directly into an edit. Use `--no-cache` for a live read without fallback.

Choose one Markdown selector instead of `--path`. Count blank lines from 1;
N, A:B, :B and A: are inclusive. Outline rows give ranges. Match a unique
case-sensitive heading with descendants. `:partial` marks selection;
`:truncated` means stdout lost data. Use `-o` outside the cache for the
uncapped selection. The cache path always identifies the full page.

### Preview a pinned edit

```sh
jconf page get 123 --no-cache --max-bytes 0
jconf page update 123 --version 8 --old-text "port: 8080" --new-text "port: 9090" --dry-run --max-bytes 0
```

Use the observed live version, not the example pin. Use the ID or an ID URL
under the configured origin and base path. Replace one unique plain text
span; an empty new value deletes it. Alternatively use `--lines 5:7
--body-file replacement.md` for complete plain paragraphs only. Do not mix
these forms with each other, section, raw storage, title or parent changes.
Inspect the entire preview, including changes past byte 20000. Publish the
same pinned request without dry-run only when authorized. Never retry a PUT
after a conflict (7), redirect or refresh warning. Re-read live first.

## Commands

### page — read and change wiki pages

| command | purpose |
|---|---|
| `page get <ref> [-o FILE]` | read one page: metadata on stdout, body capped or in `-o` |
| `page children <ref> [--content]` | direct children, `--content` adds each body |
| `page tree --space K` | every page of a space with parent and depth (0 top level, 1 below) |
| `page history <ref> [--version N]` | one stored version; without `--version` only metadata |
| `page diff <ref> --from N --to N` | unified diff, headers `a/version/<n>`, `b/version/<n>` |
| `page create --space K --title T` | create under `--parent` or at the space root |
| `page update <ref> [--title T] [--section H]` | rewrite the whole body or one heading's section |
| `page delete <ref> --force` | delete; refuses without `--force` |
| `page move <ref> --parent ID\|--space K` | re-parent or move to another space |
| `page copy <ref> --space K --title T [--with-attachments]` | clone into a new page |
| `page restrictions get <ref>` | who may read and update |
| `page restrictions set <ref> [--read-users a,b] ...` | replace both operations |

`page update` extras: `--version N` aborts with exit 7 when the pin is stale, `--minor`,
`--version-comment S`, `--parent ID`. `--section` needs a real write: it rejects `--dry-run`.

`page restrictions set` is a full replacement: a flag you leave out removes that operation's
restrictions, and no flag at all clears every restriction. Names are comma-separated.

### comment — read and write page comments

| command | purpose |
|---|---|
| `comment list <ref> [--inline]` | footer and inline comments; empty prints `no comments` |
| `comment add <ref> (--body S \| --body-file PATH \| -)` | post a footer comment |
| `comment add --reply-to ID` | answer an existing comment, footer or inline |
| `comment add --inline --text "..." [--match-index N]` | anchor a new inline thread |

The occurrence count is derived from the page body, so there is no `--match-count` flag. The body
is Markdown on write; `--body-format` exists on `comment list` only.

### attachment — list, download, upload and delete page attachments

| command | purpose |
|---|---|
| `attachment list <ref> [--name F]` | files of a page; `--name` keeps one server filename |
| `attachment download <attachment-id> [-o FILE]` | one file; no `-o` writes `./<server filename>` |
| `attachment download <ref> --all -o DIR` | every file of a page into a directory |
| `attachment images <ref> -o DIR` | download filtered to image types |
| `attachment upload <ref> --file PATH` | upload; repeat `--file`, one request each |
| `attachment delete <page-ref> <attachment-id> --force` | delete one file |

`<attachment-id>` is the raw content id from `attachment list` (the `att…` prefix is Cloud-only).
An existing local file is never overwritten: remove it or pass another `-o`. A filename the page
already carries becomes a new version, which the report shows as `new_version=true`.

The `-o` directory of `download --all` and `images` must already exist; the tool creates files,
not directories. A download stops at the target's `max_download` cap with exit 13.

### label — read and add page labels

| command | purpose |
|---|---|
| `label list <ref>` | one label name per line; empty exits 0 |
| `label add <ref> NAME` | add one global label, print the page's full list |

With `--space` and `--title` the single argument is the label name.

### search — search the instance by CQL or by plain words

```sh
jconf search deploy                 # plain words, CQL-escaped for you
jconf search 'space = DEV and text ~ "deploy"' --cql
```

Hits print `id=<id> space=<key> title="..." <url>`.

## Output shapes

`text` is the default and stays one line per item. `json`/`jsonl` print the same payload as one
JSON document per command; errors stay one plain line at any format.

`page get`:

```
id=123456789 space=DEV version=7 updated=2026-11-30T13:00:00Z parent=111222333 title="Runbook"
url=https://confluence.internal/wiki/spaces/DEV/pages/123456789/Runbook
tags=:hit
path=/home/user/.config/jconf/cache/work/123456789.md
<markdown body, capped by --max-bytes>
```

With `-o FILE`: the same metadata on stdout, the full uncapped body in the file, and
`wrote <n> bytes to <path>` on stderr. JSON: `{"id","title","space","version","updated","url",
"parent","body","labels","tags","path"}`. Selection may add `line_start`, `line_end` and `total_lines`.

| command | text | json |
|---|---|---|
| `page children`, `page tree` | `id=<id> parent=<id> depth=<n> version=<n> title="..."` | array of the same fields |
| `comment list` | `id=<id> author=<name> at=<RFC3339> inline=<bool> resolved=<bool> <body>` | array of comments |
| `attachment list` | `id=<id> name=<f> type=<mediaType> size=<bytes> version=<n> <link>` | array of attachments |
| `label list` | one name per line | `[{"name","prefix"}]` |
| `search` | `id=<id> space=<key> title="..." <url>` | array of hits |
| `page create\|update\|move\|copy` | `id=<id> version=<n> url=<url>` | the stored page |
| `page delete` | `id=<id>` | `{"id"}` |
| `comment add` | `id=<id> url=<url>` | the stored comment |
| `attachment upload` | `name=<f> id=<id> version=<n> new_version=<bool>` | array of the same rows |
| `attachment delete` | `deleted id=<id>` | `{"id","page_id"}` |
| `label add` | the page's full label list | `[{"name","prefix"}]` |
| `--dry-run` | `METHOD /rest/api/<path>` then the exact request body | `{"method","path","body"}` |

stderr notes, exit stays 0:

| note | meaning |
|---|---|
| `truncated: kept <n> bytes` | `--max-bytes` cut stdout; `-o` never cuts a file |
| `conversion dropped <n> elements` | storage elements with no Markdown form |
| `more results exist: rerun with --limit` | the walk stopped at the 1000-item cap |
| `wrote <n> bytes to <path>` | `-o` or a download wrote a file |

## Pagination

`--limit N` is the batch size per request, default 25. `--all` follows the server's next links
until the list ends or the walk reaches the hard cap of 1000 items. Hitting the cap prints
`more results exist: rerun with --limit` on stderr and still exits 0, so a silent short list never
happens. Without `--all` one request answers, and `_links.next` is ignored.

## Markdown limits

Bodies are Markdown by default in both directions: storage XHTML → Markdown on read, Markdown →
storage on write, both library-backed.

Macros, layouts and task metadata have no Markdown form and cannot round-trip. On read the tool
says so instead of losing them silently: `conversion dropped <n> elements` on stderr. On write
they are simply absent from the Markdown you send.

Escape hatch: `--body-format storage` skips conversion in either direction, so a body read with
`page get --body-format storage` (or `-o FILE`) can be edited as XHTML and written back with
`page update --body-format storage`. Use it whenever a page carries macros a Markdown round-trip
would destroy.

`page update --section` edits one heading's slice and leaves the rest of the storage body
untouched, so it is the safe way to change one paragraph of a macro-heavy page.

## Exit codes

Numbers are append-only: branch on them, not on stderr text.

| code | name | causes |
|---|---|---|
| 0 | OK | success, `--dry-run`, an empty list, a walk reaching its cap |
| 1 | failure | unclassified |
| 2 | usage | bad flag or args, unparseable page reference, `--space` without `--title`, unknown or unset target, body conflict or empty body, missing `--force`, unmatched section heading, inline anchor text not found |
| 3 | config | unreadable or malformed config, URL that is not http(s), target with no token, malformed/untrusted secret reference, missing source/backend/token, Vault 404 or missing/empty field |
| 4 | not found | page, attachment or comment 404, title lookup with zero results |
| 5 | auth | 401, 403 |
| 6 | busy | state lock contention (unused: no command takes the lock) |
| 7 | conflict | 409 on update, `--version` mismatch |
| 13 | upstream | 400, 409 on create, 429, 5xx, network, timeout, off-host redirect, non-JSON body, oversized response or download; Vault network/timeout, 401/403, redirect, sealed server or 5xx |

Every failure is exactly one stderr line: `jconf: <message>` with an optional `(hint: ...)`. 
Nothing goes to stdout on a failure.

### References in the config

`targets.<name>.token` may hold a reference instead of a token.
An explicit `--token` overrides this reference; `JCONF_URL` does not expand references.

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


## Recipes

```sh
# read a page, write the body to a file, keep the metadata in the transcript
jconf page get --space DEV --title Runbook -o runbook.md

# replace one section without touching the page's macros
jconf page update 123456789 --section "Deploy" --body-file deploy.md

# page carrying macros: read and write raw storage XHTML
jconf page get 123456789 --body-format storage -o raw.xhtml
jconf page update 123456789 --body-format storage --body-file raw.xhtml

# every attachment of a page into a directory that already exists
mkdir -p ./files && jconf attachment download 123456789 --all -o ./files
jconf attachment list 123456789 -f json | jq -r '.[].name'

# check the request before writing to the wrong space
jconf page create --space OPS --title "Runbook" --body-file runbook.md --dry-run

# one machine-readable hit list
jconf search 'space = DEV and label = ops' --cql --all -f jsonl
```

## Help and completion

`jconf --help` lists the five resource groups, each group's `--help` lists its subcommands, and
`jconf <group> <command> --help` shows the flags.

Shell completion ships for bash, zsh and fish (`jconf completion bash|zsh|fish`). It completes
target names from the config and never makes a network call; page ids are not completed.

## Operation logs

`-v` / `--verbose` enables info, `-vv` debug and `-vvv` trace. Default: warn/error.
Events use stderr as `jconf: <level>: <message>`; stdout and exit codes stay unchanged.
Logs carry metadata, never credentials, response/message bodies or SQL text.
