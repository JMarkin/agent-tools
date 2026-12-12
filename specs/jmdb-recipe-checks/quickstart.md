# Quickstart: jmdb SQL Recipes

**Feature**: `specs/jmdb-recipe-checks` | **Date**: 2025-12-04

Manual verification after implementation. Nothing here is a test suite; the suite lives in `tasks.md`.

## 1. Shipped catalog works offline

```bash
jmdb recipe list
jmdb recipe list --json | jq 'length'          # 17
jmdb recipe show pg_strange_fk                  # header + SQL, no database needed
jmdb recipe show nope; echo $?                  # 4
```

Expect: no connection, no keyring prompt, no config file required.

## 2. Run against a real PostgreSQL

```bash
jmdb connect pg 'postgresql://jmdb:jmdb@127.0.0.1:55432/shop'
jmdb recipe run pg_strange_fk
jmdb recipe run pg_seq_scans -f json --limit 5
jmdb recipe run pg_table_bloat                 # refuses if pgstattuple is missing
```

Expect: rows in the same formats `jmdb q` produces; the bloat recipe refuses with `requires extension pgstattuple (not installed); CREATE EXTENSION pgstattuple;` and exit 2.

## 3. Engine gate

```bash
jmdb connect lite "sqlite:///tmp/shop.db"
jmdb recipe run pg_statements; echo $?          # 2, needs engines postgres
```

Expect: refusal before any connection is opened.

## 4. Add a house recipe

```bash
mkdir -p .jmdb/recipes
cat > .jmdb/recipes/tenant_missing_index.sql <<'SQL'
-- name: tenant_missing_index
-- engines: postgres
-- description: tenant tables missing the tenant_id index
-- tags: tenant,index
SELECT c.relname AS relation
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public' AND c.relname LIKE 'tenant_%'
ORDER BY 1 LIMIT 100;
SQL

jmdb recipe list | grep tenant_missing_index
jmdb recipe run tenant_missing_index
```

## 5. Shadow a shipped recipe

```bash
cp .jmdb/recipes/tenant_missing_index.sql .jmdb/recipes/pg_strange_fk.sql
sed -i 's/^-- name: .*/-- name: pg_strange_fk/' .jmdb/recipes/pg_strange_fk.sql
jmdb recipe list | grep pg_strange_fk            # origin=project, overrides=shipped
jmdb recipe run pg_strange_fk                    # note:... on stderr
jmdb recipe show pg_strange_fk                   # the project file, verbatim
```

## 6. Broken files do not break the catalog

```bash
printf -- '-- name: broken\n-- engines: postgres\nSELECT 1;\nSELECT 2;\n' > .jmdb/recipes/broken.sql
jmdb recipe list; echo $?                        # still lists everything, exits non-zero
rm .jmdb/recipes/broken.sql .jmdb/recipes/pg_strange_fk.sql
```

## 7. Automated gates

```bash
make lint
make test
make jmdb-integration    # needs docker compose: live PostgreSQL catalog run
nix build .#jmdb
```
