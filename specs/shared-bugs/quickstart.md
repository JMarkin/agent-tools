# Quickstart: Cross-Tool Bug Batch

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md) | **Tasks**: [tasks.md](./tasks.md)

Every step below uses synthetic data and local fixtures. Nothing here needs the internet, a live Confluence instance, a live mail server or a database container. Where a step needs a real engine, it uses an in-process SQLite file built from a fixture.

## 0 — Baseline before touching anything

```bash
cd /projects/jmarkin/wt/shared-bugs
CGO_ENABLED=0 gofmt -l . && CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 golangci-lint run
```

All of them must be green before the first change and after every increment. `CGO_ENABLED=0` is required on this host: jget's cgo path needs the YARA library, which only the dev shell provides. Blank the live-service variables explicitly for the test run, so an inherited value cannot turn the offline gate into a networked run:

```bash
env -u JMDB_TEST_PG_URL -u JMDB_TEST_CH_URL -u JMDB_TEST_SQLITE_PATH \
    -u JMMMAIL_TEST_EWS_URL -u JMMMAIL_TEST_IMAP_HOST \
    CGO_ENABLED=0 go test ./... -count=1
```

## 1 — Reproduction gate (run before any fix)

For each candidate, the failing test is written first and its failure recorded in `contracts/triage-table.md`. A candidate that passes on today's code is `refuted`: the test stays as a ratifying regression test, and no production code changes for it.

```bash
# one candidate at a time, e.g. FR-005
CGO_ENABLED=0 go test ./jmdb/internal/driver -run TestRowCountQuotedIdentifiers -count=1
```

## 2 — Credential scrubbing (FR-001)

```bash
CGO_ENABLED=0 go test ./lib/errs ./jmmail/internal/errs ./jconf/... -run Scrub -count=1
```

Manual check with a sentinel token, no network needed — point jconf at a closed port:

```bash
printf 'instance: http://127.0.0.1:1/\ntoken: SUPERSECRETTOKEN\n' > /tmp/jconf-test.yml
CGO_ENABLED=0 go run ./jconf/cmd/jconf -c /tmp/jconf-test.yml search x -f json 2>&1 | grep -c SUPERSECRETTOKEN   # must print 0
CGO_ENABLED=0 go run ./jconf/cmd/jconf -c /tmp/jconf-test.yml search x -f text 2>&1 | grep -c SUPERSECRETTOKEN   # must print 0
```

Redirect behaviour (FR-015) is proven by `jconf/internal/confluence` tests with two `httptest` servers: one that redirects to a different port, one that redirects with a different host case.

## 3 — Address guard and dialer (FR-002, FR-016)

```bash
CGO_ENABLED=0 go test ./jget/internal/client -run 'Guard|Dial' -count=1
```

The dialer test serves one host name resolved to two validated addresses: the first refuses connections, the second answers. Both are allowed by the guard, so both may be dialed — the fetch succeeds through the second. What the test forbids is dialing an address the guard refused, and dialing an address that was never validated.

## 4 — Concurrent fetch (FR-008)

```bash
CGO_ENABLED=1 go test -race ./jget/internal/client -run Concurrent -count=1
```

The race detector needs the same code the real binary runs, which for this package means cgo, so `CGO_ENABLED=1` inside `nix develop`. A `CGO_ENABLED=0` run silently builds the literal-signature fallback and proves nothing about the impersonated transport. If the race never reproduces, the item is recorded as `confirmed` with a serialization change that the reviewer can see, plus a latched test that fails on the old code by construction — do not report it as refuted on a single green run.

## 5 — SQL rewriting (FR-009, FR-011)

```bash
CGO_ENABLED=0 go test ./jmdb/internal/cli -run 'Limit|Dollar|ExecFile' -count=1
```

Both are statement-capture tests: the SQL text that would be sent is asserted directly, so no engine is needed. A dollar-quoted script fixture lives in `jmdb/testdata/`.

## 6 — Row count quoting (FR-005)

```bash
CGO_ENABLED=0 go test ./jmdb/internal/driver -run RowCount -count=1
```

Uses a temporary SQLite file created in the test, with tables named `plain`, `has space`, `select` and `has"quote`. Each count must match the fixture's row count.

## 7 — Connection targets (FR-010)

```bash
CGO_ENABLED=0 go test ./jmdb/internal/driver -run Detect -count=1
```

Table-driven over `contracts/connection-targets.md`; the Windows drive-letter rows run on every platform because detection is pure string logic.

## 8 — Mail cache and MIME (FR-003, FR-004, FR-012, FR-013, FR-014)

```bash
CGO_ENABLED=0 go test ./jmmail/internal/sync ./jmmail/internal/config ./jmmail/internal/mime ./jmmail/internal/cli -count=1
```

The mailbox is a simulated server inside the test. The resync case: sync once, drop a message from the simulated server, change its validity identifier, resync, assert the stale row is gone and the marker carries the new epoch. MIME cases use fixtures in `jmmail/internal/mime/testdata/` (quoted-printable with soft breaks, a malformed quoted-printable part, a CSV attachment, a calendar attachment, a `text/plain` part dispositioned as attachment).

## 9 — Budgeted output (FR-006, FR-017)

```bash
CGO_ENABLED=0 go test ./jconf/internal/output -run 'Truncate|Budget' -count=1
```

Manual check against any local oversized payload: the printed document must survive `jq .`:

```bash
CGO_ENABLED=0 go run ./jconf/cmd/jconf -c /tmp/jconf-test.yml search x -f json --max-bytes 200 | jq .
```

## 10 — Windows report (FR-018)

No code step. The recipe delivered with the feature names the commands and the terminal-detection path to re-test on Windows; nothing in this feature changes that path.

## 11 — Full gate

```bash
CGO_ENABLED=0 gofmt -l . && CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 golangci-lint run
env -u JMDB_TEST_PG_URL -u JMDB_TEST_CH_URL -u JMDB_TEST_SQLITE_PATH \
    -u JMMMAIL_TEST_EWS_URL -u JMMMAIL_TEST_IMAP_HOST \
    CGO_ENABLED=0 go test ./... -count=1
CGO_ENABLED=1 go test -race ./jget/internal/client ./jmmail/internal/sync -count=1   # inside nix develop, cgo needed
# coverage floor for every changed package, 80%, cmd/* and internal/cli exempt
for p in ./lib/errs ./jconf/internal/config ./jconf/internal/confluence ./jconf/internal/output \
         ./jget/internal/client ./jmdb/internal/driver ./jmdb/internal/cli \
         ./jmmail/internal/sync ./jmmail/internal/config ./jmmail/internal/mime; do
  CGO_ENABLED=0 go test -cover "$p" -count=1
done
```

Then fill `contracts/triage-table.md` completely and check that every `confirmed` row names a test that exists:

```bash
rg -n 'func Test' --no-heading jmdb jget jmmail jconf lib | wc -l
```
