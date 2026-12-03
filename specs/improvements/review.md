# Review: improvement batch for the agent CLIs

**Scope**: `specs/improvements/spec.md` — eight user stories, one batch
**Branch**: `feat/improvements` (11 commits on top of `master`)
**Date**: 2026-12-03
**Feature flag**: `[NO FLAG]` — this monorepo has no feature-flag mechanism (no `flags` package, no flag constant in `spec.md`/`plan.md`); every slice ships unconditionally as an additive command, flag or test
**Contracts**: [`contracts/jmdb-find.md`](./contracts/jmdb-find.md), [`contracts/jmdb-exec.md`](./contracts/jmdb-exec.md), [`contracts/jmmail-conversation.md`](./contracts/jmmail-conversation.md)

Commit map (`git log --oneline master..HEAD`):

| Commit | Slice | User story |
| --- | --- | --- |
| `8667416` | pin jmdb write/schema and jmmail list behaviour | T003 baseline (FR-008, FR-021, FR-031) |
| `ae6b6af` | cover the shared HTML conversion case classes | US8 |
| `b6784f3` | `jmdb exec --file` | US2 |
| `d9acfe9` | drop unreferenced nix packaging recipes | US6 |
| `f0a74a6` | record the scrubbing decision as keep-local | US7 |
| `b776281` | `jmdb find` | US1 |
| `23b9a59` | jconf HTTP client scenarios | US4 |
| `37a9294` | one place decides the pool limit and the active driver | US5 |
| `e8b2692` | `jmmail conversation` | US3 |
| `32d4951` | README commands for `find` and `exec --file` | FR-030 |
| `206869a` | batch outcome and conversation docs | FR-030 |

## What was done

### Problem

Four tools (`jmdb`, `jmmail`, `jconf`, `jget`) share one module and one library boundary. The batch closes two capability gaps that force an agent into a long workaround — dumping a whole schema to locate one table, and writing a temp file to run a long statement — adds a read-only conversation view for mail, and discharges four "prove it, then change it" chores: offline HTTP coverage, driver/pool duplication, dead packaging recipes, a scrubbing decision and shared HTML tests.

### Solution

Two new commands (`jmdb find`, `jmmail conversation`), one new flag (`jmdb exec --file`), one cache migration (jmmail schema 2 → 3), and test-only or documentation-only work for the remaining four stories. No new dependency, no new service, no change to an existing command's contract except the one already specified in `contracts/jmdb-exec.md` (the no-argument `exec` error text).

Architecture in one line per slice: one catalog query per engine behind a new `Driver.Catalog()`; the existing `sqlSource` helper wired into `exec`; three nullable cache columns plus provider capture for conversations; stdlib `httptest` scenario fakes for jconf; tests-first consolidation for the pool and active-driver decisions; reference proof before recipe deletion.

### Why

- `jmdb find` replaces a full-schema dump in the most common exploration loop (SC-001) and stays read-only by construction.
- `exec --file` removes the temp-file step for generated or multi-statement SQL (SC-002) without new semantics: input resolution and splitting already existed for the query commands.
- `jmmail conversation` answers "the thread, not one message" from the cache alone, so it works offline and cannot mark mail read (SC-003).
- The jconf scenarios make the client's retry/redirect/cap rules fail in a test instead of production (SC-004); the driver consolidation removes the place where the next pool fix would be half-applied (SC-005); the deleted recipes were provably unreachable (SC-006); the scrubbing decision stops a recurring "should we share this?" question with evidence (SC-007); `lib/htmlmd` gains the tests its two callers were providing by accident (SC-008).

## Per user story

### US1 — Find a table or column by name (Priority P1)

Requirements: **FR-001**, **FR-002**, **FR-032**, **FR-003**, **FR-004**, **FR-005**. Contract: `contracts/jmdb-find.md`.

Approach: `Driver.Catalog()` returns one flat `Object` slice (`kind, schema, object, column, type`) per engine; matching, restriction and ordering happen once in Go, so `%`, `_` and `*` stay literal instead of becoming per-dialect `LIKE` wildcards. The command renders through the existing `format.Rows` path, which gives it the query commands' `--limit`, byte budget and truncation note for free.

| Code range | What it is |
| --- | --- |
| `jmdb/internal/driver/driver.go:44-53` | `Object` — one catalog row, `Kind` filled from the catalog, not guessed from the name (FR-002) |
| `jmdb/internal/driver/driver.go:61` | `Catalog()` added to the `Driver` interface (FR-001) |
| `jmdb/internal/driver/helpers.go:102-121` | `catalog()` — the single 5-column row mapper every engine shares (FR-003) |
| `jmdb/internal/driver/helpers.go:21-22` | `queryRows` loses an unused variadic argument (see "not mapped") |
| `jmdb/internal/driver/sqlite.go:76-90` | `sqliteCatalogSQL` + `Catalog`: `sqlite_master` joined to `pragma_table_info`, `sqlite_%` excluded, empty schema literal (FR-003) |
| `jmdb/internal/driver/postgres.go:47-56` | `pgCatalogSQL`: class from `information_schema.tables.table_type`, `pg_catalog`/`information_schema` excluded (FR-003) |
| `jmdb/internal/driver/postgres.go:124-131` | `PostgresDriver.Catalog()` |
| `jmdb/internal/driver/clickhouse.go:31-39` | `chCatalogSQL`: view class from `system.tables.engine`, system databases excluded (FR-003) |
| `jmdb/internal/driver/clickhouse.go:159-166` | `ClickHouseDriver.Catalog()` |
| `jmdb/internal/cli/find.go:24-58` | `newFindCmd`: one positional pattern, `--tables`/`--columns` exclusivity, `-f` default `csv`, `--limit 20`, `--pretty` (FR-004, FR-032) |
| `jmdb/internal/cli/find.go:61-68` | `runFind`: catalog read, then `renderResult` (FR-001, FR-005) |
| `jmdb/internal/cli/find.go:77-101` | `matchObjects`: case-insensitive literal substring, object match emitted once on its first catalog row (FR-001, FR-002) |
| `jmdb/internal/cli/find.go:108-131` | `findHit.less`/`rank`/`cells`: tables before columns, then schema, object, column — stable per catalog |
| `jmdb/internal/cli/root.go:71` | `find` registered in the command tree |
| `jmdb/internal/cli/audit_internal_test.go:90-94` | `fakeDriver.Catalog()` — the test double keeps compiling with the new interface method |

Tests: `jmdb/internal/driver/catalog_test.go:32-73` (sqlite row shape, view classification, empty engine), `:116-207` (postgres and clickhouse, live-gated on `JMDB_TEST_*`); `jmdb/internal/cli/find_test.go:33-99` (matching and order), `:99-130` (four formats, empty result), `:131-149` (`--limit` and the truncation note), `:151-182` (literal `%`, `_`, `*`), `:184-219` (usage errors), `:221-231` (no connection), `:233-251` (read-only: the sqlite file is byte-identical after a search).

Notes: ordering is `tables → columns`, not "object name first"; the contract states it and `TestFindOrder` pins it. `find` accepts no SQL, so FR-005 holds by construction and is additionally pinned by the file-bytes test.

### US2 — Send a large statement without a temporary file (Priority P2)

Requirements: **FR-006**, **FR-007**, **FR-008**, **FR-009**, **FR-010**. Contract: `contracts/jmdb-exec.md` (status: CHANGED, additive flag + one usage-error text).

Approach: `exec` adopts `cobra.ArbitraryArgs` and resolves its input through `sqlSource`, the helper the query commands already use. `exec-file` is untouched.

| Code range | What it is |
| --- | --- |
| `jmdb/internal/cli/write.go:14-36` | `newExecCmd`: `--file` flag, `ArbitraryArgs`, input resolution before any driver work (FR-006, FR-007) |
| `jmdb/internal/cli/write.go:40-50` | `execStatements`: runs in order, stops at the first failure, sums affected rows, never wraps the error with the statement (FR-008, and the safety rule of the contract) |
| `jmdb/internal/cli/source.go:13-33` | reused unchanged: conflict, missing input, empty/comment-only input are all `dberr.Usage`, so nothing is executed (FR-007, FR-009) |

Tests: `jmdb/internal/cli/write_internal_test.go:51-118` (file, stdin, inline stays unsplit, the three refusals), `:120-157` (sum across statements, stop-at-failure), `:158-185` (large piped input); `jmdb/internal/cli/cli_test.go:603-696` (`TestWriteAndSchemaContract`: inline `affected:N`, argv join, `exec-file` parity, no-input/empty/conflict error text and exit code 2, and a follow-up `q` proving the refused writes left no row), `:698-715` (`exec --file` ≡ `exec-file`), `:717-732` (`--file -` ≡ file form, empty stdin refused), `:734-756` (failure: no summary, earlier statement applied, later one not, statement body absent from stderr, exit 12).

Notes: inline arguments are still joined with spaces and never split, so a two-statement inline call keeps its old "last statement's count" behaviour — pinned by the `exec-inline-two-statements` step. Deferred: the read-only-provider refusal for `--file` (US2 scenario 6) cannot be implemented here — that feature lives in `specs/jmdb-readonly-provider/`, which is untracked on this branch. The contract records it as inherited, not as a new rule.

### US3 — Read a whole mail conversation (Priority P3)

Requirements: **FR-011**, **FR-012**, **FR-013**, **FR-014**, **FR-015**, **FR-016**. Contract: `contracts/jmmail-conversation.md`.

Approach: the cache moves to schema 3 with three nullable columns (`conversation_id`, `message_id`, `in_reply_to`), filled at sync time by both providers. Grouping is connectivity-based: use the provider's conversation id when present, else walk `in_reply_to` against cached `message_id`s, so a chain answers identically from every member. The command reads the cache only — no provider call, no `\Seen` side effect.

| Code range | What it is |
| --- | --- |
| `jmmail/internal/cache/cache.go:22-28` | `SchemaVersion = 3`, `MetaUpgraded` marker (FR-014) |
| `jmmail/internal/cache/cache.go:56-58` | the three columns in the `messages` DDL, all nullable (FR-014) |
| `jmmail/internal/cache/cache.go:111-127` | `Open` upgrades an older file before the read handle opens, so no query sees a half-upgraded schema (FR-014) |
| `jmmail/internal/cache/writer.go:105-116` | `migrations[2]`: three `ALTER TABLE ADD COLUMN` steps in one transaction |
| `jmmail/internal/cache/writer.go:118-133` | `upgradeFile`: probe, take the writer lock, then upgrade under it — a current file is left byte-identical (FR-014) |
| `jmmail/internal/cache/writer.go:135-155` | `upgradeHeld`: re-reads the version under the lock, refuses a newer schema instead of deleting it (FR-014) |
| `jmmail/internal/cache/writer.go:157-181` | `applyMigrations`: one transaction, version stamp and upgrade marker inside it, so a failure stores nothing and the next start retries |
| `jmmail/internal/cache/writer.go:192-203` | `markUpgraded`: writes `2->3` into `meta`, the source of `resync_required` (FR-014) |
| `jmmail/internal/cache/writer.go:322-362` | upsert binds the three ids and keeps a cached value when a later sync omits it (`COALESCE(NULLIF(...))`) — the "provider changes the id after a re-sync" edge case (FR-015) |
| `jmmail/internal/cache/messages.go:31-49` | `Message` gains the three ids; new `Thread` carries links without body or MIME (FR-011) |
| `jmmail/internal/cache/messages.go:60-62` | `messageColumns` extended, so every existing read path returns the ids |
| `jmmail/internal/cache/messages.go:157-184` | `Threads()`: every cached row's links in output order (`date, folder, short_id`) (FR-011, FR-016) |
| `jmmail/internal/cache/messages.go:204-228` | `scanMessage` reads the nullable ids (FR-014) |
| `jmmail/internal/cache/search.go:25-26` | FTS read path returns the ids too (FR-015) |
| `jmmail/internal/mailbox/mailbox.go:36-39` | `Summary` gains the three optional fields — the provider-neutral capture point (FR-015) |
| `jmmail/internal/mailbox/ews/soap.go:104-114` | `itemShape` requests `message:ConversationId` (FR-015) |
| `jmmail/internal/mailbox/ews/parse.go:64-65` | `rawItem.ConversationID` / `InternetID` |
| `jmmail/internal/mailbox/ews/find.go:128-129` | EWS maps conversation id and internet id into the summary |
| `jmmail/internal/mailbox/imap/sync.go:179-183` | IMAP captures `Envelope.MessageID` and `InReplyTo[0]` (FR-015) |
| `jmmail/internal/sync/sync.go:128-130` | ids carried into the cache upsert (FR-015) |
| `jmmail/internal/cli/conversation.go:13-27` | caps: `maxConversationMembers = 100`, `maxThreadDepth = 16` (FR-016) |
| `jmmail/internal/cli/conversation.go:29-47` | `newConversationCmd`: one id/prefix argument, `--limit`, existing output flags (FR-011) |
| `jmmail/internal/cli/conversation.go:51-76` | `conversation()`: resolve, read threads, group, apply the cap, compute `omitted`/`fallback`/`resync_required` (FR-011, FR-014, FR-016) |
| `jmmail/internal/cli/conversation.go:80-89` | `conversationLimit`: `0` → default 20, above 100 clamps (FR-016) |
| `jmmail/internal/cli/conversation.go:93-115` | `conversationMembers` + `withConversationID`: provider id first, else connectivity (FR-011, FR-015) |
| `jmmail/internal/cli/conversation.go:120-176` | `indexByMessageID`, `anchorOf`, `lowestShortID`, `anyUnlinked`: bounded, cycle-guarded walk with one stable anchor per chain (FR-014) |
| `jmmail/internal/cli/conversation.go:191-261` | `renderConversation`, `summaryLine`, `summary`, `document`, `items`, `text`: text/json/jsonl shapes and the whole-line byte budget (FR-011, FR-016) |
| `jmmail/internal/cli/root.go:63` | `conversation` registered |

Tests: `jmmail/internal/cache/migration_test.go` — `:107-145` (v2 → 3 in place, every row kept, short ids unchanged), `:147-178` (injected failing step rolls back and leaves version 2), `:180-211` (newer version reported, file kept), `:213-233` (lock contention is an error, not a rebuild); `jmmail/internal/cli/conversation_test.go:91-123` (same answer from all three chain members), `:125-141` (shared conversation id), `:143-157` (`fallback:true`, one member), `:159-170` (replies to an unlinked root still group), `:172-183` (cycle does not loop), `:185-206` (`--limit 1` → `omitted:2`, `--limit 500` clamps, `--limit 0` defaults), `:208-234` (json/jsonl shapes), `:236-258` (`resync_required` true for an upgraded unlinked row, false once linked), `:260-286` (read-only + offline: cache bytes unchanged, no backend call for all three formats), `:288-303` (unknown id / empty id / unsynced cache exit codes), `:305-311` (command registered); `jmmail/internal/mailbox/ews/parse_test.go:89-119` (conversation id captured, item shape requests it); `jmmail/internal/mailbox/imap/sync_test.go:12-49` (envelope ids captured, absent envelope tolerated); `jmmail/internal/cli/commands_test.go:238-261` (`list` row shape and the 20-row default unchanged — the pinning test for FR-031).

Notes: IMAP grouping is one-hop (`InReplyTo[0]`) because the client library exposes no `References` list — the degraded case is reported through `fallback`/`resync_required` instead of hidden (recorded as R3 in `research.md`). Dates use the shared jmmail layout (`2006-01-02T15:04`), as the contract now says.

### US4 — Trust the HTTP client under bad answers (Priority P4)

Requirements: **FR-017**, **FR-018**, **FR-019**. Production code unchanged: this story pins existing behaviour.

| Code range | What it is |
| --- | --- |
| `jconf/internal/confluence/scenarios_test.go:15-83` | `reply`, `fakeInstance` (per-path script, repeats the last reply, counts requests), `writeReply`, `serve` — request counts are how "no retry" and "no page skipped" are asserted |
| `jconf/internal/confluence/scenarios_test.go:85-108` | `TestScenarioRejectedCredentials`: 401 and 403 → `errs.Auth`, one request, token absent from the message (US4-1) |
| `jconf/internal/confluence/scenarios_test.go:110-137` | `TestScenarioPagination`: both pages collected in server order, one request per page (US4-2) |
| `jconf/internal/confluence/scenarios_test.go:139-164` | `TestScenarioCrossHostRedirectRefused`: off-host redirect not followed, token never leaves the host (US4-3) |
| `jconf/internal/confluence/scenarios_test.go:166-183` | `TestScenarioSameHostRedirectCap`: same-host chain stops at 10 hops (US4-3) |
| `jconf/internal/confluence/scenarios_test.go:185-219` | `TestScenarioErrorStatus`: 404 → `NotFound`, 500 and 429 (with `Retry-After`) → `Upstream`, message text kept, never retried (US4-4) |
| `jconf/internal/confluence/scenarios_test.go:221-237` | `TestScenarioResponseOverCap`: a body past 1 MiB fails as `Upstream` naming the cap instead of being truncated (US4-4) |
| `jconf/internal/cli/scenario_test.go:15-42` | live-skip reason, `isolated` (fake instance + config file + file token) |
| `jconf/internal/cli/scenario_test.go:44-63` | `TestScenarioCLIAuthFailure`: exit `errs.Auth`, empty stdout, no credential on either stream (FR-017) |
| `jconf/internal/cli/scenario_test.go:65-81` | `TestScenarioCLIResponseOverLimit`: exit `errs.Upstream`, message names the cap, not the body |
| `jconf/internal/cli/scenario_test.go:83-98` | `TestLiveScenarioSearch`: opt-in live check, skips without `JCONF_TEST_URL`/`JCONF_TEST_TOKEN` (FR-019) |
| `jconf/internal/cli/scenario_test.go:100-115` | `TestLiveScenarioSkipsWithoutItsEnvironment`: nothing set, no token, no url — all skip |

Notes: the redirect cap (10) and the 1 MiB response cap are asserted as literals so a raised constant fails a named test; both live constants remain where they were (`jconf/internal/confluence/client.go:25-26`, `:171-175`).

### US5 — One place decides the driver and the pool size (Priority P5)

Requirements: **FR-020**, **FR-021**, **FR-022**.

| Code range | What it is |
| --- | --- |
| `jmdb/internal/driver/driver.go:95-110` | `poolLimiter` hook plus `capPool` — the single pool decision for every engine except sqlite (FR-020) |
| `jmdb/internal/driver/postgres.go:113-114` | `limitPool` body replaced by `capPool(d.db, maxConns)` |
| `jmdb/internal/driver/clickhouse.go:143-144` | same |
| `jmdb/internal/driver/sqlite.go:57-65` | the sqlite rule stays local and deliberate: one connection regardless of `maxConns` |
| `jmdb/internal/cli/root.go:117-149` | `openActiveDriver` holds the single connect/close/error-classification path; `activeDriver` and `activeDriverLimited` are now two one-line callers (FR-020) |
| `jmdb/internal/cli/analytics.go:365` | comment recording why `openSaved` takes an explicit alias and never falls back |
| `jmdb/internal/cli/complete.go:73` | comment recording why completion never prompts or bootstraps |

Tests: `jmdb/internal/driver/limitpool_test.go:45-58` (`Detect` → driver name for every URL shape), `:60-87` (`limitPool` values per engine, non-positive input keeps the `database/sql` defaults, sqlite pinned to 1), `:89-98` (a pool-less driver does not panic — this replaces the deleted `TestLimitPoolDisconnected`), `:100-129` (`Open`/`OpenWithLimit` unsupported-URL error text). The pinning tests were written first and run green against the pre-refactor code, which is what makes FR-021 checkable: `capPool` and both `limitPool` bodies are at 100% coverage.

Notes: `jmdb/internal/driver/audit_pool_test.go` lost `TestLimitPoolDisconnected`; the equivalent assertion moved to `limitpool_test.go:89-98`. Nothing else was dropped.

### US6 — Stop carrying dead packaging recipes (Priority P6)

Requirements: **FR-023**, **FR-024**, **FR-025**.

Deleted after the reference audit: `nix/package.jmdb.nix`, `nix/package.jget.nix`, `nix/package.jmmail.nix`, `nix/package.jconf.nix` (217 lines total). Kept, because every tool build and every install path reaches them: `nix/package.nix` (one `buildGoModule` recipe for all four tools), `nix/home-manager/{jmdb,jget,jmmail,jconf}.nix`, `nix/system/{jmdb,jmmail,jconf}.nix`, `flake.nix` outputs.

The audit result is recorded in `tasks.md` → "Execution notes" (rows `T037`–`T038`): zero references to the four per-tool recipes across repo, flake outputs, modules and docs. This review re-ran the search; see "Verification performed for this review".

### US7 — Decide whether secret scrubbing is shared (Priority P7)

Requirements: **FR-026**, **FR-027**. Outcome: **keep local**, no code moved.

| Code range | What it is |
| --- | --- |
| `specs/improvements/scrubbing-decision.md:1-35` | the inventory: seven rules, each with its file:line, what it removes and its consumer; the four blocking differences; the commitment for future rules; the verification command |

Rule-to-consumer mapping covers `jmdb/internal/driver/redact.go`, `jmdb/internal/store/write.go`, `jmmail/internal/errs/errs.go`, `jget/internal/cli/credentials.go` and `lib/secret/secret.go`. FR-027 holds by non-action: no scrubbing code and no error-text assertion was touched by this batch, which the `jmdb`/`jmmail`/`jget` suites confirm.

### US8 — Cover the shared HTML conversion once (Priority P8)

Requirements: **FR-028**, **FR-029**. Production code unchanged (`lib/htmlmd/htmlmd.go`).

| Code range | What it is |
| --- | --- |
| `lib/htmlmd/htmlmd_test.go:13-33` | `bodyOf` builds the node shape both callers hand to `ToMarkdown` — no fixture borrowed from `jget` or `jconf` |
| `lib/htmlmd/htmlmd_test.go:35-200` | `TestToMarkdown`, table-driven, 30 cases: headings, paragraphs, line break and emphasis, blockquote, unordered/ordered/nested lists, list item with inline code, four link cases, two image cases, inline code, two fenced-code cases, table, table cell entity, collapsed whitespace, entities, stray closing tag, unclosed paragraph, bare list item, empty paragraph, plain text, empty fragment (FR-028) |
| `lib/htmlmd/htmlmd_test.go:202-228` | `TestTidy`: blank edges trimmed, blank runs squeezed, textless links dropped |

FR-029 evidence is in `tasks.md` → `T044`: five temporary mutations across distinct case classes each failed a named test, then were reverted (`ae6b6af` touches the test file only).

## Cross-cutting

| Code range | What it is |
| --- | --- |
| `skills/jmdb/SKILL.md:54,63-64,73,80-83,111-112,116-123,213,222` | `find` in the workflow and the command table; `exec --file` examples; the one-`affected:N` rule, the conflict/empty/no-input error texts, `exec-file` unchanged (FR-030, FR-031) |
| `skills/jmmail/SKILL.md:107-130` | the `conversation` section: usage, summary line, `omitted`/`fallback`/`resync_required`, grouping rule, cache-only guarantee (FR-030) |
| `jmdb/README.md:38,44` | user-facing examples for `find` and `exec --file` |
| `jmmail/README.md:58` | user-facing example for `conversation` |
| `llms.txt:51` | the offline-command list gains `conversation` |

FR-031 (no contract drift) is covered by the pinning tests and by a contract walk-through: `contracts/jmdb-find.md`, `contracts/jmdb-exec.md` and `contracts/jmmail-conversation.md` describe what the code now does, including the three corrections recorded in `tasks.md` (shared date layout, unknown `-f` renders as text like every jmmail command, lock contention maps to `busy`).

## Verification performed for this review

All commands run in this worktree. The host has no `gcc`, so every Go command ran inside the dev shell; `go build` needs no cgo for `jmdb`/`jmmail`/`jconf`.

| Command | Result |
| --- | --- |
| `nix develop --command go build ./jmdb/cmd/jmdb ./jmmail/cmd/jmmail ./jconf/cmd/jconf` | PASS |
| `nix develop --command go test ./lib/htmlmd/... ./jmdb/internal/driver/... ./jmdb/internal/cli/... -count=1` | PASS |
| `nix develop --command go test ./jmmail/... ./jconf/... -count=1` | PASS |
| seeded sqlite smoke: `connect`, `use`, `exec --file`, `find order`, `find total --columns`, `find order --tables -f jsonl`, `find zzzz`, both restriction flags, conflict/empty/no-input `exec` | PASS, output matches `contracts/jmdb-find.md` and `contracts/jmdb-exec.md` exactly (`table,,order_items,,`, `column,,orders,total,REAL`, `exit=2` on the three usage errors, `[]` for an empty json answer) |
| `rg -n "package\.(jmdb\|jget\|jmmail\|jconf)\.nix"` over the worktree | no matches — the deleted recipes have no reference (FR-023) |
| `rg -n "package-jmdb\|package-jget\|package-jmmail\|package-jconf"` | no matches |

Not re-run here: `make lint`, `nix build .#<tool>` and the live-engine suites (no docker, no engines configured). `tasks.md` records them green on the batch branch.

## Deviations and open items

1. **`testing.md` and this file are in English**, not Russian as the artifacts skill asks: the repo constitution (Principle V) and `AGENTS.md` set specs and technical docs to English, and the project file wins.
2. **T048 (manual quickstart pass) is still open.** `quickstart.md` itself has three defects that block a literal copy-paste, and they are not fixed here because only `review.md` and `testing.md` may be touched in this pass: `connect` takes `--as`, not `--alias`; a sqlite URL needs `sqlite:///abs/path` (the quickstart's `sqlite:/abs/path` fails with `error:conn_error|enable sqlite foreign keys: unable to open database file (14)`); the quickstart writes the jmmail prefix as `JMMMAIL_*`, while the real prefix is `JMMMAIL` (`jmmail/internal/config/config.go:28`). `testing.md` uses the working forms.
3. **US2 acceptance scenario 6 (read-only connection refuses `--file`)** is not implemented: it depends on `specs/jmdb-readonly-provider/`, untracked on this branch. Documented as inherited in `contracts/jmdb-exec.md`, and no requirement of this batch is marked done for it.
4. `jmdb version` / `jmmail version` print `dev` for a plain `go build` (no `ldflags`); the flake build injects the version. Pre-existing behaviour, untouched.

## Diff lines not mapped to a requirement

| Change | Why it is there | Verdict |
| --- | --- | --- |
| `jmdb/internal/driver/helpers.go:21-22` — `queryRows` drops `args ...any` | the new `catalog()` calls it, and the variadic parameter had no caller passing anything (`postgres.go:239`, `sqlite.go:254`, `helpers.go:88,106`) | dead-parameter removal, rides on FR-003; no behaviour change |
| `jmdb/internal/cli/analytics.go:365`, `jmdb/internal/cli/complete.go:73` — comment-only | records the two intentional divergences left after the active-driver consolidation | FR-020 supporting evidence, no code change |
| `jmmail/internal/cache/writer.go:322-362` — `COALESCE(NULLIF(...))` on the three ids | an incremental sync may omit a field it sent before; overwriting would drop a conversation link | the spec's "provider changes the id after a re-sync" edge case (FR-015) |
| `jmdb/internal/cli/audit_internal_test.go:36-38,128-142` — `execAffected`/`execErr` hooks on `fakeDriver` | the new input-source tests need a scriptable `Exec` | test double for FR-006/FR-009 |
| `jmmail/internal/cache/cache_test.go:86` — version assertion `2` → `3` | the schema version moved | FR-014 |
