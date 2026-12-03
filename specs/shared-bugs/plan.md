# Implementation Plan: Cross-Tool Bug Batch

**Branch**: `fix/shared-bugs` | **Date**: 2026-12-03 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/projects/jmarkin/wt/shared-bugs/specs/shared-bugs/spec.md`

## Summary

Eighteen candidate defects from a static review, spread over four CLIs and the shared library. Each one is gated on reproduction before any production change (FR-019), so the plan is built as five increments whose first task is always a failing test. One defect class is genuinely shared — secret scrubbing — and moves into `lib/errs`; everything else stays inside the tool that owns it.

Two candidates are already partly refuted by the audit: `jmdb`'s limit detection does handle limits inside string literals, and `jmmail`'s `--field` flag does reject unknown values. Both become ratifying tests and change no code. The plan assumes at least one more such refutation will surface during reproduction.

## Technical Context

**Language/Version**: Go 1.26.10 (`go.mod`)

**Primary Dependencies**: cobra (CLI), `google/uuid`, ClickHouse and PostgreSQL clients, `azuretls` with HTTP/3 for jget's impersonated transport, YARA-X through cgo for jget only. No new dependency is introduced by this feature.

**Storage**: SQLite (jmdb target engine, jmmail cache), PostgreSQL and ClickHouse (jmdb targets). No schema change; the mail cache's epoch handling changes, not its schema.

**Testing**: `go test` with the standard library only, colocated `*_test.go`, per-tool `testdata/`, `httptest` for servers. `-race` for the two concurrency candidates. Fuzzing is available in the toolchain if a scanner needs it and is not required by this plan.

**Target Platform**: Linux, macOS and Windows binaries; jget builds with cgo on release, other tools without.

**Project Type**: CLI monorepo, one Go module, four binaries plus a shared library.

**Performance Goals**: No regression. Two bounded-resource requirements: the compressed-body read must stay bounded (FR-007) and the mail cache must not grow without a cap (FR-004).

**Constraints**: The agent contract — exit codes, flag names, JSON keys, text layout, installed skill paths — changes only as authorized by AC-01…AC-08. No test may reach the internet or a live server. `gocognit` 15, `gocyclo` 10, `funlen` 100 are binding, which rules out a giant single-pass SQL scanner in one function.

**Scale/Scope**: 18 candidates, 4 tools, roughly 15 production files and as many new or extended test files. No public API and no installed-skill change.

## Constitution Check

| Principle | Verdict | Note |
| --- | --- | --- |
| I. Agent contract is the interface | Pass | Eight contract changes, each enumerated as AC-01…AC-08 in the spec; nothing rides along. Text diagnostics keep their layout; only the truncation notice's number changes, which FR-017 requires. |
| II. Test-first | Pass | Every increment opens with a failing test (T0xx pairs below). No test touches the internet: `httptest`, a simulated mailbox and in-process SQLite serve every case. Coverage floor 80% for changed packages, `cmd/*` and `internal/cli` exempt — but the two CLI files that receive real logic (`jmdb/internal/cli/query.go`, `jmmail/internal/cli`) get explicit tests rather than relying on the exemption. |
| III. One module, one library boundary | Pass | One helper moves to `lib/errs` (scrubbing), justified by two tools needing it byte-for-byte. Nothing else crosses a tool boundary: the SQL scanner, MIME classification, address unwrapping and redirect comparison stay local, because each has semantics only its own tool has. |
| IV. Security | Pass, and this is the point | Scrubbing covers every diagnostic; no secret is read from a file, logged, or written to chat; the address guard and the redirect comparison are tightened, never loosened. |
| V. Commit convention | Pass | Commits are English, one per task, `--no-verify`, with the co-author trailer. Push stays a human action. |
| VI. Quality gates | Pass | `make lint`, `make test`, coverage, and `nix build .#jget` (cgo path) are in the verification plan. |

No violation needs a Complexity Tracking entry.

## Project Structure

### Documentation (this feature)

```text
specs/shared-bugs/
├── spec.md                        # feature spec: 18 requirements, 7 authorized changes
├── plan.md                        # this file
├── research.md                    # R1–R18: one decision per candidate
├── data-model.md                  # Diagnostic, registry, origin, address, budget, epoch, triage
├── quickstart.md                  # per-increment manual verification, synthetic data only
├── tasks.md                       # task list, one task per requirement minimum
├── checklists/requirements.md     # spec quality checklist
├── windows-prompts.md             # FR-018 reproduction recipe, no code change
└── contracts/
    ├── error-scrubbing.md         # FR-001 redaction rules and proving tests
    ├── output-truncation.md       # FR-006/FR-017 document shape, AC-01/AC-02
    ├── connection-targets.md      # FR-010 accepted/rejected table, AC-03
    └── triage-table.md            # the 18-row deliverable, FR-019/SC-003
```

### Source Code (repository root)

```text
lib/errs/
├── errs.go                        # + Register, ResetSecrets, Scrub (moved from jmmail)
└── errs_test.go                   # + redaction cases, short-secret floor, URL user-info

jmmail/internal/errs/errs.go       # thin wrappers over lib/errs, call sites unchanged

jconf/internal/cli/root.go         # scrub at the single report() path
jconf/internal/config/config.go    # register the configured token at load
jconf/internal/confluence/client.go # origin comparison for redirects (FR-015)
jconf/internal/output/output.go    # structural trimming, kept_bytes accounting (FR-006/017)

jget/internal/client/ssrf.go       # unwrap NAT64/6to4/Teredo/IPv4-mapped (FR-002)
jget/internal/client/ssrf_test.go  # + transition-address table
jget/internal/client/transport_plain.go # bounded compressed+decoded read, address fallback
jget/internal/client/transport_azure.go # lock around HTTP3 toggle, same read rules
jget/internal/client/*_test.go     # + -race concurrency case, decompression cases

jmdb/internal/driver/sqlite.go     # RowCount quotes through Quote (FR-005)
jmdb/internal/driver/driver.go     # explicit scheme:// rejection (FR-010)
jmdb/internal/cli/query.go         # comment/literal-aware limit detection (FR-009)
jmdb/internal/cli/write.go         # dollar-quote state in the splitter (FR-011)
jmdb/internal/cli/source.go        # same splitter, same error
jmdb/internal/cli/analytics.go     # drop the quoted-name refusal (AC-07)
jmdb/testdata/                     # + dollar-quoted script fixture

jmmail/internal/sync/sync.go       # honour TookFullSync, transactional epoch swap (FR-003)
jmmail/internal/config/config.go   # validate the size setting (FR-004)
jmmail/internal/mime/mime.go       # quoted-printable, disposition precedence (FR-012/013)
jmmail/internal/mime/part.go       # attachment identity for text parts
jmmail/internal/cli/               # enum flag validation (FR-014)
jmmail/internal/mime/testdata/     # + MIME fixtures
```

**Structure Decision**: one increment per defect class, each closing several requirements in one tool, because the tests and the review share the same fixture. Scrubbing is the only cross-tool increment: it lands first because a second scrubber would otherwise grow before the first is unified, and because every later increment produces new diagnostics that must already be scrubbed.

## Increments

| # | Increment | Requirements | Story | Blocking order |
| --- | --- | --- | --- | --- |
| 1 | Shared scrubbing and jconf credential safety | FR-001, FR-015 | US1 | first: later increments emit new diagnostics |
| 2 | Address guard, dialer and concurrent fetch | FR-002, FR-016, FR-008, FR-007 | US2 | FR-002 before FR-016: fallback must only try validated addresses |
| 3 | SQL rewriting and connection targets | FR-005, FR-009, FR-010, FR-011 | US3 | independent of 1 and 2 |
| 4 | Mail cache, MIME and flag validation | FR-003, FR-004, FR-012, FR-013, FR-014 | US4 | FR-012 and FR-013 share MIME fixtures |
| 5 | Budgeted output and the Windows report | FR-006, FR-017, FR-018, FR-019 | US5, US6 | last: needs the scrubbed render path from increment 1 and closes the triage table |

## Complexity Tracking

No constitution violation. The three candidates for over-engineering, and why they stay:

- A hand-written SQL scanner instead of a regex. A regex cannot track nesting, comments and quoting across three dialects; the regex tried today is exactly the defect. Kept under the `gocognit`/`funlen` limits by splitting the state machine into a `state` type with one `step` method.
- Structural JSON trimming instead of byte slicing. Byte slicing cannot produce valid JSON, which is the requirement. The trimming lives behind `output.Render` and adds no public API.
- A transaction around the mail epoch swap. Without it, an interrupted resync leaves the mixed-epoch state the spec's edge cases forbid; the cost is one `Begin`/`Commit` in an existing path.

## Phase progress

| Phase | Output | Status |
| --- | --- | --- |
| 0 Research | [research.md](./research.md) — R1–R18, every unknown resolved against the current code | complete |
| 1 Design | [data-model.md](./data-model.md), [contracts/](./contracts/), [quickstart.md](./quickstart.md) | complete |
| 2 Tasks | [tasks.md](./tasks.md) | complete |
| 3 Analyze | reviewer pass over spec/plan/tasks | pending |

## Open questions carried to the gate

**Status: all five decided at the implementation gate on 2026-12-03.** Decisions below are binding for the tasks.

1. **FR-007 retained-count semantics on a damaged archive.** Decided: keep the distinction. Decompression that stops early because the decoded budget was reached reports truncation with the decoded byte count; an archive that is corrupt before that point stays a network error, because an agent may want to retry it.
2. **FR-018 delivery form.** Decided: reproduction recipe only, no production change. FR-018 forbids an unverified change to a bootstrap path every tool touches.
3. **FR-004 default when the setting is absent.** Decided: absent keeps meaning "no per-message cache limit"; only an invalid non-empty value is rejected (AC-05). A silent default cap would drop cached bodies users rely on.
4. **FR-008 if the race does not reproduce.** Decided: a single green `-race` run is not evidence of absence. The unlocked write is confirmed by inspection, the serialization change ships, and the test is written so it fails on the old code by construction. The item is not `refuted`.
5. **Scope fence.** Decided: nothing beyond the 18 candidates is fixed. AC-07 (dropping the `jmdb` analytics refusal) is the only "while we are here" change allowed, because it exists solely to work around the broken quoting FR-005 fixes.

## Original questions, as raised

1. **FR-007 retained-count semantics on a damaged archive.** When decompression stops early because the decoded budget was reached, the retained count is the decoded bytes emitted. When the archive itself is corrupt before that point, the plan keeps today's network error. Alternative: report truncation for any archive we did not read to its end. Recommended default: keep the distinction, because a corrupt archive is a different failure an agent may want to retry.
2. **FR-018 delivery form.** The Windows report is delivered as a reproduction recipe with no production change, because no Windows environment is available here. Alternative: implement the `CONIN$` fallback blind. Recommended default: recipe only — FR-018 forbids an unverified change to a bootstrap path every tool touches.
3. **FR-004 default when the setting is absent.** Absent means "no per-message cache limit" today, and the plan keeps that. Alternative: apply a default cap. Recommended default: keep absent-means-unlimited and reject only invalid non-empty values (AC-05), since a silent default cap would drop cached bodies users rely on.
4. **FR-008 if the race does not reproduce.** A single green `-race` run is not evidence. The plan treats the unlocked write as confirmed by inspection and keeps the serialization change with a test that fails on the old code by construction. Confirm this reading rather than allowing the item to be marked refuted.
5. **Scope fence.** Nothing beyond the 18 candidates is fixed, even when a neighbouring defect is visible. Confirm that the adjacent `jmdb` analytics refusal (AC-07) is the only "while we are here" change allowed.
