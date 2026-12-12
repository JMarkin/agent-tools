# Contract: recipe file format

**Feature**: `specs/jmdb-recipe-checks` | **Date**: 2025-12-04

A recipe is one `*.sql` file: a comment header, then exactly one read-only statement. The file stem is the recipe name.

## Header

Every line of the header starts with `--` and matches `-- key: value`. The header ends at the last leading `--` line before the first non-comment line. Blank lines inside the header are allowed and ignored. `key` is lowercase ASCII with `_` as the only separator. `value` is trimmed of surrounding spaces and tabs.

| Key | Required | Repeatable | Value |
| --- | --- | --- | --- |
| `name` | yes | no | `^[a-z][a-z0-9_]*$`, must equal the file stem |
| `engines` | yes | no | comma list of `postgres`, `sqlite`, `clickhouse` |
| `description` | yes | no | one line, ≤100 chars, no trailing period |
| `min_version` | no | no | integer `server_version_num` (`120000` = 12.0); only with `engines: postgres` |
| `requires` | no | no | comma list of PostgreSQL extension names; only with `engines: postgres` |
| `cost` | no | no | `light` \| `medium` \| `heavy`, default `light` |
| `source` | no | no | provenance line; required for shipped recipes (`dataegret/pg-utils sql/<file>.sql @<sha>, MIT`) |
| `tags` | no | no | comma list, free-form, informational in v1 |

**Errors** (each one drops the file, never the catalog):

```text
recipe .jmdb/recipes/pg_seq.sql: line 4: unknown key "min-version" (want one of cost, description, engines, min_version, name, requires, source, tags)
recipe .jmdb/recipes/pg_seq.sql: line 2: name "pg_seq" does not match file name "pg_sequential"
recipe .jmdb/recipes/x.sql: missing required key "description"
recipe .jmdb/recipes/x.sql: line 6: min_version needs engines: postgres
recipe .jmdb/recipes/x.sql: line 7: requires needs engines: postgres
recipe .jmdb/recipes/x.sql: line 3: cost "fast" is not one of light, medium, heavy
recipe .jmdb/recipes/x.sql: line 5: duplicate key "description"
```

## Body

- Exactly one statement. A trailing `;` is allowed and ignored; a second `;` outside a string, dollar-quoted body, quoted identifier or comment is an error.
- The first keyword, after leading comments and whitespace, must be one of `SELECT`, `WITH`, `TABLE`, `VALUES`.
- Any of `insert, update, delete, merge, into, create, alter, drop, grant, revoke, truncate, copy, call, do, refresh, reindex, vacuum, cluster, comment, security` outside those same regions is an error, **at any nesting depth**. `SELECT … INTO new_table` is refused because it creates a table; `WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d` is refused because its keyword sits one parenthesis deep, which is exactly the case a depth-0 scan misses. A column named `merge` inside a `SELECT` list is refused too; the deny-list errs on the safe side because a normal connection has no server-side write guard.
- No parameters, no variables, no `\` meta-commands. A body containing a psql meta-command, a bind placeholder (`$1`, `$2` …) or a psql variable `:name` outside a `::` cast is refused. Dollar-quoting (`$$ … $$`, `$tag$ … $tag$`) stays legal, so the placeholder rule is `$` followed by a digit, not `$` alone.

**Known limits** (documented in `skills/jmdb/SKILL.md`): side-effecting functions such as `nextval()` or `dblink_exec()` pass the scanner, because the check is statement-level and cannot see inside a function call; FR-006 scopes the guarantee to that. A connection configured `readonly` additionally wraps every statement in a rolled-back read-only transaction; on a normal connection nothing server-side blocks a write, so the scanner is the only pre-execution guard.

## Example — a shipped recipe

```sql
-- name: pg_strange_fk
-- engines: postgres
-- description: Foreign keys whose column types differ from their target column
-- cost: light
-- source: dataegret/pg-utils sql/check_strange_fk.sql @dc2abfe, MIT

SELECT
    con.conrelid::regclass::text || '.' || child.attname AS child,
    child_typ.typname AS child_type,
    con.confrelid::regclass::text || '.' || parent.attname AS parent,
    parent_typ.typname AS parent_type
FROM pg_catalog.pg_constraint con
JOIN pg_catalog.pg_attribute child ON child.attrelid = con.conrelid AND child.attnum = con.conkey[1]
JOIN pg_catalog.pg_attribute parent ON parent.attrelid = con.confrelid AND parent.attnum = con.confkey[1]
JOIN pg_catalog.pg_type child_typ ON child_typ.oid = child.atttypid
JOIN pg_catalog.pg_type parent_typ ON parent_typ.oid = parent.atttypid
WHERE con.contype = 'f' AND child.atttypid <> parent.atttypid
ORDER BY 1, 3;
```

## Example — a user recipe in `./.jmdb/recipes/`

```sql
-- name: tenant_missing_index
-- engines: postgres
-- description: tenant tables missing the tenant_id index
-- tags: tenant,index

SELECT c.relname AS relation
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public'
  AND c.relkind = 'r'
  AND c.relname LIKE 'tenant_%'
  AND NOT EXISTS (
      SELECT 1 FROM pg_catalog.pg_index i
      WHERE i.indrelid = c.oid AND i.indisvalid
  )
ORDER BY 1
LIMIT 100;
```

## Directory rules

- `<user config dir>/recipes/` — user level. The directory is `$XDG_CONFIG_HOME/jmdb` when set, else `~/.config/jmdb`.
- `./.jmdb/recipes/` — project level, resolved from the working directory exactly like `./.jmdb/config.toml`.
- Missing directory: not an error. Unreadable directory: one problem naming the path. Subdirectories and non-`.sql` files: skipped silently.
- Precedence: shipped < user < project. A name defined twice inside one directory drops both files with one problem.
