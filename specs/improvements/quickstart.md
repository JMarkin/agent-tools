# Quickstart: verifying the improvement batch by hand

Automated gates first:

```bash
nix develop            # go, golangci-lint, yara-x
make test              # unit suite, live suites skipped
make lint              # gofmt -l, go vet, golangci-lint
make build             # bin/jmdb bin/jget bin/jmmail bin/jconf
```

Live-engine checks are opt-in through `JMDB_TEST_SQLITE_PATH`, `JMDB_TEST_PG_URL`, `JMDB_TEST_CH_URL`; an empty variable skips.

## 1. jmdb `find`

```bash
export JMDB_TEST_SQLITE_PATH=/tmp/qs.db        # or a scratch copy, never a real database
make jmdb-integration                          # seeds the fixture schema
bin/jmdb connect "sqlite:/tmp/qs.db" --alias qs
bin/jmdb use qs
bin/jmdb find order                            # kind,schema,object,column,type rows
bin/jmdb find total --columns                  # column matches only, owning table and type
bin/jmdb find order --tables -f jsonl          # table/view matches only
bin/jmdb find order --tables --columns; echo $?   # expect 2, usage error
bin/jmdb find zzzz                             # header only, exit 0
```

Repeat against postgres and clickhouse fixtures: same columns, same meaning, same ordering.

## 2. jmdb `exec --file`

```bash
printf "create table t(a int);\ninsert into t values (1),(2);\n" > /tmp/qs.sql
bin/jmdb exec --file /tmp/qs.sql               # affected:2
cat /tmp/qs.sql | bin/jmdb exec --file -       # same, from stdin
bin/jmdb exec "insert into t values (3)"       # inline still works, affected:1
bin/jmdb exec "select 1" --file /tmp/qs.sql; echo $?   # usage: --file and SQL arguments are exclusive
printf -- "-- only a comment\n" | bin/jmdb exec --file -; echo $?  # usage: empty SQL input
bin/jmdb exec; echo $?                         # usage: requires SQL or --file
bin/jmdb exec-file /tmp/qs.sql                 # unchanged behaviour
```

Confirm no temporary file appears in `$TMPDIR` during the piped runs.

## 3. jmmail `conversation`

```bash
bin/jmmail sync                                # with JMMMAIL_* endpoint env set
bin/jmmail list --limit 5                      # pick a conversation member, note its short id
bin/jmmail conversation <short-id>             # summary line + members, oldest first
bin/jmmail conversation <short-id> -f json     # same data, json envelope
bin/jmmail conversation <prefix>               # prefix resolution
bin/jmmail conversation <short-id> --limit 1   # omitted count in the summary line
```

Offline: run the same commands with the network unplugged — the answer must be identical. Migration: copy a cache created by the previous release into the cache directory, start `bin/jmmail list`, and confirm the file is upgraded in place, message count unchanged, `resync_required:true` on conversations until the next `sync`.

## 4. jconf HTTP scenarios

```bash
cd jconf && make test
cd .. && make test
```

Expect the new scenario tests to run and pass with no network and no credentials, and live tests to skip when their variables are unset. Mutate one policy by hand (e.g. raise `maxRedirects`) and confirm a scenario fails.

## 5. jmdb dedup

```bash
rg -n "limitPool" jmdb/internal/driver     # one helper plus the sqlite-specific rule
make test                                   # pinned behaviour tests unchanged and green
bin/jmdb use qs && bin/jmdb find order      # a resolved connection still resolves the same driver
```

## 6. nix recipes

```bash
rg -n "package\.(jmdb|jget|jmmail|jconf)\.nix|package-jmdb|package-jget|package-jmmail|package-jconf" .
ls nix/
nix build .#jmdb .#jget .#jmmail .#jconf
bin/jmdb version && bin/jget version && bin/jmmail version && bin/jconf version
```

If a recipe still appears in any documented install path, it stays — record the reference instead of deleting.

## 7. Scrubbing decision

Read `specs/improvements/scrubbing-decision.md`, then confirm every listed test still passes:

```bash
go test ./jmdb/internal/driver/... ./jmmail/internal/errs/... ./jget/internal/cli/... ./lib/secret/... -count=1
```

Trigger one failure containing a password and confirm it is scrubbed in the output.

## 8. Shared HTML conversion tests

```bash
go test ./lib/htmlmd/... -count=1 -v
```

Then break the conversion on purpose in one case class and confirm a specific test fails; revert.
