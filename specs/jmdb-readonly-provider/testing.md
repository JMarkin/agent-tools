# Testing: per-connection read-only providers in jmdb (jmdb-readonly-provider)

**Spec**: [spec.md](./spec.md) — `specs/jmdb-readonly-provider`
**Date**: 2026-12-03
**Feature flag**: `[NO FLAG]` — the behaviour is gated by the optional `"readonly": true` field of one saved
connection. Nothing to switch on; the scenarios below set the field themselves.

Every command in this file was run against `HEAD` with the compose stack of `jmdb/docker-compose.yml` up.
Expected output is copied from those runs. `jmdb sample` takes the row count as a positional argument
(`jmdb sample users 2`), not `-n`.

## What changed

A saved connection can be marked read-only. On such a connection `jmdb` still reads: `q`, `tables`,
`schema`, `describe`, `indexes`, `fks`, `count`, `sample`, `explain`, `audit`, `diff`, `erd` print exactly
what they print on a normal connection. Any statement that would change data or schema is refused by the
database itself, before anything is written, with one error line naming the connection and the config file
that marks it, then a second line with the database's own message. `jmdb status` shows a fourth field
`readonly` for such a connection and nothing changes for the others.

## Prerequisites

```bash
cd /projects/jmarkin/agent-tools
direnv allow                 # or: nix develop  (go, golangci-lint, sqlite3)
make build                   # produces bin/jmdb
export PATH="$PWD/bin:$PATH"

# never test against the real config
export JMDB_CONFIG="$(mktemp -d)/connections.json"
```

Live engines (PostgreSQL and ClickHouse scenarios):

```bash
cd jmdb && make up && cd ..          # docker compose up -d --wait
```

The stack seeds `shop` in both engines (`jmdb/testdata/seed/*.sql`) and writes a seeded SQLite file to
`jmdb/testdata/sqlite/shop.db`. Seed contents used below: tables `orders` and `users`, `users` has 4 rows.

The three variables the automated suites read (`jmdb/Makefile:6-8`):

```bash
export JMDB_TEST_PG_URL='postgresql://jmdb:jmdb@127.0.0.1:55432/shop'
export JMDB_TEST_CH_URL='clickhouse://jmdb:jmdb@127.0.0.1:19000/shop'
export JMDB_TEST_SQLITE_PATH="$PWD/jmdb/testdata/sqlite/shop.db"
```

With `make up` finished, everything is ready; run `cd jmdb && make down` at the end.

## Scenario 1: the flag is saved and survives

1. `jmdb connect 'sqlite:///tmp/seed.db' --as plain` — first copy the seed file: `cp jmdb/testdata/sqlite/shop.db /tmp/seed.db`
2. `jmdb connect 'sqlite:///tmp/seed.db' --as guarded --readonly`
3. `grep -c readonly "$JMDB_CONFIG"`
4. `jmdb connect 'sqlite:///tmp/seed.db' --as plain2`
5. `grep -c readonly "$JMDB_CONFIG"`
6. `jmdb connect 'sqlite:///tmp/seed.db' --as guarded` (re-connect without the flag)
7. `grep -c readonly "$JMDB_CONFIG"`
8. `jmdb connect 'sqlite:///tmp/seed.db' --as guarded --readonly=false`
9. `grep -c readonly "$JMDB_CONFIG"`

**Expected**: step 1 prints `connected:plain`, step 2 `connected:guarded`; step 3 prints `1` — only the
`guarded` entry carries `"readonly": true`; step 5 still `1` (a plain save writes no key); step 7 still `1`
(a plain re-connect keeps the stored protection); step 9 prints `0` (the flag was cleared). Exit code is 0
throughout.

10. Restore protection for the next scenarios: `jmdb connect 'sqlite:///tmp/seed.db' --as guarded --readonly`

## Scenario 2: `status` shows the flag, and only there

1. `jmdb use guarded`
2. `jmdb status`
3. `jmdb use plain`
4. `jmdb status`
5. `JMDB_URL='sqlite:///tmp/seed.db' jmdb status`

**Expected**:

```text
guarded|sqlite|sqlite:///tmp/seed.db|readonly
plain|sqlite|sqlite:///tmp/seed.db
env|sqlite|sqlite:///tmp/seed.db
```

Four fields only for the protected alias: the writable line is byte-identical to the pre-feature format, and
a connection picked through `JMDB_URL` is never marked (it has no config entry). Passwords are rendered
`***` in a postgres URL.

## Scenario 3: SQLite refuses writes

1. `jmdb use guarded`
2. `jmdb q 'SELECT count(*) FROM users'`
3. `jmdb exec "INSERT INTO users(id, name, email, role) VALUES (99, 'x', 'x@x', 'user')"`
4. `echo $?`
5. `jmdb q 'SELECT count(*) FROM users'`

**Expected**: step 2 prints `count(*)` then `4`, exit 0. Step 3 prints exactly two lines on stderr and
nothing on stdout:

```text
error:sql_error|connection "guarded" is read-only by configuration in "/tmp/…/connections.json"
  > attempt to write a readonly database (8)
```

Step 4 prints `12`. Step 5 still prints `4`.

6. Same for schema changes: `jmdb exec 'CREATE TABLE probe(x int)'` → refused with the same two lines, exit 12.
7. `jmdb tables` → still `orders` and `users`.

## Scenario 4: SQLite escape attempts

1. A statement cannot lift the protection:

```bash
printf 'PRAGMA query_only=OFF;\nINSERT INTO users(id, name, email, role) VALUES (98, "y", "y@y", "user");\n' > /tmp/esc-sqlite.sql
jmdb exec-file /tmp/esc-sqlite.sql; echo "exit=$?"
jmdb q 'SELECT count(*) FROM users'
```

**Expected**: the same two-line refusal (`attempt to write a readonly database (8)`), `exit=12`, count still
`4`. The `PRAGMA` itself succeeds — it just does not open the file for writing.

2. A read-only connection must not create a file:

```bash
jmdb connect 'sqlite:///tmp/does-not-exist.db' --as missing --readonly; echo "exit=$?"
ls /tmp/does-not-exist.db
```

**Expected**: `error:conn_error|enable sqlite foreign keys: unable to open database file (14)`, `exit=13`,
and `ls` reports `No such file or directory`.

## Scenario 5: PostgreSQL refuses writes

1. `jmdb connect "$JMDB_TEST_PG_URL" --as pg --readonly`
2. `jmdb use pg && jmdb status` → `pg|postgres|postgresql://jmdb:***@127.0.0.1:55432/shop|readonly`
3. `jmdb q 'SELECT 1'` → column `?column?`, row `1`, exit 0
4. `jmdb exec 'CREATE TABLE ro_probe(x int)'`

**Expected** for step 4, exit 12, nothing on stdout:

```text
error:sql_error|connection "pg" is read-only by configuration in "/tmp/…/connections.json"
  > ERROR: cannot execute CREATE TABLE in a read-only transaction (SQLSTATE 25006)
```

5. `jmdb exec "INSERT INTO users(name) VALUES ('x')"` → same shape, `cannot execute INSERT … (SQLSTATE 25006)`
6. `jmdb explain 'SELECT 1 FROM users'` → a plan is printed (`Seq Scan on users  (cost=…`), exit 0: `explain`
   runs inside the same read-only transaction and must keep working.
7. Control: `jmdb connect "$JMDB_TEST_PG_URL" --as pg_rw`, `jmdb use pg_rw`,
   `jmdb exec 'CREATE TABLE rw_probe(x int)'` then `jmdb exec 'DROP TABLE rw_probe'` → both print
   `affected:0`, proving the refusal is the policy, not a broken URL. Clean up anything you created this way.

## Scenario 6: PostgreSQL escape attempt

```bash
printf "SET default_transaction_read_only = off;\nINSERT INTO users(name) VALUES ('y');\n" > /tmp/esc-pg.sql
jmdb use pg
jmdb exec-file /tmp/esc-pg.sql; echo "exit=$?"
```

**Expected**: the `SET` succeeds (it is a valid statement), the `INSERT` is refused — `exit=12`, second line
`  > ERROR: cannot execute INSERT in a read-only transaction (SQLSTATE 25006)`. Every statement runs in its
own transaction, so a preceding `SET` cannot reach the next one.

## Scenario 7: the two documented limits

1. **No session state on a read-only Postgres connection.**

```bash
printf 'SET search_path = pg_catalog;\nSELECT count(*) FROM users;\n' > /tmp/sp.sql
jmdb use pg     && jmdb q --file /tmp/sp.sql --limit 0; echo "exit=$?"
jmdb use pg_rw  && jmdb q --file /tmp/sp.sql --limit 0; echo "exit=$?"
```

**Expected**: on the read-only alias the run succeeds — `count` / `4`, exit 0, because the `SET` was rolled
back. On the writable alias the same script fails: `error:not_found|ERROR: relation "users" does not exist
(SQLSTATE 42P01)`, exit 4. The inversion is the documented cost of the unliftable transaction; a *syntax*,
`not_found` or permission error stays single-line with no read-only line, which is the other half of the
contract.

2. **SQLite `ATTACH` is not covered.** The attached file only becomes writable once `query_only` is lifted,
   so the whole sequence has to run in one invocation:

```bash
python3 -c "import sqlite3;c=sqlite3.connect('/tmp/att.db');c.execute('create table t(x int)');c.commit()"
printf "PRAGMA query_only = OFF;\nATTACH '/tmp/att.db' AS o;\nINSERT INTO o.t(x) VALUES (1);\n" > /tmp/att.sql
jmdb use guarded
jmdb exec-file /tmp/att.sql; echo "exit=$?"
python3 -c "import sqlite3;print(sqlite3.connect('/tmp/att.db').execute('select count(*) from t').fetchall())"
jmdb exec "INSERT INTO users(id, name, email, role) VALUES (97, 'z', 'z@z', 'user')"; echo "exit=$?"
```

**Expected**: the script prints `affected:1` and exits 0 — the attached database is not protected. The
python line shows `[(1,)]`. The last command writes to the *main* file and is still refused with
`attempt to write a readonly database (8)`, exit 12: `mode=ro` protects the file named in the URL and nothing
else. This limit is documented, not a bug.

## Scenario 8: ClickHouse refuses writes

1. `jmdb connect "$JMDB_TEST_CH_URL" --as ch --readonly`
2. `jmdb use ch && jmdb q 'SELECT 1'` → `1` / `1`, exit 0
3. `jmdb exec 'CREATE TABLE ro_probe (x Int32) ENGINE = Memory'`

**Expected**, exit 12:

```text
error:sql_error|connection "ch" is read-only by configuration in "/tmp/…/connections.json"
  > code: 164, message: jmdb: Cannot execute query in readonly mode
```

4. `jmdb exec 'SET readonly = 0'` → refused, exit 12, second line
   `  > code: 164, message: Cannot modify 'readonly' setting in readonly mode`
5. `jmdb exec "INSERT INTO users(name) VALUES ('y')"` → still refused with code 164.
6. `jmdb tables` → the table list is printed, reads are unaffected.
7. If the handshake itself fails at step 1, the server or a proxy rejected the `readonly` setting — that is
   the risk noted in [plan.md](./plan.md); record the server version and put a read-only server user in
   front of the connection instead.

## Scenario 9: multi-statement runs stop at the write

1. `exec-file` (splits on `;`):

```bash
printf "SELECT name FROM users WHERE id = 1;\nINSERT INTO users(id, name, email, role) VALUES (96, 'w', 'w@w', 'user');\nSELECT 'after' AS marker;\n" > /tmp/probe.sql
jmdb use guarded
jmdb exec-file /tmp/probe.sql; echo "exit=$?"
jmdb count users
```

**Expected**: `exit=12`, the two-line refusal on stderr, no `affected:` line (it is printed only after every
statement succeeded), and `count users` unchanged.

2. `q --file` prints the rows of the earlier statements, then stops:

```bash
jmdb q --file /tmp/probe.sql --limit 0; echo "exit=$?"
```

**Expected**: stdout holds `name` / `Alice` for the first statement, then the two-line refusal on stderr,
`exit=12`. `--limit 0` is required here: without it `q` appends `LIMIT` to the write statement and the user
sees `SQL logic error: near "LIMIT": syntax error (1)` instead of the refusal. Note also that a `;` inside a
plain `jmdb q 'a; b'` argument is *not* split — pass scripts with `--file`/`-f -` or `exec-file`.

## Scenario 10: no bypass, and the env connection

1. `jmdb exec --help | grep -i readonly` → no output (exit 1 from `grep`): there is no per-invocation escape.
2. `jmdb connect --help | grep -i readonly` → `      --readonly    Open this connection read-only`
3. `JMDB_URL='sqlite:///tmp/seed.db' jmdb exec "INSERT INTO users(id, name, email, role) VALUES (95, 'e', 'e@e', 'user')"` →
   `affected:1`, exit 0: an env-selected connection has no config entry, so it is never read-only. This is
   documented behaviour, not a bypass of a protected alias.
4. `jmdb use guarded` afterwards and repeat step 3 without `JMDB_URL` → refused, exit 12.

## Scenario 11: reads are unchanged

On `guarded`, run and compare with the same commands on `plain`:

```bash
jmdb tables
jmdb schema users
jmdb describe users
jmdb indexes users
jmdb fks orders
jmdb count users
jmdb sample users 2
jmdb explain 'SELECT * FROM users'
jmdb q 'SELECT id, name FROM users ORDER BY id' -f json --pretty
```

**Expected**: identical output on both aliases, exit 0, nothing on stderr. Sample rows are random, so
compare only the header line for `sample`. `-f json` is limited to one statement; use `-f jsonl` for scripts.

## Automated suites

```bash
make jmdb-test            # = make -C jmdb test: unit tests, live variables blanked, no docker needed
make jmdb-integration     # = make -C jmdb test-integration: live matrix, -p 1, needs the compose stack
make jmdb-lint            # = make -C jmdb lint: gofmt -l, go vet, golangci-lint
```

With the stack up, the two changed non-wiring packages measured `internal/store` 82.6 % and
`internal/driver` 83.8 % statements (`go test ./jmdb/internal/store/... ./jmdb/internal/driver/... -cover`
under the three `JMDB_TEST_*` variables). Without the live variables the driver package drops to 51.3 %
because its live half is skipped — that is expected, not a regression.

## Regression

- Writable connections: `status` must print exactly three fields, `q`/`tables`/`schema` byte-identical to
  the pre-feature output, writes must succeed (`jmdb connect <url> --as rw`, then
  `jmdb exec "INSERT …"` → `affected:1`).
- An existing `connections.json` created before the feature must load and re-save without gaining a
  `readonly` key; open a connection and run any command against it.
- `connect` to an unreachable URL must still fail with `error:conn_error|…` and exit 13.
- `diff --from a --to b`, `audit`, `erd`, `complete` (shell completion of table names) must keep working on
  both writable and read-only aliases.
- Postgres `explain` and `sample` on a read-only alias: both must return output, not a refusal.
