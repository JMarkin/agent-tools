# Implementation Plan: Improvement batch for the agent CLIs

**Branch**: `feat/improvements` | **Date**: 2026-12-03 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/improvements/spec.md`

## Summary

Eight independent improvements to the agent CLIs, delivered as one spec but eight independently testable slices: a compact schema-name search and file/stdin SQL input for `jmdb` (the two new capabilities), an offline conversation view for `jmmail` (one cache migration), offline HTTP scenario coverage for `jconf`, and four "prove it, then change it" chores — deduplicating the driver/pool decision, deleting provably unreferenced Nix recipes, recording a scrubbing decision, and giving the shared HTML converter its own tests.

Technical approach in one line per slice: catalog query per engine plus one presenter for `find`; the existing SQL-input helper wired into `exec`; three nullable cache columns plus provider capture for conversations; stdlib `httptest` scenarios for jconf; tests-first consolidation for the driver; reference proof before deletion for Nix; documentation and test-only work for the last two.

## Technical Context

**Language/Version**: Go 1.26.10 (single module `git.jmarkin.ru/jmarkin/agent-tools`)

**Primary Dependencies**: `github.com/spf13/cobra` (CLI), `modernc.org/sqlite`, `pgx`, `clickhouse-go` (jmdb), `emersion/go-imap/v2`, EWS SOAP over stdlib HTTP (jmmail), stdlib `net/http` + `httptest` (jconf), `lib/sqlcache` (cache), `lib/textcap` (response caps), `lib/errs` (exit codes), `lib/htmlmd` (shared conversion). No new dependencies in this batch.

**Storage**: jmdb reads engine catalogs live (no storage); jmmail's local SQLite cache moves from schema version 2 to 3.

**Testing**: stdlib `testing` only, table-driven, no testify, `httptest` for HTTP; live engine suites opt-in through `JMDB_TEST_{SQLITE_PATH,PG_URL,CH_URL}`, live mail through `JMMMAIL_TEST_EWS_URL`/`JMMMAIL_TEST_IMAP_HOST` (build tag `live`).

**Target Platform**: linux/amd64 + arm64, darwin/amd64 + arm64, windows/amd64 (CI matrix); CLI binaries, no GUI.

**Project Type**: CLI monorepo — four binaries, one shared library.

**Performance Goals**: `find` answers a narrow pattern on a few-thousand-object catalog without emitting the schema (one catalog query, bounded result rows); `conversation` returns at most 100 members from a local cache without a network call.

**Constraints**: no interactive prompts; stdout carries payload only; no TTY/locale dependence; secret-free errors; `make lint` complexity limits (`gocognit` 15, `gocyclo` 10, `funlen` 100); ≥80% coverage for changed packages; no live server in the default suite.

**Scale/Scope**: ~8 slices, 4 tools, 2 new commands, 1 new flag, 1 cache migration, ~15 touched files plus tests; no new services, no new dependencies.

## Constitution Check

*GATE: passed before research, re-checked after design.*

| Principle | Check | Result |
| --- | --- | --- |
| I. Agent contract is the interface | New flags/commands are additive and specified (`contracts/jmdb-find.md`, `jmdb-exec.md`, `jmmail-conversation.md`); the one changed error text (`exec` with no arguments) is documented and reflected in the tool skill | PASS |
| II. Test-first, no live servers in the default suite | Every slice plans its tests before implementation; jconf scenarios use `httptest`; live suites stay opt-in | PASS |
| III. One module, one library boundary | New catalog code stays in `jmdb/internal/`; `lib/htmlmd` gains tests only; scrubbing stays local because the rules differ (R7) | PASS |
| IV. Security | `find` is read-only; `exec` errors never echo the statement; conversation view is cache-only; no secret in any new output; no secret file is read | PASS |
| V. Commit convention | One commit per task, English messages, `Co-authored-by`, no push by the agent | PASS |
| VI. Quality gates | `make lint`, `make test`, `nix build .#<tool>`, complexity limits, coverage target all planned per phase | PASS |

No violations → no Complexity Tracking entries.

## Project Structure

### Documentation (this feature)

```text
specs/improvements/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── scrubbing-decision.md      # deliverable of user story 7
├── contracts/
│   ├── jmdb-find.md
│   ├── jmdb-exec.md
│   └── jmmail-conversation.md
├── checklists/requirements.md
└── tasks.md                   # /speckit.tasks output
```

### Source Code (repository root)

```text
jmdb/
├── internal/cli/
│   ├── find.go                # new: command, presenter, restriction flags
│   ├── find_test.go           # new: matching, restrictions, formats, exit codes
│   ├── write.go               # exec gains --file; exec-file untouched
│   ├── write_internal_test.go # new cases for input sources
│   └── root.go                # command registration, active-driver consolidation
├── internal/driver/
│   ├── driver.go              # Object type, Catalog() in the interface, shared pool helper
│   ├── sqlite.go              # Catalog via sqlite_master + pragma_table_info
│   ├── postgres.go            # Catalog via information_schema; identical limitPool removed
│   ├── clickhouse.go          # Catalog via system.columns/system.tables; ditto
│   └── catalog_test.go        # new: per-engine catalog shape, live-gated parity
└── internal/format/           # unchanged; find reuses Rows

jmmail/
├── internal/cache/
│   ├── cache.go               # SchemaVersion 3, column DDL
│   ├── messages.go            # Message gains conversation/message ids
│   ├── writer.go              # upsert columns, migration 2→3
│   └── migration_test.go      # new: in-place upgrade, interrupted upgrade, data preserved
├── internal/mailbox/ews/
│   ├── soap.go                # item shape carries ConversationId
│   └── parse.go               # rawItem parses it
├── internal/mailbox/imap/sync.go  # capture MessageId/InReplyTo from the envelope
├── internal/sync/sync.go      # carry ids into the cache
├── internal/cli/conversation.go   # new command
├── internal/cli/conversation_test.go
└── internal/format/           # conversation rendering follows existing text/json shapes

jconf/
└── internal/confluence/
    ├── scenarios_test.go      # new: scripted fake server + six scenarios
    └── (helper in the test file, no production change)
jconf/internal/cli/scenario_test.go  # new: exit status + secret-free stderr

lib/htmlmd/
├── htmlmd.go                  # unchanged
└── htmlmd_test.go             # new: table-driven case classes

nix/
└── package.{jmdb,jget,jmmail,jconf}.nix   # deleted after the reference audit
```

**Structure Decision**: each slice lives in the tool it belongs to (`jmdb/internal/...`, `jmmail/internal/...`, `jconf/internal/...`); the only shared-package change is tests in `lib/htmlmd`, which keeps the one-module/one-library rule and touches no production code.

## Phases

Ordered by dependency and risk: prove the ground is green, take the additive changes that cannot break existing callers, then the ones with data or provider risk.

| Phase | Slice | Depends on | Exit criteria |
| --- | --- | --- | --- |
| 0 | Baseline: `make test`, `make lint`, `nix build .#jmdb .#jget .#jmmail .#jconf` green; record current `exec`, `schema`, `list` outputs as fixtures for the pinned tests | — | green baseline, snapshots committed |
| 1 | `jmdb exec --file` (story 2) + its tests | 0 | `contracts/jmdb-exec.md` behaviour, `exec-file` untouched |
| 2 | `lib/htmlmd` tests (story 8); nix recipe audit (story 6) | 0 | tests bite on mutation; unreferenced recipes gone, all builds green |
| 3 | `jmdb find`: driver `Catalog()` per engine + command + tests (story 1) | 1 (shares catalog/format plumbing decisions), 0 | parity across three engines, contract satisfied |
| 4 | jconf HTTP scenarios (story 4) | 0 | six scenarios green offline, live tests still skip |
| 5 | jmmail conversations: cache v3 + migration, EWS/IMAP capture, command (story 3) | 1 (formats), 0 | migration test green, offline view green, read-only invariants intact |
| 6 | jmdb driver/pool dedup (story 5) | 3 (driver touched), pinning tests | one definition per rule, byte-identical behaviour |
| 7 | Scrubbing decision (story 7), skill/agent-instruction updates, final gates | all | decision recorded, all gates green, no contract drift |

## Complexity Tracking

No constitution violations. Two accepted trade-offs, both recorded in `research.md`:

| Trade-off | Why accepted | Recorded where |
| --- | --- | --- |
| Three per-engine catalog queries instead of one generic loop | One loop cannot see views or schema names and costs N+1 round trips | R1 |
| IMAP conversation grouping is one-hop (`InReplyTo`), not full RFC threading | The client library exposes no `References` list; the degraded case is reported instead of hidden | R3 |
