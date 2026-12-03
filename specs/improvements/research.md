# Research: Improvement batch for the agent CLIs

Feature: `specs/improvements/spec.md` · Branch: `feat/improvements`

Format: Decision / Rationale / Alternatives (with the reason each was rejected).

## R1 — jmdb schema name search (`find`)

**Decision.** New command `jmdb find PATTERN` with `--tables`, `--columns`, `-f/--format` (default `csv`), `--limit` (default 20), `--pretty`. It renders schema objects as a normal result set through `jmdb/internal/format/format.go` (`format.Rows`). Metadata comes from one new driver method, `Catalog() ([]driver.Object, error)`, implemented per engine by a single catalog query:

- sqlite: `sqlite_master` joined with the `pragma_table_info()` table-valued function.
- postgres: `information_schema.columns` joined with `information_schema.tables` (gives object class and schema name).
- clickhouse: `system.columns` joined with `system.tables` (gives database and engine-derived class).

Matching is case-insensitive literal substring over object names and column names, evaluated in Go on the returned catalog, exactly once for every engine. Result columns: `kind` (`table`/`view`/`column`), `schema`, `object`, `column`, `type`. `--tables` and `--columns` are mutually exclusive.

**Rationale.** The question "where is this name?" is answered today only by `schema` with no argument, which emits every table's full column list — the exact dump the feature removes. The existing `Tables()` + `Columns(table)` pair cannot serve it: it has no object class (views are indistinguishable), no schema name, and costs one round trip per table. Matching in Go, not in SQL, keeps the semantics identical across three engines instead of three dialect `LIKE` variants with different escaping and case rules — FR-003 asks for one meaning, not one query. Rendering through `format.Rows` reuses the streaming, `--limit` and byte-budget behaviour agents already parse, instead of inventing a fifth output shape.

**Alternatives rejected.** (a) `Tables()` + `Columns()` loop — N+1 round trips, no view/schema information. (b) Filtering inside SQL with `LIKE`/`ILIKE` — three escaping and case behaviours to keep in sync, and SQLite's `LIKE` is ASCII-only; the same pattern would answer differently per engine. (c) A `--grep`-style regex flag — a new contract for a job substring matching already does, and a backtracking regex over a catalog is a latency foot-gun. (d) Extending `schema` with `--filter` — overloads an existing command's contract; `schema` output is a per-table line format, not a result set.

## R2 — jmdb SQL input from a file or stdin

**Decision.** Add only `--file PATH` (`-` = stdin) to `jmdb exec`, resolved by the existing `sqlSource`/`readSQL`/`splitSQL` helpers in `jmdb/internal/cli/source.go`, which the query commands already use. With `--file`, every statement runs in order and the sum is printed once as `affected:N`. Inline `exec` keeps its current single, unsplit statement. `exec-file` is untouched. `exec` gains `cobra.ArbitraryArgs` and the "no input" case now fails through `sqlSource` with `requires SQL or --file` (exit 2) instead of Cobra's argument-count error.

**Rationale.** The plumbing exists and is already tested for reads; the write path was simply never wired to it. Empty input, conflicting input and unreadable file already produce explicit usage errors with no writes performed, which is exactly what the spec demands. Summing matches `exec-file`'s established output so agents that switch between the two see the same contract.

**Alternatives rejected.** (a) Making `exec` subsume `exec-file` and deleting it — a contract removal, explicitly out of scope for this batch. (b) Reading stdin implicitly when no argument is given — an interactive command would then hang waiting for a terminal, which the constitution forbids. (c) A new `apply` command — a third name for the same job.

## R3 — jmmail conversation view

**Decision.** Cache schema version 2 → 3 adds three nullable columns to the messages table: `conversation_id`, `message_id`, `in_reply_to`. Existing version-2 caches are upgraded in place with `ALTER TABLE ... ADD COLUMN` inside one transaction under the cache's exclusive lock, on the next open by any command. The stale-cache deletion policy stays for older versions; an unknown *newer* version is never deleted — the tool reports an error and leaves the file intact. Capture during sync:

- EWS: add `t:ConversationId` to the `Default` item shape in `jmmail/internal/mailbox/ews/soap.go` and parse it in `rawItem` (`ews/parse.go`).
- IMAP: store `Envelope.MessageId` and `Envelope.InReplyTo[0]` from the already-fetched envelope.

Grouping key, in order: `conversation_id`; else the first `in_reply_to`; else the message's own `message_id`; else the message alone. Command: `jmmail conversation <id|prefix>` reusing the existing short-id resolution and output formats. Members ordered by date, then folder, then short id; default 20 like every other jmmail listing, hard cap 100, with an exact `omitted` count. Text mode prints one summary line carrying `omitted`, `fallback` and `resync_required`, then one line per message with `id`, `folder`, `subject`, `sender`, `date`. JSON carries those fields plus `messages`; JSONL emits one summary record then message records. Every member from every folder is included; reads stay on the cache and never write to the server.

**Rationale.** EWS exposes a native conversation identifier, so no reconstruction is needed there. The IMAP library exposes `MessageId` and `InReplyTo` in the envelope it already fetches and exposes no `References` list, so one-hop parent grouping is the honest maximum without extra header fetches. In-place `ALTER TABLE` satisfies "no stored messages lost" cheaply and atomically; bumping the version and deleting the file (the current policy) would silently empty every offline cache. `fallback` and `resync_required` make the degraded cases visible instead of pretending full RFC threading.

**Alternatives rejected.** (a) Bump the version and drop the cache — loses offline data, violates FR-014. (b) Store a resolved `thread_root` id — requires graph traversal and rewrites on every sync; a key plus a query is enough for a read-only view. (c) Additional IMAP header fetch for `References` — one extra round trip per message to improve completeness nobody asked for; recorded as `shortcut` in the code. (d) Grouping only by subject — corrupts unrelated mail with the same subject.

## R4 — jconf HTTP scenario coverage

**Decision.** Add stdlib `httptest` scenarios under `jconf/internal/confluence/` (`scenarios_test.go` plus a scripted-server helper) covering: rejected credentials, two-page pagination, cross-host redirect refused, same-host redirect cap (`maxRedirects`), upstream error status, and a body over `maxResponse`. Add one CLI-level test under `jconf/internal/cli/` asserting exit status and secret-free stderr. The existing `make test` target discovers both; no new make target, no new dependency.

**Rationale.** The repo's own style is stdlib plus inline `httptest`, and the constitution forbids live servers in the default suite. `make test` already runs `go test ./...`, so ordinary `_test.go` files give the coverage without a parallel harness. Redirect policy and the response cap stay hardcoded — the scenarios pin today's behaviour; making them configurable would add contract surface no agent asked for.

**Alternatives rejected.** (a) A `jconf/tests` integration suite in the style of `jget/tests` — that harness exists for live-provider checks; these scenarios are offline and belong next to the client. (b) A shared fake-server package in `lib/` — one consumer, and the constitution puts a helper in `lib/` only when two tools need it byte for byte. (c) `gock`/`httpmock`-style library — a new dependency for what `httptest` does.

## R5 — jmdb driver and pool-limit consolidation

**Decision.** Pin the current behaviour first with tests that assert resolved values, pool limits and full error text for every engine/configuration pair, then move the byte-identical `limitPool` bodies from `jmdb/internal/driver/postgres.go` and `clickhouse.go` into one private helper in `jmdb/internal/driver/driver.go`. Keep SQLite's divergent rule local. Audit `jmdb/internal/cli/root.go` for the active-driver decision and consolidate only copies that are identical after normalisation; differing ones keep their own code and gain a one-line comment saying why.

**Rationale.** `Open`/`OpenWithLimit` are already layered, so the real duplication is the two `limitPool` bodies and whatever the CLI repeats. Tests first is the only way to prove "identical behaviour and error text" rather than assert it.

**Alternatives rejected.** (a) Push a `limitPool` method onto the `Driver` interface — the interface is about SQL and metadata; pool sizing is an `*sql.DB` concern and one engine must stay special. (b) Refactor the CLI's connection resolution at the same time — mixes a behaviour risk into a no-behaviour-change task.

## R6 — Packaging recipe audit (nix)

**Decision.** Prove reachability by searching every identifier in `nix/package.{jmdb,jget,jmmail,jconf}.nix` — file names, `callPackage` targets, `pkgs.` attributes, `postInstallExtra` names — across the repo, `flake.nix` outputs, the home-manager/system modules, and the documented install routes. Delete only the files whose identifiers appear nowhere. Then build every flake output and evaluate each module with a minimal configuration, and run each installed binary's `version`.

**Rationale.** File-name-only greps miss indirect imports; the audit promised in the candidate list is about reachability, not about strings. Building is the only proof that the shared recipe still covers every tool.

**Alternatives rejected.** (a) Deleting all four because a filename grep came back empty — unsafe without checking module references and documented install paths. (b) Keeping them "just in case" — the debt the candidate exists to remove.

## R7 — Secret scrubbing: share or keep local

**Decision. Keep local.** Record the decision in `specs/improvements/scrubbing-decision.md`: every rule, its consumer, its tests, and the blocking differences. No code moves.

**Rationale.** The four implementations scrub different things with different shapes: `jmdb/internal/driver/redact.go` redacts credentials inside a DSN while keeping the host for diagnostics; `jmmail/internal/errs/errs.go` scrubs server tokens from provider errors; `jget/internal/cli/credentials.go` scrubs user:password from URLs and raw argv-adjacent values; `lib/secret/secret.go` keeps secrets out of argv and logs entirely. Sharing them means either one function with modes (constitution III: differing semantics stay local) or a common denominator weaker than what `jmdb` and `jget` do today. The candidate list itself says avoid a broad refactor unless reuse pays for itself — it does not.

**Alternatives rejected.** (a) A `lib/scrub` package with per-tool policies — the policies are the tools' own error contracts; moving them makes every tool's error text depend on a shared file. (b) Moving only the URL scrubber — one consumer pattern with two call sites that differ (`scrubURL` keeps the scheme, `scrubRaw` does not).

## R8 — Shared HTML conversion tests

**Decision.** Add `lib/htmlmd/htmlmd_test.go`, stdlib table-driven, fixtures written for this package: headings and paragraphs, lists, links, inline and fenced code, tables, whitespace and entities, malformed HTML. Assert current output exactly. Then prove the tests bite by making at least five temporary mutations across distinct case classes, recording the failing test names, and reverting. Conversion behaviour does not change.

**Rationale.** The package has no tests today; both consumers test it indirectly, which means a change lands green in one tool and silently wrong in the other. Golden assertions on current output are the cheapest way to freeze a contract two tools share.

**Alternatives rejected.** (a) Reusing a consumer's fixtures — they encode that tool's post-processing, not the shared conversion. (b) Adding a golden-file tree — nine inline cases do not justify a directory and a `-update` flag.

## Open risks

1. **Catalog parity**: engine permissions, view classification and ClickHouse catalog variants may differ from the single-query assumption. Verify against live engines before fixing SQL; the driver method is the seam that absorbs a per-engine correction.
2. **Cache migration under concurrent readers**: an interrupted migration or a reader holding the old schema must not lose data. One transaction, exclusive lock, and a test that kills the upgrade halfway.
3. **IMAP thread completeness**: `InReplyTo` alone cannot rebuild References-only threads. Do not claim full threading; single-message fallback must be reported, not hidden.
4. **Large conversations**: exact omission counts and message scanning can be expensive. Bound output and assert time/memory on a large fixture.
5. **Contract drift**: `find`, `exec --file` and `conversation` are additive, but `exec` with no arguments now produces a different usage error (R2). It is documented in `contracts/jmdb-exec.md` and in the tool's skill file.
