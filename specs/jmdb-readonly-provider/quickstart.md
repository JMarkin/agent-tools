# Quickstart: validating read-only connections

Runnable checks that prove the feature end-to-end. Contracts behind each expected output:
[contracts/config-schema.md](./contracts/config-schema.md), [contracts/cli-output.md](./contracts/cli-output.md).

## Prerequisites

```bash
cd /projects/jmarkin/agent-tools
direnv allow          # or: nix develop
make build            # bin/jmdb
export PATH="$PWD/bin:$PATH"
export JMDB_CONFIG=$(mktemp -d)/connections.json   # keep the real config untouched
```

For live checks: `make jmdb-integration` (or `cd jmdb && make up`) and

```bash
export JMDB_TEST_PG_URL='postgresql://jmdb:jmdb@localhost:55432/jmdb'
export JMDB_TEST_CH_URL='clickhouse://default:@localhost:59000/default'
```

## 1. Config round-trip (no database)

```bash
jmdb connect 'sqlite:///tmp/seed.db' --as plain
jmdb connect 'sqlite:///tmp/seed.db' --as guarded --readonly
grep -c readonly "$JMDB_CONFIG"        # expect 1
jmdb connect 'sqlite:///tmp/seed.db' --as plain2
grep -c readonly "$JMDB_CONFIG"        # expect 1 — a plain save adds no key
```

Pass: exactly one entry carries `"readonly": true`; saving a writable connection writes no key.
## 2. Visibility

```bash
jmdb use guarded && jmdb status        # expect: guarded|sqlite|...|readonly
jmdb use plain   && jmdb status        # expect: plain|sqlite|...   (three fields, unchanged)
```

## 3. SQLite refusal

```bash
sqlite3 /tmp/seed.db 'CREATE TABLE t(id INTEGER PRIMARY KEY, v TEXT);'
jmdb q 'SELECT count(*) FROM t'        # succeeds on the read-only connection
jmdb exec 'INSERT INTO t(v) VALUES ("x")'
echo "exit=$?"                         # expect 12
sqlite3 /tmp/seed.db 'SELECT count(*) FROM t'   # still 0 rows
```

Expected stderr:

```text
error:sql_error|connection "guarded" is read-only by configuration in "/tmp/.../connections.json"
  > attempt to write a readonly database (SQLITE_READONLY)
```

Escape attempt — the pragma must not be able to open the file for writing:

```bash
printf 'PRAGMA query_only=OFF;\nINSERT INTO t(v) VALUES ("y");\n' > /tmp/esc.sql
jmdb exec-file /tmp/esc.sql             # expect exit 12 on the INSERT
sqlite3 /tmp/seed.db 'SELECT count(*) FROM t'   # still 0
```

A read-only connection to a path that does not exist must fail rather than create it:

```bash
jmdb connect 'sqlite:///tmp/does-not-exist.db' --as missing --readonly
jmdb use missing && jmdb q 'SELECT 1'   # expect exit 13, error:conn_error|…
ls /tmp/does-not-exist.db               # expect: no such file
```

Then the schema/metadata commands must still work on `guarded`: `jmdb tables`, `jmdb schema t`,
`jmdb describe t`, `jmdb indexes t`, `jmdb fks t`, `jmdb explain 'SELECT * FROM t'`.

## 4. PostgreSQL refusal

```bash
jmdb connect "$JMDB_TEST_PG_URL" --as pg --readonly
jmdb q 'SELECT 1'                      # succeeds
jmdb exec 'CREATE TABLE ro_probe(x int)'   # fails, exit 12, stderr names 25006
jmdb exec 'INSERT INTO users(name) VALUES ($$x$$)'   # fails on a real table
```

Pass: `psql "$JMDB_TEST_PG_URL" -c '\dt ro_probe'` reports the table does not exist, and a control
connection (`jmdb connect "$JMDB_TEST_PG_URL" --as pg_rw`) can still write — proving the refusal is the
policy, not a broken URL.

Escape attempt — lowering the session GUC must not help:

```bash
printf 'SET default_transaction_read_only = off;\nINSERT INTO users(name) VALUES ($$y$$);\n' > /tmp/esc.sql
jmdb exec-file /tmp/esc.sql            # the SET succeeds, the INSERT is refused, exit 12
```

Stated limit, verify it is what the contract says: session state does not carry across statements on a
read-only connection.

```bash
printf 'SET search_path = pg_catalog;\nSELECT 1;\n' > /tmp/session.sql
jmdb exec-file /tmp/session.sql        # both succeed, but the SET did not affect the SELECT
jmdb explain 'SELECT 1 FROM users'     # runs in a read-only transaction too, plan is printed
```

## 5. ClickHouse refusal

```bash
jmdb connect "$JMDB_TEST_CH_URL" --as ch --readonly
jmdb q 'SELECT 1'                      # succeeds
jmdb exec 'CREATE TABLE ro_probe (x Int32) ENGINE = Memory'   # expect exit 12, code 164
jmdb exec 'SET readonly = 0'           # if this succeeds, re-run the CREATE: it must still be refused
```

If the handshake itself fails, the server or proxy rejected the `readonly` setting — see the risk note
in [plan.md](./plan.md); the documented fallback is a read-only user on the server. If `SET readonly = 0`
does make the connection writable, that is the one engine where the setting is insufficient: record it in
[research.md](./research.md) R5 and require a read-only server user in the docs before release.

## 6. Multi-statement scripts

```bash
printf 'SELECT 1;\nINSERT INTO t(v) VALUES ("y");\nSELECT 2;\n' > /tmp/probe.sql
jmdb exec-file /tmp/probe.sql          # stops at the INSERT, exit 12
sqlite3 /tmp/seed.db 'SELECT count(*) FROM t'   # unchanged
```

## 7. Env-resolved connection

```bash
JMDB_URL='sqlite:///tmp/seed.db' jmdb exec 'INSERT INTO t(v) VALUES ("z")'   # succeeds: env URL has no entry
jmdb use guarded
jmdb exec --help | grep -i readonly    # nothing: no per-invocation escape hatch
jmdb connect --help | grep -i readonly # the flag exists only where a connection is saved
```

## 8. Automated suites

```bash
make jmdb-test                          # unit tests, live vars blanked
JMDB_TEST_PG_URL=... JMDB_TEST_CH_URL=... JMDB_TEST_SQLITE_PATH=... \
  go test ./jmdb/... -count=1 -p 1      # live matrix
make lint                               # gofmt -l, go vet, golangci-lint
```

## Reference

- Field, transitions and invariants: [data-model.md](./data-model.md)
- Why each engine uses the mechanism it does: [research.md](./research.md) R3–R5
- Agent-facing doc to update: `skills/jmdb/SKILL.md` (flag, refusal shape, `status` field, `JMDB_URL` caveat)
