# Research: jmdb SQL Recipes

**Feature**: `specs/jmdb-recipe-checks` | **Date**: 2025-12-04

All decisions below are settled; nothing is left open. Facts marked *(verified)* were read in the repository or the upstream repository during research.

## R1 — Storage: recipe files, not config keys

**Decision**: A recipe is one `*.sql` file with a comment header block. The file stem is the recipe name.

**Rationale**: The user chose `.jmdb/recipes/*.sql`. SQL bodies do not survive TOML escaping (newlines, quotes, `$` in dollar-quoted bodies), and a file can be diffed, reviewed and linted as SQL by the tools that already exist.

**Alternatives rejected**:
- `[recipes.<name>]` table inside `config.toml` — the original idea; unreadable multi-line SQL, and one malformed entry breaks the whole config parse.
- A single YAML/JSON catalog file — duplicate of the directory, worse diff noise.
- Embedded-only catalog — no way for a team to add a check.

## R2 — Sources and precedence

**Decision**: Ascending precedence: embedded catalog → user directory → project directory. Later replaces earlier by name. Embedded recipes come from `//go:embed recipes` (the directory, not a `*.sql` glob, so the package compiles before the first recipe file exists) in `jmdb/internal/cli`, and non-`.sql` files such as `NOTICE` are skipped at load.

**Rationale**: Matches the repository config precedence (`--config` → `./.jmdb` → XDG → home, *verified* in `lib/config/config.go:50`), so a user's mental model does not change for recipes. Project wins because the repository is the more specific context.

**Alternatives rejected**:
- Project lowest precedence — a cloned repo could not pin its own checks.
- Hard error on shadowing — breaks the common "our fork of a shipped check" case.

## R3 — Header grammar

**Decision**: Leading `-- key: value` lines only. Required: `name`, `engines`, `description`. Optional: `min_version`, `requires`, `cost`, `source`, `tags`. `engines` and `requires` are comma lists. Any unknown key, duplicate key, or `name` differing from the file stem is a load error for that file.

**Rationale**: Trivially parseable without a SQL parser or a YAML dependency, greppable by humans, survives `sqlfluff`/`pg_format` (both keep leading comments). `name` in the header is redundant with the stem but makes a renamed file a loud error instead of a silent shadow.

**Alternatives rejected**:
- YAML front matter — needs a YAML dependency, and jmdb has none.
- Filename-only metadata (`pg_x_heavy_pgstat.sql`) — unreadable past three attributes.
- A separate `.toml` sidecar per recipe — doubles the file count.

## R4 — Read-only validation

**Decision**: A scanner in `recipe_guard.go`: skip leading whitespace/comments, require the first keyword to be `select`, `with`, `table` or `values`, then reject the body if any of `insert, update, delete, merge, into, create, alter, drop, grant, revoke, truncate, copy, call, do, refresh, reindex, vacuum, cluster, comment, security` appears **at any nesting depth** outside strings, dollar-quoted bodies, quoted identifiers and comments; reject a second `;` outside those same contexts. `into` is on the list because `SELECT … INTO new_table` creates a table while looking like a query.

**Rationale**: No SQL parser in the dependency set, and the ones that exist are unusable here (`pg_query_go` needs cgo, jmdb builds with `CGO_ENABLED=0`; vitess parses MySQL). The mutation check must ignore depth: a data-modifying CTE (`WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d`) keeps every keyword inside parentheses, so a depth-0 scan waves it through.

**Where the engine helps, and where it does not**: a connection configured `readonly` wraps every statement in a rolled-back read-only transaction (`jmdb/internal/driver/postgres.go:122-131`, *verified*: `stmtHandle` returns the plain pool handle when `d.readOnly` is false). On a normal connection nothing server-side blocks a write, which is why the scanner is strict at every depth and why it must fail before the statement is sent.

**Known limits** (documented in `skills/jmdb/SKILL.md`): side-effecting functions (`nextval()`, `dblink_exec`) pass the scanner, since a keyword deny-list cannot see through a function call; `SELECT ... FOR UPDATE` and a column literally named `merge` are refused (fail-safe direction, no shipped recipe does either).

**Alternatives rejected**:
- Trust the server only — on a normal (non-`readonly`) connection the server does not refuse a write, so this is no guard at all, and the refusal message would be absent.
- Full parser dependency — cgo, one vendorHash for every tool in the flake, and still blind to function side effects.

## R5 — Preflight (engine, version, extension)

**Decision**: Order: engine (offline, from the resolved connection's driver name) → version floor → required extensions. Version comes from `SHOW server_version_num`; extensions from `SELECT extname FROM pg_extension`. Both go through the existing `driver.Query`, so `driver.Driver` is unchanged. `min_version`/`requires` are rejected at load unless the engine list is exactly `postgres`, so SQLite and ClickHouse never reach the version probe.

**Rationale**: Adding `ServerVersion()` and `Extensions()` to `driver.Driver` means three implementations plus mocks for two PostgreSQL-only probes (*verified*: interface at `jmdb/internal/driver/driver.go:55` has neither). One query each is cheaper and cannot regress the other drivers.

**Alternatives rejected**:
- Extend `driver.Driver` — three implementations, three test doubles, no gain.
- Optional interface — same work, plus a type assertion at every call site.
- Parse the version from `SELECT version()` text — fragile string parsing; `server_version_num` is an integer since 8.2.

## R6 — CLI surface

**Decision**: `jmdb recipe list` (`--json`, `--pretty`, `--engine`), `jmdb recipe show <name>`, `jmdb recipe run <name>` (`-f csv|tsv|json|jsonl`, `--pretty`, `--limit`, default 20). List and show need no connection. Run reuses `queryOptions` and `renderResult` (*verified*: `jmdb/internal/cli/query.go:59,120`).

**Rationale**: One family, three verbs, existing formatting flags. `list`/`show` must work offline so an agent can read a recipe before choosing a connection.

**Alternatives rejected**:
- `jmdb recipe <name>` as the run verb — collides with the subcommands.
- Separate top-level `recipes` command plus `recipe run` — two entry points for one namespace.
- Reusing `q` with `--recipe` — recovers the feature, destroys the discoverability the spec requires.

## R7 — `audit` stays

**Decision**: `jmdb audit` keeps its Go implementation and output (`no_pk:`, `empty:`, `no_index:`, `phantom_fk:`, `ok:no issues found`) (*verified*: `jmdb/internal/cli/analytics.go:529-610`).

**Rationale**: Audit is engine-agnostic driver introspection that works on sqlite, PostgreSQL and ClickHouse. Expressing it as recipes needs three SQL dialects, twelve files, and live engines that CI does not run (`make test` blanks `JMDB_TEST_*`, *verified*). Recipes cover PostgreSQL-specific checks, audit covers portable structure; they overlap on `no_pk` only, and a duplicated recipe would be a second implementation of the same finding.

**Alternatives rejected**:
- Port audit to recipes for all three engines — cost above, zero user-visible gain.
- Port audit to PostgreSQL recipes only — splits one command across two mechanisms.
- Keep `check_all_tables_have_pk.sql` as `pg_missing_pk` — duplicates the `no_pk:` finding.

## R8 — Catalog curation

**Decision**: Ship 17 curated recipes, rewritten for agents: ≤4 lowercase snake_case columns, one row per finding, explicit `ORDER BY`, `LIMIT` where a ranking is implied.

| Recipe | From upstream | Notes |
| --- | --- | --- |
| `pg_strange_fk` | `check_strange_fk.sql` | child, child_type, parent, parent_type |
| `pg_config_drift` | `check_config.sql` | name, setting, source, pending_restart; drops the `rpad` alignment and `(*)`/`(c)`/`!!!` markers |
| `pg_redundant_indexes` | `redundant_indexes.sql` | index, covered_by, size |
| `pg_indexes_with_nulls` | `indexes_with_nulls.sql` | index, column, null_frac |
| `pg_low_used_indexes` | `low_used_indexes.sql` | index, scans, writes, size |
| `pg_index_bloat` | `index_bloat.sql` | requires `pgstattuple`, cost heavy; the `\prompt` becomes a literal threshold |
| `pg_table_bloat` | `table_bloat_approx.sql` | requires `pgstattuple`, cost heavy |
| `pg_blocking` | `locktree.sql` | blocked_pid, blocking_pid, wait, query; replaces the ASCII tree with `pg_blocking_pids` |
| `pg_index_progress` | `indexing_progress.sql` | min_version 120000 |
| `pg_vacuum_progress` | `vacuum_progress.sql` | min_version 90600 |
| `pg_long_activity` | `db_activity9.6.sql` | pid, state, age, query |
| `pg_partial_index_candidates` | `index_candidates_to_partial.sql` | table, column, rows |
| `pg_write_activity` | `table_write_activity.sql` | table, writes, hot_rate, fillfactor |
| `pg_seq_scans` | `seq_scan_tables.sql` | table, seq_scans, rows_read |
| `pg_replication` | `replication_pretty.sql` | client, state, lag_bytes; uses `pg_current_wal_lsn` (the `xlog` functions are gone in PG10+) |
| `pg_statements` | `query_stat_time.sql` | requires `pg_stat_statements`; query, calls, total_ms, avg_ms; LIMIT 20 |
| `pg_top_tables` | `top_tables.sql` | table, size |

**Rationale**: Verified verdicts per upstream file (two independent analyses of all 49 files). The `check_*` names look like the natural catalog but most are site-specific.

**Dropped, with reasons**: `83compat.sql` (rewrites system catalogs), `amcheck_indexes.sql` (creates an extension, one `bt_index_check` per index, not one statement), `create_*`/`set_*`/`generate_drop_items`/`sync_tablespaces`/`reindex_non_btree_indexes`/`vacuum_truncate_speedup` (mutating or DDL-emitting), `check_missing_grants.sql` (hardcoded `role_ro`/`role_rw`, full ACL dump), `check_are_all_subscribed.sql` (Slony only), `check_uniq_indexes.sql` (confused semantics: only unique indexes over all-NOT-NULL columns), `check_all_tables_have_pk.sql` (duplicate of `audit`), `versions_check.sql` (hardcoded 11.4/10.9, Russian prose), `low_used_indexes_with_replica.sql` (`replica_fdw` server), `table_bloat_approx12.sql` (duplicate math of `pg_table_bloat`), `index_candidates_from_ssd`/`to_ssd`/`table_candidates_from_ssd`/`to_ssd` (hardcoded `ssd` tablespace), `db_activity.sql`/`db_activity9.2.sql` (version forks of `pg_long_activity`), `query_stat_counts`/`cpu_time`/`io_time`/`rows`/`total_single_db` (variants of `pg_statements`), `master_wal_position`/`slave_wal_position` (subsumed by `pg_replication`), `cache_stat`/`dirty_to_read_stat`/`index_disk_activity`/`table_index_write_activity`/`top_databases` (kept out of v1 to bound catalog and test surface; add when asked), `index_candidates_to_deduplicate` (low signal).

**Alternatives rejected**:
- Ship all 49 files — a quarter of them mutate the database, and the rest need rewriting anyway.
- Ship only `check_*` — loses the diagnostics that make the catalog useful and keeps the site-specific ones.

## R9 — Attribution

**Decision**: One `jmdb/internal/cli/recipes/NOTICE` with upstream repository URL, pinned commit and license text; every shipped recipe's `source` header carries `dataegret/pg-utils sql/<file>.sql @<commit>, MIT`, and `recipe show` prints the `source` line.

**Rationale**: Upstream `LICENSE.md` is MIT; MIT requires the notice in distributions. The commit pin makes a later upstream change diffable.

**Alternatives rejected**: A comment header in every file only (notice must accompany the binary), or no attribution (license violation).

## R10 — User recipe directory resolution

**Decision**: Add `lib/config.UserDir(t Tool) (string, error)` returning the XDG (or `~/.config`) config *directory* the tool uses, and build `<dir>/recipes` in jmdb. It reuses the existing `xdgPath`/`homePath` helpers, which are private today *(verified: `lib/config/config.go:161,170`)*.

**Rationale**: jmdb must not reimplement the XDG rule (`$XDG_CONFIG_HOME`, then `~/.config`, `HOME` unset handling). Recipes are the first non-file consumer, so the shared package gains one exported function instead of jmdb copying it.

**Alternatives rejected**: Duplicating the XDG logic in jmdb (two sources of truth), and putting `recipes/` under the project directory only (no user-level catalog).

## R11 — Empty-context and error aggregation

**Decision**: Loading never aborts on one bad file. `loadDir` returns recipes plus a `[]problem`; commands print each problem to stderr as `recipe <path>: <detail>`. `list` and `show` print every healthy recipe and exit with the config code; `run` exits 0 with rows for a healthy recipe no matter what else is broken, and exits with the config code only when the recipe it was asked for is the broken one. A missing directory is not a problem; an unreadable one is one problem.

**Rationale**: Spec FR-005/SC-006. One typo in one team file must not hide the rest of the catalog, and stderr keeps stdout parseable for `--json`.

**Alternatives rejected**: Fail-fast on the first bad file (an agent then sees no catalog at all), or silently skipping bad files (a recipe that "does not exist" for no visible reason).
