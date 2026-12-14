---
name: jmdb
description: Access and operate any database via CLI. Use when exploring schemas, querying data, writing records, running migrations, diagnosing connection issues, or switching between multiple databases. Supports SQLite, PostgreSQL and ClickHouse.
---

# jmdb

## Overview

Database CLI for AI agents. Stateless, token-efficient, multi-database. Use shell commands instead of MCP tools — zero context cost. Single static binary, no runtime to install.

## Connections

Saved connections live in a TOML file, `config.toml`, found in this order:

1. `--config <path>`
2. env `JMDB_CONFIG=<path>`
3. `./.jmdb/config.toml` (project file, **untrusted**)
4. `$XDG_CONFIG_HOME/jmdb/config.toml`
5. `~/.config/jmdb/config.toml`
6. `~/.jmdb/config.toml` (legacy)

An explicit path never falls through: a `--config` that does not exist is reported, not
traded for a discovered file. `JMDB_URL` names a database directly and beats the stored
active connection.

The file holds one table per alias plus an optional active alias:

```toml
active = 'prod'

[connections.dev]
url = 'sqlite://app.db'
driver = 'sqlite'

[connections.prod]
url = 'postgresql://user@host:5432/shop'
driver = 'pg'
readonly = true
```

`url` is required, `driver` is informational (engine detection uses the URL), and an absent
`readonly` means writable. `#` comments and blank lines are legal on read; a write by jmdb or
by `config set` re-serialises the file, so comments are dropped and keys are sorted in place.
`config edit` is the path that keeps them.

A `connections.json` is never read. While one sits at a searched location and no
`config.toml` resolves, every command that needs a connection stops with:

```text
error:no_conn|previous-format store .jmdb/connections.json; move it aside, then re-add each alias with "jmdb connect <url> --as <alias>" (add --readonly to keep a read-only entry), then delete it
```

Convert in this order — the refusal blocks `jmdb connect`, so the old file moves aside first:

1. `mv .jmdb/connections.json .jmdb/connections.json.bak`
2. read the URLs from the backup and re-add each alias as
   `jmdb connect <url> --as <alias>`, adding `--readonly` where the entry had it
3. `rm .jmdb/connections.json.bak`

A password comes from the first source that has one:

1. a password inside the saved connection's URL (the explicit source),
2. the keyring: `rbw` (`rbw add jmdb <alias>`), then the macOS keychain
   (`security add-generic-password -s jmdb -a <alias> -w`),
3. env `JMDB_<ALIAS>_PASSWORD` (alias upper-cased, anything outside `A-Z0-9` → `_`).

Sources 2 and 3 apply only to a trusted file (`--config`, `JMDB_CONFIG`, XDG or home). A
file discovered in `./.jmdb/` can arrive with a cloned repository, so it gets no keyring or
env password: put `password` in the URL of that file, or name it with `--config`. A locked
`rbw` vault is never unlocked: the run reports it and falls through to the next source.

With no file anywhere an ordinary command never prompts and never creates one: it exits 3
with `error:no_conn|no config at <path>` plus the hint line
`hint: run jmdb config init to create it`. `jmdb config init` asks `Connection URL:` and
`Connection alias:`, needs a terminal, refuses to overwrite an existing file, and a
cancellation creates nothing. A URL whose password git would publish is written without it,
and the hint names `JMDB_<ALIAS>_PASSWORD` and the keyring.

### Read-only connections

`jmdb connect <url> [--as alias] [--readonly]` stores the entry with `readonly = true`. The key
is optional in `config.toml` — absent means writable. A plain re-`connect` keeps the stored value,
`--readonly=false` clears it, and hand-editing the file works the same.

Each engine's own guard enforces it, so no statement lifts it in the same run:

- Postgres: every statement runs in a read-only transaction. A preceding
  `SET default_transaction_read_only = off` does not help.
- SQLite: opened as `file:…?mode=ro` plus `PRAGMA query_only`. `PRAGMA query_only=OFF` does not help,
  and a read-only connection to a missing path fails instead of creating the file.
- ClickHouse: connection setting `readonly=1`. `SET readonly = 0` fails with code 164.

Reads are unaffected — same formats, same exit codes, and `tables`, `schema`, `describe`, `explain`,
`audit`, `diff`, `erd` all work.

A refused statement prints exactly two stderr lines and exits 12:

```text
error:sql_error|connection "prod" is read-only by configuration in "/home/u/.config/jmdb/config.toml"
  > ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)
```

The first line keeps the existing `sql_error` type and the second is the engine's own text verbatim.
A syntax or permission error on a read-only connection keeps the usual single line.

`status` appends a fourth field only for a protected connection; a writable connection's output is
byte-identical to before:

```text
prod|postgres|postgresql://user:***@host:5432/db|readonly
dev|sqlite|shop.db
```

`JMDB_URL` names a database with no config entry, so such a connection is **never** read-only. Nothing
at runtime turns a config-resolved connection writable except `--readonly=false` or editing the file.

Two stated limits:

- Read-only Postgres keeps no session state between statements — `SET search_path = …; SELECT …`,
  temporary tables and `SET TIME ZONE …` do not carry over. Use a writable connection for scripts that
  depend on session state.
- SQLite `ATTACH '<other file>'` opens that file writable: `mode=ro` covers only the file in the URL.

## Config commands

```sh
jmdb config                     # = config show
jmdb config path                # the file path; creates nothing
jmdb config set connections.prod.url=postgresql://user@host/shop
jmdb config unset connections.prod.readonly       # absent key: notice on stderr, exit 0
jmdb config init                # asks the URL and the alias, then writes the file
jmdb config edit                # $VISUAL, else $EDITOR; keeps comments and order
jmdb config show --global       # user file; --local is ./.jmdb/config.toml
jmdb auth status                # credential sources with their state, never a value
```

`config show` prints `path = <path>` first, then lexicographically sorted
`key = value # origin` lines, origins `file`, `default`, `env`, `flag`. A credential prints
as `<masked>`. A missing file still exits 0 with the defaults. `--global` with `--local` is
a usage error.

`config set k=v …` applies the whole batch or none, refuses a credential for a
git-published destination, and re-serialises the file, so comments and order are lost.
`config edit` is the path that keeps them.

`auth status` lists every source per credential in order — `rbw`, `security`, `env`, `file` —
with `selected`, `unavailable`, `locked`, `not applicable (untrusted config)` or `not tried`.
It exits 0 when no required credential is unanswered, and non-zero (the tool's config code)
when one is. A locked `rbw` vault is reported, never unlocked.

### References in the config

`connections.<name>.url` may hold a reference to a complete connection URL.
`JMDB_URL` remains a literal URL; it does not expand references.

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


## Quick Start

```bash
# Connect
jmdb connect mydata.db
jmdb connect "postgresql://user:pass@host:5432/db" --as prod
jmdb connect "postgresql://user:pass@host:5432/db" --as prod-ro --readonly
jmdb connect "clickhouse://user:pass@host:9000/db" --as analytics

# Explore
jmdb tables
jmdb find orders        # which schema/table holds this name
jmdb schema
jmdb describe users

# Query
jmdb q "SELECT * FROM users LIMIT 10"

# Write
jmdb exec "INSERT INTO users (name) VALUES ('Alice')"
jmdb exec --file migrations/001.sql
cat huge.sql | jmdb exec --file -
```

## Workflows

### 1. Explore an unknown database

```bash
jmdb connect <url> --as <alias>
jmdb find orders              # unsure which schema or table holds a name
jmdb tables
jmdb schema
jmdb fks <table>
jmdb sample <table> 5
```

`find` matches a case-insensitive literal substring; `%`, `_` and `*` are plain
characters. Tables and views come before columns; `--tables` and `--columns` narrow
the search and are mutually exclusive. Default limit 20, `-f json` for objects.

Read the schema output first. Identify primary keys, foreign keys, and column types before writing any query.

### 2. Query data

```bash
jmdb q "SELECT * FROM users WHERE active = 1"
jmdb q "SELECT * FROM users" -f json
jmdb q "SELECT * FROM users" -f jsonl
jmdb q "SELECT * FROM users" -f tsv
jmdb count users
jmdb count users "age > 18"
jmdb sample users 10
jmdb q --file report.sql
cat huge.sql | jmdb q --file -
```

`--file -` reads stdin; `--file` does not mix with SQL arguments. `explain` takes the same forms.
`exec-file` still runs a whole SQL file and prints `affected:N`.

Default LIMIT is 20. A truncated result prints `note:rows 20+ (limit)` on stderr, so check stderr before concluding a set is complete. Use `--limit 0` only when you need all rows and are sure the result set is bounded.

### 3. Write data

```bash
jmdb exec "INSERT INTO users (name, email) VALUES ('Alice', 'alice@example.com')"
jmdb exec "UPDATE users SET active = 0 WHERE last_login < '2024-01-01'"
jmdb exec "DELETE FROM users WHERE id = 42"
jmdb exec --file migrations/001_create_tables.sql
cat migrations/001_create_tables.sql | jmdb exec --file -
jmdb exec-file migrations/001_create_tables.sql
```

Inline text is **one** statement: arguments are joined with spaces and never split, so
`affected:N` is that statement's count. `--file` runs every statement in the file, in order,
and prints one `affected:N` line with the sum. The first failing statement stops the run: no
`affected` line is printed and the error never repeats the statement body. `--file` with SQL
arguments is refused (`--file and SQL arguments are exclusive`), and empty or comment-only
input is refused (`empty SQL input`) — neither path executes anything. Without SQL and
without `--file`, `exec` fails with `error:usage|requires SQL or --file` (exit code 2).

Every write command returns `affected:N`. Verify the count matches expectations before proceeding.

### 4. Switch between databases

```bash
jmdb connect prod.db --as prod
jmdb connect staging.db --as staging
jmdb use prod
jmdb status
jmdb use staging
```

Always run `jmdb status` after switching to confirm the active connection.

### 5. Diagnose and analyze

```bash
jmdb audit                     # find missing PKs, phantom FKs, empty tables
jmdb recipe list               # stored PostgreSQL checks, shipped and local
jmdb recipe run pg_strange_fk  # FK columns whose types do not match
jmdb explain "SELECT ..."      # compact query plan
jmdb erd                       # entity-relationship map
jmdb describe <table>          # row count, indexes, FKs
jmdb profile <table>           # column-level data profiling
jmdb snap                      # full DB context in one command
```

`audit` output example:
```
no_pk:orphan_table
empty:orphan_table
phantom_fk:reviews.user_id->users
```

`erd` output example:
```
orders(id, user_id, product, amount) [2]
users(id, name, email, age) [5]
---
users -< orders.user_id
```

### 6. Compare schemas (migrations, staging vs prod)

```bash
jmdb connect prod.db --as prod
jmdb connect staging.db --as staging
jmdb diff --from prod --to staging
```

Output:
```
+payments(id:INTEGER PK, order_id:INTEGER, method:TEXT)
-old_table(val:TEXT)
~users: +role:TEXT, -legacy_col
```

`+` = added, `-` = removed, `~` = changed.

### 7. Profile data and get full context

```bash
# Profile a single table — shows per-column stats
jmdb profile users
# rows:5
# name:TEXT distinct=4 nulls=0 sample=[Alice,Bob,Charlie]
# age:INTEGER distinct=4 nulls=1 min=18 max=65 avg=35.5
# role:TEXT distinct=2 nulls=0 values=[admin=2,user=3]

# Full database snapshot — schema + ERD + profiles in one command
jmdb snap
# users(id:INTEGER PK, name:TEXT, age:INTEGER) [5]
#   name:TEXT distinct=4 nulls=0 sample=[Alice,Bob,Charlie]
#   age:INTEGER distinct=4 nulls=1 min=18 max=65 avg=35.5
# orders(id:INTEGER PK, user_id:INTEGER FK->users.id, amount:REAL) [12]
#   user_id:INTEGER distinct=3 nulls=0 values=[1=5,2=4,3=3]
#   amount:REAL distinct=10 nulls=0 min=9.99 max=299.99 avg=87.50
# ---
# users -< orders.user_id
```

Use `jmdb snap` as the first command on any new database — it gives full context in one call instead of 5-10 separate commands.

## Command Reference

| Command | Output | Purpose |
|---------|--------|---------|
| `connect <url> [--as alias] [--readonly]` | `connected:<alias>` | Connect to database |
| `use <alias>` | `active:<alias>` | Switch connection |
| `status` | `alias\|driver\|url[\|readonly]` (password `***`) | Show active connection |
| `tables` | one per line | List tables |
| `find <pattern> [--tables\|--columns]` | csv/tsv/json/jsonl, `kind,schema,object,column,type` | Find tables, views and columns by name |
| `schema [table]` | compact notation | Show structure |
| `describe <table>` | key:value lines | Rows, indexes, FKs |
| `indexes <table>` | one per line | List indexes |
| `fks <table>` | one per line | List foreign keys |
| `q <sql> [-f fmt] [--pretty]` | csv/tsv/json/jsonl | Query data (default limit 20) |
| `q --file <path>` | csv/tsv/json/jsonl | Query from a file, `-` reads stdin |
| `sample <table> [N]` | like query | Random rows (default 5) |
| `count <table> [where]` | number | Count rows |
| `exec <sql> [--file <path>]` | `affected:N` | Execute statement(s); `-` reads stdin |
| `exec-file <path>` | `affected:N` | Execute SQL file |
| `explain <sql> [--file <path>]` | plan lines | Query execution plan |
| `audit` | issue per line | Find structural problems |
| `recipe list [--json] [--engine E]` | one per line / JSON array | List stored SQL recipes |
| `recipe show <name>` | header + SQL | Read a recipe without a database |
| `recipe run <name> [-f fmt] [--limit N]` | like query | Run a stored recipe against the active connection |
| `erd` | compact diagram | Entity-relationship map |
| `diff --from a --to b` | `+/-/~` lines | Compare schemas |
| `profile <table>` | per-column stats | Data profiling |
| `snap` | schema+erd+profiles | Full DB context |

## Recipes

A recipe is one stored read-only SQL statement with a comment header. Use it instead of recalling catalog SQL.

```bash
jmdb recipe list                     # name, engines, origin, cost, description
jmdb recipe list --json              # one array, includes every SQL body
jmdb recipe list --engine postgres
jmdb recipe show pg_seq_scans        # header + body, no database needed
jmdb recipe run pg_seq_scans         # runs on the active connection
jmdb recipe run pg_statements -f json --limit 50
```

Sources merge in ascending precedence: shipped (embedded in the binary), `<config dir>/recipes/` (`$XDG_CONFIG_HOME/jmdb`, else `~/.config/jmdb`), `./.jmdb/recipes/`. A later source replaces a name from an earlier one; `list` shows `origin` and `overrides`, and `run` prints `note:recipe <name> from <path>` to stderr whenever the recipe is not shipped.

Recipe file format:

```sql
-- name: tenant_missing_index
-- engines: postgres
-- description: tenant tables missing the tenant_id index
-- tags: tenant,index
SELECT c.relname AS relation FROM pg_catalog.pg_class c ...
```

Required keys: `name` (equals the file stem), `engines`, `description`. Optional: `min_version` (`server_version_num`, e.g. `120000`), `requires` (extensions), `cost` (`light`/`medium`/`heavy`), `source`, `tags`. A malformed file is reported as `recipe <path>: <detail>` on stderr and never hides the other recipes.

Refusals before the recipe SQL runs: engine mismatch, `min_version` not met, a `requires` extension missing — all exit 2 with the recipe and the unmet requirement named.

Body rules: exactly one statement, first keyword `SELECT`/`WITH`/`TABLE`/`VALUES`, no mutation keyword at any depth (`INSERT`, `UPDATE`, `DELETE`, `MERGE`, `INTO`, `CREATE`, …), no second statement, no psql meta-command, no bind placeholder (`$1`) or psql variable (`:name`). Known limit: a write hidden inside a function call (`nextval()`, `dblink_exec()`) passes the scanner; a connection configured `readonly` is additionally wrapped in a server-side read-only transaction, a normal connection is not.

## Supported Databases

| Database | URL format |
|----------|------------|
| SQLite | `mydata.db`, `sqlite:///abs/path.db`, `C:\data\mydata.db` |
| PostgreSQL | `postgresql://user:pass@host:5432/db` |
| ClickHouse | `clickhouse://user:pass@host:9000/db` |

Supabase, Neon, CockroachDB and other PostgreSQL-compatible databases work with the PostgreSQL URL format.

ClickHouse speaks the native protocol: use port `9000` (`9440` with `?secure=true`), not the HTTP port `8123` — a command on `8123` fails with a message pointing at the native port.

## Output Rules

- Errors go to stderr: `error:<type>|<message>` — stdout is always clean.
- Truncation notes go to stderr too: `note:rows 20+ (limit)`, `note:rows 12/20 (budget)` — stdout stays parseable.
- Exit codes: 0=ok, 12=sql_error, 13=conn_error, 3=no_conn, 4=not_found, 2=usage, 1=config (bad recipe or config file).
- Schema is compact: `users(id:INTEGER PK, name:TEXT, email:TEXT FK->accounts.email)`.
- CSV is the default query format, with `\N` for NULL and an empty cell for an empty string; midnight timestamps print as `2024-01-02`. Use `-f json` when structured parsing is needed, `--pretty` to indent it.
- `JMDB_BUDGET` (bytes) caps rendered output: whole rows are dropped and the rest is reported on stderr. Unset or `-1` means unlimited.

## Operating Rules

- Use `jmdb snap` as the first command when exploring any new database — it replaces schema + erd + profile in one call.
- Always run `jmdb schema` before writing queries against an unfamiliar database.
- Always check `affected:N` after write operations.
- Prefer `jmdb q` over `jmdb query` — shorter, same behavior.
- Use `--limit 0` sparingly — large result sets waste context.
- Check stderr for `note:` before assuming a query returned everything.
- Use `-f json` when piping output to other tools.
- Use `JMDB_URL` env var in CI/CD instead of `jmdb connect`; a store kept outside the working directory takes `--config` or `JMDB_CONFIG`.

## Common Mistakes

- Querying without connecting first — run `jmdb connect`, set `JMDB_URL`, or run `jmdb config init` once.
- Forgetting that LIMIT 20 is applied by default — use `--limit 0` if you need all rows.
- Treating `\N` as a literal value — it means NULL.
- Using `exec` for SELECT — use `q` instead; `exec` returns only `affected:N`.
- Splitting multi-word SQL without quotes — wrap SQL in double quotes: `jmdb q "SELECT * FROM users"`.
- Passing ClickHouse the HTTP port `8123` instead of the native `9000`.
- Assuming `--readonly` or `readonly = true` protects a `JMDB_URL` connection — an env-selected
  connection has no config entry and is writable.

## Operation logs

`-v` / `--verbose` enables info, `-vv` debug and `-vvv` trace. Default: warn/error.
Events use stderr as `jmdb: <level>: <message>`; stdout and exit codes stay unchanged.
Logs carry metadata, never credentials, response/message bodies or SQL text.
