# Tasks: shared jconf/jget/jmmail navigation and jconf snapshot editing

**Input**: [spec](spec.md), [plan](plan.md), [research](research.md), [model](data-model.md), [selection](contracts/selection.md), [CLI](contracts/cli.md), [validation](quickstart.md).

**Tests**: Fixture-only. Approve failing behavior tests before each implementation group. Follow constitution V for scoped task commits with test coverage after approval; never push.

## Phase 1: Setup

- [X] T001 FR-011 Isolate project directory, HOME, XDG and upgrade checks and add counting HTTP fixtures for 100kB pages, mutable metadata and errors in jconf/internal/cli/root_test.go; verify existing tests remain green.

## Phase 2: Foundations

### Tests first

- [X] T002 [P] FR-001 FR-002 Add failing tests for project/global/explicit location, unsafe lock descriptors (no PID write via link), unsafe names, URL identity, modes, links, binding mismatch, corrupt pairs, interrupted rename, title ambiguity and competing processes, real git add . exclusion in temporary repositories (existing/new config, temp files, tracked paths and conflicting ignores) in jconf/internal/cache/snapshot_test.go.
- [X] T003 [P] FR-003 FR-004 Add failing expand/query, ID/title, mismatched records, missing/null versus empty storage.value, metadata without bodies, oversize and typed status tests including 401/403/404/409/429/5xx in jconf/internal/confluence/page_test.go and jconf/internal/confluence/client_test.go.
- [X] T004 [P] FR-005 Add failing tests for target selection without token/Vault and unit-level offline release notifier guard with explicit argv and simulated TTY (no flag parsing yet) in jconf/internal/cli/client_test.go and jconf/internal/cli/root_test.go.
- [X] T005 [P] FR-002 Test descriptor ownership, timeout, failure cleanup, Unlock and existing path behavior in lib/lockfile/lockfile_test.go.
- [X] T006 [P] FR-007 FR-012 Test syntax, zero, overflow, inverted and open bounds, Unicode, empty text, blank lines, CRLF, final LF and exact byte intervals in lib/textselect/range_test.go.
- [X] T007 [P] FR-007 FR-012 Test golden ATX/Setext outlines, nesting, formatted titles, quotes, lists, duplicate names, fences, empty outline and original subtree bytes in lib/mdselect/heading_test.go.

### Implementation after T002–T007 approval

- [X] T008 [P] FR-002 Extract descriptor acquisition into lib/lockfile/lockfile.go and delegate from the existing path API, preserving ownership, timeout and PID semantics.
- [X] T009 [P] FR-003 FR-004 Add metadata-only requests and current body presence decoding in jconf/internal/confluence/model.go with full response validation in jconf/internal/confluence/page.go; preserve numeric status and existing error classification in jconf/internal/confluence/client.go.
- [X] T010 [P] FR-005 Split configuration from credential resolution in jconf/internal/cli/client.go and skip upgrade notification before offline execution in jconf/internal/cli/root.go.
- [X] T011 [P] FR-007 FR-012 Implement neutral range parsing and original byte indexing per contracts/selection.md in lib/textselect/range.go.
- [X] T012 [P] FR-001 FR-002 Implement cache/.gitignore protection and tracked-path refusal before sensitive writes, confined no-follow lock opening and descriptor validation before calling the API from T008, scoped roots, server binding, private atomic Markdown/sidecar persistence, integrity checks, locking, revision guard, invalidate and ID/title lookup in jconf/internal/cache/snapshot.go per data-model.md.
- [X] T013 [P] FR-007 FR-012 Implement Goldmark top-level heading spans, plain titles, outline and unique subtree using T011 in lib/mdselect/heading.go.

**Checkpoint**: T012 needs T008. T013 needs T011. Verify all foundation tests before CLI integrations.

## Phase 3: User Story 1 - Verified jconf local copy (P1, MVP)

**Independent test**: Quickstart steps 1–2 and the US1 part of step 6. Verify default and custom caps, repeated probes and fallback.

- [ ] T014 [P] [US1] FR-001 FR-003 FR-004 FR-005 Test 100kB cold fetch at default and custom caps, exact dropped-name warnings on cold/hit/offline, lagging GET below probe, cold/hit/reload, version regression returning :stale :error:upstream without replacement, --no-cache with permitted and forbidden -o, ten probes, raw storage, URL/tiny/title lookup, fresh labels, all remote error categories, no valid fallback, bypass, path, offline miss, end-to-end notifier suppression and incompatible options in jconf/internal/cli/page_cache_test.go.
- [ ] T015 [P] [US1] FR-006 FR-002 Test text/JSON/JSONL tags, path and header retention, UTF-8 caps including 80-byte -o regression and tiny budgets, alias protection and secret-free diagnostics in jconf/internal/output/output_test.go and jconf/internal/cli/page_test.go.
- [ ] T016 [P] [US1] FR-001 FR-010 Test a delayed incidental GET racing delete (no resurrection), offline miss after failed post-publish refresh including replica below confirmed revision, preservation of concurrent equal/newer copies after delayed refresh failure, warning on failed removal, incidental reads including attachment download --all and images (not upload), children content, historical exclusion, create/update/section/move/copy refresh, partial copy attachment failure without retry or cache changes, delete, preview, failed write and post-commit refresh failure in jconf/internal/cli/page_lifecycle_test.go.
- [ ] T017 [US1] FR-001 FR-002 FR-003 FR-004 FR-005 Implement lookup, mode validation, origin checks, locked probe/fetch, complete conversion with persisted dropped names and Markdown warning replay, probed minimum version, metadata merge, regression guard and classified fallback in jconf/internal/cli/page_cache.go.
- [ ] T018 [US1] FR-006 Add opt-in page status payload, protected tags, path and byte-budget handling to jconf/internal/output/output.go; preserve non-page formatting.
- [ ] T019 [US1] FR-002 FR-005 FR-006 Wire page get flags, metadata, clean -o with destination checks and staged emission in jconf/internal/cli/page.go and jconf/internal/cli/source.go.
- [ ] T020 [US1] FR-001 Lock before HTTP through save (skip save when lock unavailable) for live current read results from resolvePage, children --content and downloadPageTarget (download --all and images, never upload) without polluting preview or history in jconf/internal/cli/source.go, jconf/internal/cli/page_read.go and jconf/internal/cli/attachment.go.
- [ ] T021 [US1] FR-010 Skip partial copies on attachment errors; refresh only confirmed page mutation destinations with matching ID and revision at least the acknowledged version, invalidate deletes; on refresh failure recheck under lock and invalidate only revisions below the acknowledged version, warn on invalidation failure, scrub warnings and preserve publish exit on refresh failure in jconf/internal/cli/page.go and jconf/internal/cli/page_cache.go.

**Checkpoint**: Approve T014–T016 before T017. Existing page writes refresh safely before adding new edit forms.

## Phase 4: User Story 2 - Navigate jconf Markdown (P2)

**Independent test**: Quickstart step 3 compares every selected line with a seeded local file.

- [ ] T022 [US2] FR-006 FR-007 FR-012 Test selector conflicts, duplicate and explicitly empty flags, invalid ranges, fenced headings, nested and ambiguous titles, raw rejection, offline, selection before cap, JSON bounds, tags and complete selected -o in jconf/internal/cli/page_select_test.go.
- [ ] T023 [US2] FR-007 FR-012 Bind page get selectors, validate syntax and conflicts early and call lib/textselect and lib/mdselect with the complete body in jconf/internal/cli/page.go.
- [ ] T024 [US2] FR-006 FR-007 Apply selection before output handling, report bounds and :partial in jconf/internal/cli/page.go and jconf/internal/cli/source.go.

**Checkpoint**: Approve T022 before T023. Check saved bytes and existing raw behavior.

## Phase 5: User Story 4 - Select jget content (P2)

**Independent test**: Quickstart steps 7–8. Select different parts of the same verified version.

- [ ] T025 [P] [US4] FR-012 FR-013 FR-014 FR-018 Test fetch-only registration, duplicates, empty inputs, all conflicts including bypass, raw refusal, late selections, -o, alias/overwrite rejection, --meta, JSON/JSONL, tokens, scrubbed finding counts outside selection, credential metadata and no-selector/context/submit regressions in jget/internal/cli/fetch_test.go.
- [ ] T026 [P] [US4] FR-012 FR-013 Test stdin and file selection after guards in jget/internal/cli/local_test.go and Git/Gist rendered-body selection in jget/internal/cli/git_route_test.go.
- [ ] T027 [P] [US4] FR-013 FR-014 FR-018 Test full archive across different selections, no-store, private/credential isolation, --offline, --at, 304, preserved guard report and transport/archive truncation through the CLI in jget/internal/cli/fetch_selection_test.go.
- [ ] T028 [P] [US4] FR-018 Test rendered-only hidden markup, original findings, DOM parse and signature engine failures versus a clean scan for live/local reads in jget/internal/fetch/fetch_test.go and jget/internal/guard/guard_test.go. Test legacy, focused, JSON subtree, raw, bypassed, empty clean report, incompatible policy/build, damaged Markdown and report, forced online refetch without validators and offline refusal including --at, strong unverified baseline versus weaker live result, unchanged Markdown on HTTP 200 with changed hidden findings, keepStronger and dedup in jget/internal/fetch/cache_test.go and jget/internal/archive/archive_test.go.
- [ ] T029 [US4] FR-018 Carry actual browser SourceMarkup and retain original checks. Propagate explicit parser/engine completion through jget/internal/guard/scan.go, jget/internal/fetch/local.go and jget/internal/fetch/fetch.go; refuse selected incomplete scans before output or store. Define optional scan evidence in jget/internal/archive/version.go and populate it only on successful dual scans in jget/internal/fetch/fetch.go, binding the entire rendition and report to unprojected rendition provenance, effective action and guard revision.
- [ ] T030 [US4] FR-018 Enforce selector-specific eligibility including rejection of projected/mismatched renditions, no-store, credentials, integrity, offline and historical errors before revalidation and delivery in jget/internal/fetch/cache.go and jget/internal/fetch/fetch.go. Keep a separate rank-only baseline for unservable candidates and prevent weaker appends. Compare full evidence, report and truncation before selected dedup; surface fresh findings even if retaining a stronger view.
- [ ] T031 [US4] FR-012 FR-014 FR-018 Bind fetch-local selectors and preflight syntax, duplicate flags, effective focus and bypass conflicts before routing; pass selection requirement without changing cache keys in jget/internal/cli/fetch.go. Preserve context and submit.
- [ ] T032 [US4] FR-012 FR-013 FR-014 FR-018 Defer budget only for selections on fetchOne and doLocal paths in jget/internal/cli/fetch.go; adapt guarded envelope via shared packages, reject raw, preserve metadata, recalculate tokens and truncation, warn with finding counts and exclusively create safe selected -o destinations outside the archive in jget/internal/cli/selection.go.

**Checkpoint**: Approve T025–T028 before T029. Verify guarded selections never alter archived content.

## Phase 6: User Story 5 - Select jmmail message lines (P2)

**Independent test**: Quickstart step 9. Read a late range then an earlier range without backend calls or read-state writes.

- [ ] T033 [P] [US5] FR-015 FR-016 Test prefix/folder, duplicate and invalid flags before sync, empty bodies, --sync never with untouched backend, auto/force errors, lazy MIME, HTML conversion, full cache after selection, busy save, attachments and no-selector regressions with example.com fixtures in jmmail/internal/cli/commands_test.go.
- [ ] T034 [P] [US5] FR-015 FR-016 FR-017 Test atomic body/MIME persistence and rejected SQL updates leaving all original fields intact in jmmail/internal/cache/cache_test.go. Test late lines, UTF-8, --body-bytes, JMMMAIL_BUDGET, JSON escaping, JSONL framing, header-only budget failure, failing and short stdout writers in every format with no MIME save, metadata, notes and actual truncation in jmmail/internal/cli/read_selection_test.go.
- [ ] T035 [US5] FR-015 FR-016 Bind --lines only for read, validate via lib/textselect before sync, enforce selected cache-only mode, preserve classified fetch errors and existing no-selector fallback in jmmail/internal/cli/read.go.
- [ ] T036 [US5] FR-015 FR-017 Apply ranges to full BodyText, implement UTF-8 body limiting and final staged byte-budget rendering including notes and structured flags in jmmail/internal/cli/read_selection.go.
- [ ] T037 [US5] FR-015 FR-016 FR-017 Connect selected views to checked stdout writes (exit 1 for short writes or errors); only after success save original MIME/body/converted via a single checked UPDATE in jmmail/internal/cache/writer.go called from jmmail/internal/cli/read.go. Verify no remote writes, secret lookups offline or partial cache entries.

**Checkpoint**: Approve T033–T034 before T035. Keep mail text independent of Markdown.

## Phase 7: User Story 3 - Safe jconf partial publishing (P3)

**Independent test**: Quickstart steps 4–6. Compare intact source, preview and successful publication.

- [ ] T038 [P] [US3] FR-008 FR-009 Add failing golden splice tests for paragraphs, Unicode literals, empty replacement, escaping, entities, repeated matches, layouts, tables, code and adjacent macros in jconf/internal/content/md/patch_test.go.
- [ ] T039 [P] [US3] FR-009 Test fresh source, pinned version+1, 409 without retry, one PUT on same-origin 307/308 with no redirect follow, preview equivalence and zero unsafe PUTs in jconf/internal/confluence/page_test.go.
- [ ] T040 [P] [US3] FR-008 FR-009 FR-010 Test foreign origin, wrong port/scheme, base-path lookalikes, traversal and userinfo rejected before page requests for preview and publish, late replacement visible with --max-bytes 0, flag conflicts, rejection of title-only and mismatched IDs, missing pins, body sources, stale/offline rejection, preview, successful refresh and failure isolation for both new forms in jconf/internal/cli/page_patch_test.go.
- [ ] T041 [US3] FR-008 FR-009 Implement shared lib/textselect ranges, conservative tokenizer spans, uniqueness, marker proof, escaped literals and verified diff in jconf/internal/content/md/patch.go per plan.md.
- [ ] T042 [US3] FR-009 Prevent page update redirect replay in jconf/internal/confluence/client.go and reuse live readForWrite and section-style splice/preview to send a single pinned update with no conflict retries in jconf/internal/confluence/page.go.
- [ ] T043 [US3] FR-008 FR-009 FR-010 Wire new flags, validate original origin and base path before pageref.Parse for both preview and publish, require ID-bearing refs, verify returned ID, validate exclusions, preserve existing update forms and route success through T021 in jconf/internal/cli/page.go.

**Checkpoint**: Approve T038–T040 before T041. No implicit whole-body replacement.

## Phase 8: Polish and gates

- [ ] T044 [P] FR-011 Document local-first flow, private cache, flags, limits, account isolation and revocation exposure in jconf/README.md in Russian.
- [ ] T045 [P] FR-011 Update skills/jconf/SKILL.md in English with --path first, read-only local tools, tags, stale disclosure, no automatic stale/offline edits, live pins and origin-safe preview examples with --max-bytes 0 and checks of late edits.
- [ ] T046 [P] FR-012 FR-013 FR-014 FR-018 Document verified archive limitations, safe -o, rendered lines, conflicts, archive semantics, limits and examples in Russian in jget/README.md.
- [ ] T047 [P] FR-012 FR-013 FR-014 FR-018 Document guard status, archive rejection, safe -o, fetch-only selection, preserved guards, raw limitations, conflicts and costs in English in skills/jget/SKILL.md.
- [ ] T048 [P] FR-015 FR-016 FR-017 Document mail line ranges, plain text, cache-only selected reads, body/response budgets and errors in Russian in jmmail/README.md.
- [ ] T049 [P] FR-015 FR-016 FR-017 Document late lines, --sync never scope, body absence and truncation in English in skills/jmmail/SKILL.md.
- [ ] T050 FR-011 FR-001 FR-006 FR-007 FR-009 FR-010 FR-012 FR-013 FR-014 FR-015 FR-016 FR-017 FR-018 Run specs/jconf-page-cache/quickstart.md including cross-CLI parity for all common fixtures, skill-only walkthrough, race, coverage, make jconf-check, make jmmail-check, make jget-test, make test, make lint and nix build .#jconf .#jget .#jmmail; record results in the implementation report.

## Dependencies & Execution Order

T001 first. Foundation tests then implementations as marked. US1 needs T012 and T009–T010. US2 uses US1 and shared selectors. US4 needs the shared selectors but no jconf code. US5 uses T011 independently. US3 starts only after US1 refresh, US2 ranges and both US4 and US5 integrations pass. Within stories follow ID order except the parallel batches. T050 follows all stories and documentation.

## Parallel examples

Foundation: T002–T007 then T008–T011 then T012–T013. US1: T014–T016. US2 is serial; US4 tests T025–T028 and US5 tests T033–T034 may run alongside it. US3: T038–T040 only. T041–T043 are sequential after test approval; T050 is never parallel. Polish: T044–T049.

## Implementation Strategy

Validate the jconf MVP at T021. Deliver all three consumers together before enabling edits. Keep the existing jget archive and jconf cache separate. Backlog only: --grep/--context (external rg/grep versus native Go).
