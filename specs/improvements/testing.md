# Testing: improvement batch for the agent CLIs

**Scope**: `specs/improvements/spec.md` — eight user stories, one batch
**Branch**: `feat/improvements`
**Date**: 2026-12-03
**Feature flag**: `[NO FLAG]` — the monorepo has no feature-flag mechanism; every slice is live once the binary is built. Nothing to enable, nothing to switch off.

Source of truth for the steps below is [`quickstart.md`](./quickstart.md), with three corrections needed to make its commands runnable (they are used in the working form here):

| quickstart says | works as | why |
| --- | --- | --- |
| `jmdb connect "sqlite:/tmp/qs.db" --alias qs` | `bin/jmdb connect "sqlite:///tmp/qs.db" --as qs` | the flag is `--as` (`jmdb/internal/cli/meta.go:40`); a sqlite URL needs the triple slash, the single-slash form fails with `error:conn_error\|enable sqlite foreign keys: unable to open database file (14)` |
| `JMMMAIL_* endpoint env set` | `JMMMAIL_*` | the real prefix is `JMMMAIL` (`jmmail/internal/config/config.go:28`) |

## What changed

- `jmdb` gains `find`: one command lists the tables, views and columns whose name contains a pattern, instead of dumping the whole schema to look for one name.
- `jmdb exec` accepts SQL from a file or from a pipe (`--file`), so a long or generated statement no longer needs a temporary file.
- `jmmail` gains `conversation`: it prints every cached message of one mail thread, oldest first, without touching the server.
- `jconf` now has tests that point it at a fake server that misbehaves on purpose, so the HTTP rules are checked without a network.
- Nothing an agent already uses changes its output, exit code or flags — with one exception, already documented: `jmdb exec` with no statement at all now fails with `error:usage|requires SQL or --file` (exit code 2).

## Preparation

Run everything from the worktree root (`/projects/jmarkin/wt/improvements`). The host has no `gcc`, so every Go command goes through the dev shell; `make` targets inherit `go` from it.

```bash
nix develop --command make build        # bin/jmdb bin/jget bin/jmmail bin/jconf
nix develop --command make test         # unit suite, live suites skipped on empty vars
nix develop --command make lint         # gofmt, vet, golangci-lint
```

Expected: `make build` creates the four binaries; `make test` ends with `ok` for every package and no `FAIL`; `make lint` prints nothing and exits 0.

Failure it catches: a broken build, a red unit test, or a lint regression anywhere in the batch — run this first, a failure here makes the per-story checks meaningless.

Scratch data for the jmdb scenarios (never point these steps at a real database):

```bash
mkdir -p /tmp/qa && rm -f /tmp/qa/qa.db
```

## Scenario 1 — Find a table or column by name (US1, FR-001…FR-005, FR-032)

```bash
bin/jmdb connect "sqlite:///tmp/qa/qa.db" --as qa
bin/jmdb use qa
bin/jmdb exec "create table orders(id integer primary key, total real)"
bin/jmdb exec "create table order_items(id integer primary key, total int)"
bin/jmdb exec "create view v_orders as select 1 as x"
```

1. Both tables come back for a fragment:

   ```bash
   bin/jmdb find order
   ```

   **Expected**: exit 0 and

   ```
   kind,schema,object,column,type
   table,,order_items,,
   table,,orders,,
   ```

2. A column-only match carries the owning table and the type:

   ```bash
   bin/jmdb find total --columns
   ```

   **Expected**:

   ```
   kind,schema,object,column,type
   column,,order_items,total,INT
   column,,orders,total,REAL
   ```

   (`INT` and `REAL` are the declared types as the engine reports them; the same query on postgres or clickhouse returns that engine's own type names, in the same column.)

3. Tables only, in a machine format:

   ```bash
   bin/jmdb find order --tables -f jsonl
   ```

   **Expected**: two one-line JSON objects, `{"kind":"table","schema":"","object":"order_items",…}` then `{"kind":"table","schema":"","object":"orders",…}`.

   **Failure caught by 1–3**: a search that silently returns columns as if they were tables, a missing owning table or type, a `%`/`_` leaking in as a wildcard, or an engine-specific column order.

4. The two restriction flags are refused together:

   ```bash
   bin/jmdb find order --tables --columns; echo $?
   ```

   **Expected**: `error:usage|--tables and --columns are exclusive`, then `2`.

5. No match is not an error:

   ```bash
   bin/jmdb find zzzz; echo $?          # header row only, exit 0
   bin/jmdb find zzzz -f json           # []
   ```

   **Failure caught by 4–5**: a silent "pick one flag" behaviour, or a non-zero exit for an empty result — both break agent loops that treat a non-zero exit as fatal.

6. Read-only and bounded:

   ```bash
   bin/jmdb find o --tables --limit 1
   ```

   **Expected**: `note:rows 1+ (limit)` on stderr, the header and one row on stdout, exit 0. Run `find` twice against the same file and confirm the `.db` file is unchanged (`sha256sum /tmp/qa/qa.db` before and after).

7. No connection:

   ```bash
   (cd /tmp && /projects/jmarkin/wt/improvements/bin/jmdb find order); echo $?
   ```

   **Expected**: `error:no_conn|no config at .jmdb/connections.json`, exit `3`.

8. Other engines (needs docker): with `JMDB_TEST_PG_URL` and `JMDB_TEST_CH_URL` exported, `nix develop --command make jmdb-integration` runs the live-gated catalog tests; repeat steps 1–2 against those connections and compare columns and meaning. **Failure caught**: an engine whose catalog query classifies a view as a table, or that loses the schema name.

## Scenario 2 — Send a large statement without a temporary file (US2, FR-006…FR-010)

```bash
cat > /tmp/qa/qa.sql <<'SQL'
create table pipeline(id integer primary key, note text);
insert into pipeline(id, note) values (1, 'first'), (2, 'second');
SQL
```

1. A file runs as several statements, one summed count:

   ```bash
   bin/jmdb exec --file /tmp/qa/qa.sql
   ```

   **Expected**: `affected:2` (the two inserts; the `create table` adds zero).

2. Standard input is the same path:

   ```bash
   bin/jmdb exec "drop table pipeline"
   cat /tmp/qa/qa.sql | bin/jmdb exec --file -
   ```

   **Expected**: `affected:2`, identical to step 1. Running the same file twice without the drop fails with `error:sql_error|… table pipeline already exists …` and exit `12` in both forms — that sameness is the point of the step.

3. Inline still works and stays one statement:

   ```bash
   bin/jmdb exec "insert into pipeline(id, note) values (3, 'third')"
   ```

   **Expected**: `affected:1`.

4. The old file command is untouched:

   ```bash
   bin/jmdb exec-file /tmp/qa/qa.sql
   ```

   **Expected**: same output and exit code as `exec --file` for the same file.

5. Refusals, all with exit `2` and no write:

   ```bash
   bin/jmdb exec "select 1" --file /tmp/qa/qa.sql; echo $?   # error:usage|--file and SQL arguments are exclusive
   bin/jmdb exec; echo $?                                    # error:usage|requires SQL or --file
   printf -- "-- only a comment\n" | bin/jmdb exec --file -; echo $?   # error:usage|empty SQL input
   bin/jmdb q "select count(*) from pipeline"                # header `count` and `3`: nothing extra was written
   ```

   **Failure caught by 1–5**: a silent choice between two input sources, a write happening before the refusal, a multi-statement file that only runs its first statement, or a divergence between `exec --file` and `exec-file`.

6. A failure mid-file stops the run and hides the statement:

   ```bash
   printf "insert into pipeline(id, note) values (20, 'ok');\ninsert into pipeline(id, note) values (1, 'duplicate');\ninsert into pipeline(id, note) values (21, 'never');\n" > /tmp/qa/bad.sql
   bin/jmdb exec --file /tmp/qa/bad.sql; echo $?
   bin/jmdb q "select id from pipeline where id in (20, 21)"
   ```

   **Expected**: no `affected` line on stdout, `error:sql_error|…` on stderr with exit `12`, the error text does not echo the statement, and the query returns only `20`.

7. No temporary file appears:

   ```bash
   ls -l "${TMPDIR:-/tmp}" | wc -l    # before
   cat /tmp/qa/qa.sql | bin/jmdb exec --file -
   ls -l "${TMPDIR:-/tmp}" | wc -l    # after: identical count
   ```

## Scenario 3 — Read a whole mail conversation (US3, FR-011…FR-016)

Needs your own account already configured for `jmmail`. Do not paste credentials into a shell, a file or this document.

1. Sync, then pick a message that has at least one reply:

   ```bash
   bin/jmmail sync
   bin/jmmail list --limit 5
   ```

   **Expected**: the usual `status`-style progress on stderr and a list of rows; note the short id (first column) of the middle message of a thread.

2. Ask for its conversation:

   ```bash
   bin/jmmail conversation <short-id>
   ```

   **Expected**: the summary line, then one line per member, oldest first:

   ```
   conversation 3 members, omitted:0, fallback:false, resync_required:false
   <short-id> <folder>  <subject>  <sender>  <YYYY-MM-DDTHH:MM>
   ```

   **Failure caught**: a thread that returns only the requested message, members out of order, or a missing summary line.

3. The same thread from a different member, and in the machine formats:

   ```bash
   bin/jmmail conversation <another-member-short-id>    # identical member list
   bin/jmmail conversation <short-id> -f json           # {"members":N,"omitted":0,"fallback":false,"resync_required":false,"messages":[…]}
   bin/jmmail conversation <short-id> -f jsonl          # one summary record, then one record per member
   bin/jmmail conversation <prefix>                     # a unique prefix resolves like `read`
   ```

4. The cap is honest:

   ```bash
   bin/jmmail conversation <short-id> --limit 1
   ```

   **Expected**: `conversation 1 members, omitted:2` (the count of what was cut, not a silent drop). `--limit 500` clamps to the hard maximum of 100.

5. Offline:

   ```bash
   bin/jmmail conversation <short-id>          # with the network unplugged
   ```

   **Expected**: byte-identical answer to step 2. **Failure caught**: a hidden provider call on the read path.

6. Read-only invariant:

   ```bash
   bin/jmmail list --unread --limit 0 | wc -l   # before
   bin/jmmail conversation <short-id>
   bin/jmmail list --unread --limit 0 | wc -l   # after: identical
   ```

   **Expected**: the unread count does not drop, `conversation` prints no `note:` about a sync, and the cache file's modification time in `${XDG_CACHE_HOME:-$HOME/.cache}/jmmail/` is unchanged. **Failure caught**: a `\Seen` flag reaching the server.

7. Old cache upgrade:

   ```bash
   ls "${XDG_CACHE_HOME:-$HOME/.cache}/jmmail/"
   cp "${XDG_CACHE_HOME:-$HOME/.cache}/jmmail/<account>.db" /tmp/qa/old.db   # a cache written by the previous release
   cp /tmp/qa/old.db "${XDG_CACHE_HOME:-$HOME/.cache}/jmmail/<account>.db"
   bin/jmmail list --limit 1
   bin/jmmail conversation <short-id>
   ```

   **Expected**: `list` answers from the upgraded file (no error, no resync, same message count as before), and `conversation` prints `resync_required:true` for a message whose links are not filled yet, `fallback:true` if only one member can be grouped. After one `bin/jmmail sync` the same command reports `resync_required:false` for the newly grouped mail. **Failure caught**: a migration that drops rows, or one that leaves the old schema in place and breaks every read.

8. Unknown id:

   ```bash
   bin/jmmail conversation zzzzzzz; echo $?    # exit 4
   ```

## Scenario 4 — Trust the HTTP client under bad answers (US4, FR-017…FR-019)

1. The whole scenario suite, offline, with no credentials:

   ```bash
   nix develop --command bash -c 'cd jconf && make test'
   ```

   **Expected**: `ok` for `jconf/internal/confluence` and `jconf/internal/cli`; the six `TestScenario*` tests pass; `TestLiveScenario*` either passes as a skip or is skipped with `<VAR> unset: live scenario skipped`.

2. The live check stays opt-in:

   ```bash
   env -u JCONF_TEST_URL -u JCONF_TEST_TOKEN nix develop --command go test ./jconf/internal/cli/ -run TestLiveScenario -count=1 -v
   ```

   **Expected**: both live tests report `SKIP`, never `FAIL`. **Failure caught**: a suite that needs the network or a live token to go green.

3. A policy change must break a named test. Change the redirect cap at `jconf/internal/confluence/client.go:26` from `maxRedirects = 10` to `12`:

   ```bash
   sed -i 's/maxRedirects = 10/maxRedirects = 12/' jconf/internal/confluence/client.go
   nix develop --command go test ./jconf/internal/confluence/ -count=1
   git checkout jconf/internal/confluence/client.go
   ```

   **Expected**: `--- FAIL: TestScenarioSameHostRedirectCap`, then a clean tree after the checkout. **Failure caught**: scenarios that assert nothing (they would stay green under the mutation). The same failure shape appears if you raise `maxResponse` in the same file.

## Scenario 5 — One place decides the driver and the pool size (US5, FR-020…FR-022)

1. Each rule has one definition:

   ```bash
   rg -n "limitPool" jmdb/internal/driver
   ```

   **Expected**: the interface method (`driver.go:99`), its only call site (`driver.go:140`), the deliberate sqlite rule (`sqlite.go:57,59`), and two one-line delegations to `capPool` (`postgres.go:114`, `clickhouse.go:144`) — no third copy of `SetMaxOpenConns`.

   ```bash
   rg -n "func (activeDriver|activeDriverLimited|openActiveDriver)" jmdb/internal/cli/root.go
   ```

   **Expected**: `openActiveDriver` holds the connect/close path; the other two are one-line callers.

2. Behaviour did not move:

   ```bash
   nix develop --command go test ./jmdb/internal/driver/ -count=1 -run 'TestEngineResolution|TestLimitPool|TestOpenUnsupportedURL' -v
   ```

   **Expected**: all four pinning tests pass, including `TestLimitPoolWithoutPool` (a driver with no pool does not panic). **Failure caught**: a consolidation that changes a pool value per engine, or the wording of `unsupported database url: …`.

3. End to end: repeat Scenario 1 step 1 and Scenario 2 step 3 — a resolved connection still picks the same driver and still writes.

## Scenario 6 — Stop carrying dead packaging recipes (US6, FR-023…FR-025)

1. The audit is still true:

   ```bash
   rg -n "package\.(jmdb|jget|jmmail|jconf)\.nix" .
   rg -n "package-jmdb|package-jget|package-jmmail|package-jconf" .
   ls nix/
   ```

   **Expected**: no matches from either `rg`; `nix/` contains only `home-manager`, `package.nix`, `system`. **Failure caught**: a still-referenced recipe that was deleted anyway.

2. Everything the flake offers still builds and reports its version:

   ```bash
   for t in jmdb jget jmmail jconf; do
     nix build .#$t -o /tmp/qa/res-$t
     /tmp/qa/res-$t/bin/$t version
   done
   ```

   **Expected**: four build successes and four version lines (not empty). `jget` builds with cgo, so its first build is slow. **Failure caught**: a deleted recipe that some output still needed, or an `ldflags` path that silently stops injecting the version.

3. Install paths unchanged: `nix eval` each module (`nix/home-manager/*.nix`, `nix/system/*.nix`) with a minimal configuration, or `nix flake show`. **Expected**: every output evaluates; no output references a missing file.

## Scenario 7 — Scrubbing decision (US7, FR-026, FR-027)

1. Read [`scrubbing-decision.md`](./scrubbing-decision.md). **Expected**: the decision is `keep local`, with a table of seven rules, each naming its file:line and its consumer, and four named blocking differences.

2. No coverage or error text moved:

   ```bash
   nix develop --command go test ./jmdb/internal/driver/... ./jmdb/internal/store/... ./jmmail/internal/errs/... ./jmmail/internal/cli/... ./jget/internal/cli/... ./lib/secret/... -count=1
   ```

   **Expected**: `ok` for every package. **Failure caught**: a scrubbing rule or an error-text assertion that the batch touched by accident.

3. A secret-bearing failure stays scrubbed by hand: connect with a password in the URL and an unsupported scheme, e.g. `bin/jmdb connect "mysql://user:CANARY@host/db" --as t` → the message shows the URL with `***` where the password was and never `CANARY`. Same for `bin/jmmail status` (it names the password source, never the password).

## Scenario 8 — Shared HTML conversion tests (US8, FR-028, FR-029)

1. The shared package covers its case classes on its own:

   ```bash
   nix develop --command go test ./lib/htmlmd/... -count=1 -v
   ```

   **Expected**: `--- PASS: TestToMarkdown` with 30 subtests (headings, lists, links, images, code, tables, whitespace, entities, malformed input) and `--- PASS: TestTidy`. No fixture from `jget` or `jconf` is involved.

2. The tests bite. Change one squeeze rule at `lib/htmlmd/htmlmd.go:48` (`blank > 1` → `blank > 2`):

   ```bash
   sed -i 's/blank > 1/blank > 2/' lib/htmlmd/htmlmd.go
   nix develop --command go test ./lib/htmlmd/... -count=1
   git checkout lib/htmlmd/htmlmd.go
   ```

   **Expected**: `--- FAIL: TestToMarkdown` and `--- FAIL: TestTidy`, then a clean tree. **Failure caught**: tests that would stay green through a real conversion change.

3. The consumers are unaffected:

   ```bash
   nix develop --command go test ./jget/... ./jconf/... -count=1
   ```

   **Expected**: `ok`, no changed assertion.

## Regression

Smoke-test these after the batch; each touches code the batch moved or wired.

| Area | Command | Expected |
| --- | --- | --- |
| jmdb read path unchanged | `bin/jmdb q "select 1"`, `bin/jmdb schema`, `bin/jmdb tables` | same output shape and exit codes as before the batch |
| jmdb write path unchanged | `bin/jmdb exec "update pipeline set note = note where id = 1"` | `affected:1`, not `affected:0` (inline stays one statement) |
| jmdb `exec-file` | `bin/jmdb exec-file /tmp/qa/qa.sql` | identical to `exec --file` |
| jmdb connection resolution | `bin/jmdb status`, `bin/jmdb use qa` | `alias\|driver\|url` with the password masked; pool caps unchanged |
| jmdb audit workers | `nix develop --command go test ./jmdb/internal/cli/ -run TestAudit -count=1` | passes; the pool refactor did not change worker limits |
| jmmail read path | `bin/jmmail list --limit 3`, `bin/jmmail read <short-id>`, `bin/jmmail search <word>` | same rows, bodies and notes as before; the new columns did not reorder or drop anything |
| jmmail cache upgrade | Scenario 3 step 7 | rows preserved, `resync_required` explained |
| jmmail other commands on a v3 cache | `bin/jmmail folders`, `bin/jmmail status`, `bin/jmmail attachment <id> <name>` | unchanged output |
| jconf default paths | `bin/jconf page get <id>`, `bin/jconf search --cql "type=page" --limit 1` against a real instance | unchanged output and exit codes; the new tests must not have altered the client |
| shared markdown | `bin/jconf page get <id> -f md`, `bin/jget <url>` | markdown unchanged (the batch added tests, not behaviour) |
| agent docs | read `skills/jmdb/SKILL.md` and `skills/jmmail/SKILL.md` | every example command exists and runs as written |

## Known gaps

1. The manual quickstart pass (task `T048`) is not complete on this branch: the jmmail migration and offline steps in Scenario 3 were verified by the automated suites (`jmmail/internal/cache/migration_test.go`, `jmmail/internal/cli/conversation_test.go`), not by a hand-run cache transplant.
2. Scenario 3 needs a real configured mailbox; steps 5–7 need a cache written by the previous release. Without either, rely on the -v test runs named in those steps.
3. Scenario 1 step 8 and Scenario 6 step 3 need docker or a live flake evaluation; both are optional for sign-off.
