---
description: "Task list for the cross-tool bug batch (18 candidate defects)"
---

# Tasks: Cross-Tool Bug Batch

**Feature**: `specs/shared-bugs` | **Spec**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md)

**Artifacts**: [research.md](./research.md) · [data-model.md](./data-model.md) · [contracts/error-scrubbing.md](./contracts/error-scrubbing.md) · [contracts/output-truncation.md](./contracts/output-truncation.md) · [contracts/connection-targets.md](./contracts/connection-targets.md) · [contracts/triage-table.md](./contracts/triage-table.md) · [quickstart.md](./quickstart.md)

**Rule for every task pair**: the test task lands first and must fail for the stated reason. Its failing output is shown and the test file is approved before the implementation task starts — the constitution requires tests to be written *and approved* before implementation. A test that passes on today's code turns its requirement into `refuted` in the triage table and the implementation task is dropped, not faked.

**Commit policy**: one commit per completed task, English message, `--no-verify`, co-author trailer (constitution V). Push is a human action.

**Numbering**: task IDs are stable identifiers, not execution order. Phases and the dependency list at the end define what runs when; a later ID placed inside an earlier phase belongs to that phase.

## Phase 1: Setup

- [ ] T001 Review the 18-row skeleton already present in `contracts/triage-table.md`, and record the reproduction protocol above it: how a candidate is confirmed, refuted or marked unverified, and where the failing output is kept (FR-019, SC-003)
- [ ] T002 Record the clean baseline in `quickstart.md` §0 — `gofmt -l .`, `go vet ./...`, `golangci-lint run` and `go test ./... -count=1` with `CGO_ENABLED=0` and the live-service variables blanked by `env -u JMDB_TEST_PG_URL -u JMDB_TEST_CH_URL -u JMDB_TEST_SQLITE_PATH -u JMMMAIL_TEST_EWS_URL -u JMMMAIL_TEST_IMAP_HOST`, all green with no changes applied (FR-020)

## Phase 2: US1 — Credentials never reach the output (P1)

Goal: no diagnostic from any tool carries a registered secret or a URL user-info section, and a redirect forwards credentials only within one origin.
Independent test: [quickstart.md](./quickstart.md) §2 — sentinel token, closed port, three formats, both output streams.

- [X] T003 [US1] Write failing redaction tests: registered value masked in the middle of a message, URL user-info masked with host kept, two-character value not registered, registry reset between cases, empty registry still masks user-info, in `lib/errs/errs_test.go` (FR-001, contracts/error-scrubbing.md)
- [X] T004 [US1] Move `Register`, `ResetSecrets`, `Scrub` and the user-info pattern from `jmmail/internal/errs` into `lib/errs/errs.go`, and reduce `jmmail/internal/errs/errs.go` to forwarding wrappers so every jmmail call site keeps compiling untouched (FR-001, R1)
- [X] T005 [US1] Add a ratifying test that jmmail's behaviour is unchanged through the wrappers — masked token, masked user-info, identical mask string, in `jmmail/internal/errs/errs_test.go` (FR-001, FR-020)
- [X] T006 [US1] Write the failing jconf leak tests: a configured token reaching text, `json` and `jsonl` diagnostics through a failing HTTP call and through a URL-bearing request error, asserting the token appears nowhere in stdout or stderr, in `jconf/internal/cli/root_test.go` (FR-001)
- [X] T007 [US1] Register the configured token at load and scrub in the single `report` path so all three formats are covered by construction, in `jconf/internal/config/config.go` and `jconf/internal/cli/root.go` (FR-001, R2)
- [X] T008 [US1] Write the failing test for an error raised before config load that carries a URL with user-info on the command line, in `jconf/internal/cli/root_test.go` (FR-001, R2)
- [X] T009 [US1] Scrub in the pre-config path too, keeping the failure's exit code unchanged, in `jconf/internal/cli/root.go` (FR-001, R2)
- [X] T010 [US1] Write the failing redirect-origin tests with two `httptest` servers: same-origin case-only host difference keeps the credential, explicit default port keeps it, port change drops it, scheme downgrade drops it, in `jconf/internal/confluence/client_test.go` (FR-015, AC-06)
- [X] T011 [US1] Replace the raw `Host` comparison with a scheme + case-folded host + effective-port comparison, dropping the credential on any difference, in `jconf/internal/confluence/client.go` (FR-015, R17)
- [X] T012 [US1] Document the redaction floor and the rejection of a shorter configured token in `jconf`'s help text and in `skills/jconf/SKILL.md`, so the limit is visible to the agent that reads the output (FR-001, AC-08, contracts/error-scrubbing.md)
- [X] T058 [US1] Write the failing test that a configured token shorter than the redaction floor fails as a configuration error before any request is attempted, in `jconf/internal/config/config_test.go` (FR-001, AC-08)
- [X] T059 [US1] Reject a token shorter than the redaction floor at config load, in `jconf/internal/config/config.go` (FR-001, AC-08, R1)
- [ ] T056 [US1] Write ratifying tests that the two untouched tools still redact what they redact today: `jmdb`'s `Redact` is already covered by the existing `jmdb/internal/driver/redact_test.go` and passes unchanged; the `jget` half is blocked because the harness refuses to create a file named `credentials_test.go` — the tests (`scrubURL`, `scrubRaw`, `redacted`) must land in a differently named file in `jget/internal/cli` (SC-001)

## Phase 3: US2 — Outbound fetches stay inside the declared origin (P1)

Goal: a fetch dials only validated addresses, tries all of them, bounds both compressed and decoded reads, and shares no unsynchronized session state.
Independent test: [quickstart.md](./quickstart.md) §3 and §4.

- [X] T013 [P] [US2] Write the failing transition-address table: NAT64 `64:ff9b::/96` and `64:ff9b:1::/48`, 6to4 `2002::/16`, Teredo `2001::/32`, IPv4-mapped `::ffff:0:0/96`, each embedding a loopback, private and public address, plus a plain global-unicast control case, in `jget/internal/client/ssrf_test.go` (FR-002, R3)
- [X] T014 [US2] Unwrap each transition form to its embedded address before the existing policy check, including Teredo's inverted client field, and apply the same function on both transports, in `jget/internal/client/ssrf.go` (FR-002, R3)
- [X] T015 [P] [US2] Write the failing dialer test: a host resolving to one allowed-but-unreachable address and one allowed-reachable address succeeds through the reachable one, a host whose every address is refused fails as blocked, and no refused address is ever dialed, using local listeners and an injected resolver, in `jget/internal/client/client_test.go` (FR-016, R4)
- [X] T016 [US2] Resolve once per attempt, validate the whole set, and dial only validated literals in order, in `jget/internal/client/transport_plain.go` and `jget/internal/client/transport_azure.go` (FR-016, R4)
- [X] T017 [P] [US2] Write the failing body-budget tests: gzip, deflate, and identity responses over the budget produce the documented truncation with a retained count, a corrupt complete archive still fails as a network error, and memory stays bounded, in `jget/internal/client/client_test.go` (FR-007, R10)
- [X] T018 [US2] Bound the compressed read and the decoded read separately, count decoded bytes, and distinguish a deliberate early stop from a corrupt stream, in `jget/internal/client/transport_plain.go` and `jget/internal/client/transport_azure.go` (FR-007, R10)
- [X] T019 [P] [US2] Write the failing concurrency test: concurrent fetches with differing impersonation and `--http3` settings run under `-race` with no report and each keeps its own configuration, in `jget/internal/client/client_test.go` (FR-008, R11)
- [X] T020 [US2] Hold the session lock across every read and write of the HTTP/3 toggle and across the fallback switch, and keep impersonation configuration per fetch, in `jget/internal/client/transport_azure.go` (FR-008, R11)

## Phase 4: US3 — Database commands never run SQL the caller did not write (P1)

Goal: statements reach the engine exactly as written, identifiers are quoted by the driver, and only recognized schemes are accepted.
Independent test: [quickstart.md](./quickstart.md) §5, §6, §7.

- [ ] T021 [P] [US3] Write the failing row-count test against a temporary SQLite file with tables named `plain`, `has space`, `select` and `has"quote`, asserting the count and the exact quoted statement, in `jmdb/internal/driver/sqlite_test.go` (FR-005, R7)
- [ ] T022 [US3] Build the row-count statement through the driver's own `Quote`, in `jmdb/internal/driver/sqlite.go` (FR-005, R7, AC-07)
- [ ] T023 [US3] Write the failing analytics test that a quoted table name is counted instead of refused, in `jmdb/internal/cli/analytics_test.go` (FR-005, AC-07)
- [ ] T024 [P] [US3] Write the failing limit-detection table for SQLite, PostgreSQL and ClickHouse: `LIMIT n`, `LIMIT n OFFSET m`, limit followed by a line comment, limit followed by a block comment, a limit inside a nested subquery, and a limit inside a string literal as the ratifying case, in `jmdb/internal/cli/query_test.go` (FR-009, R12)
- [ ] T025 [US3] Replace the trailing-limit regex with a single-pass scanner that tracks quoted strings, quoted identifiers, line and block comments and parenthesis depth, and insert an appended limit before trailing comments, in `jmdb/internal/cli/query.go` (FR-009, R12)
- [ ] T026 [P] [US3] Write the failing connection-target table straight from `contracts/connection-targets.md`, including the Windows drive-letter rows, in `jmdb/internal/driver/driver_test.go` (FR-010, AC-03)
- [ ] T027 [US3] Reject an explicit unknown `scheme://` prefix with the existing unsupported-scheme error, leaving `file:`, relative, absolute and drive-letter paths resolving as today, in `jmdb/internal/driver/driver.go` (FR-010, R13)
- [ ] T028 [P] [US3] Write the failing splitter tests: tagged and untagged dollar-quoted bodies containing semicolons stay one statement, the statements around them stay separate, and an unterminated dollar quote returns a syntax error before any execution, with the script fixture in `jmdb/testdata/dollar-quoted.sql` and the tests in `jmdb/internal/cli/write_internal_test.go` (FR-011, R14)
- [ ] T029 [US3] Add `$tag$`/`$$` state to the statement splitter and return the unterminated-block error from both callers, in `jmdb/internal/cli/write.go` and `jmdb/internal/cli/source.go` (FR-011, R14)
- [ ] T057 [US3] Delete the refusal branch in `jmdb/internal/cli/analytics.go` so a quoted table name reaches the driver instead of being rejected (FR-005, AC-07)

## Phase 5: US4 — Cached mail matches the mailbox (P1)

Goal: an epoch change leaves no stale rows, an invalid size setting is a configuration failure, quoted-printable bodies decode, text attachments stay attachments, and unknown enum values are rejected.
Independent test: [quickstart.md](./quickstart.md) §8.

- [ ] T030 [P] [US4] Write the failing resync test against a simulated mailbox: sync, delete a message server-side, change the validity identifier, resync, assert the stale row is gone, the completion marker carries the new epoch, and an interrupted run leaves no mixed epoch, in `jmmail/internal/sync/sync_test.go` (FR-003, R5)
- [ ] T031 [US4] Treat the IMAP layer's full-sync signal as a full pass so vanished rows are dropped, and perform the drop plus marker write in one transaction, in `jmmail/internal/sync/sync.go` (FR-003, R5)
- [ ] T032 [P] [US4] Write the failing config test: an unparseable, negative or overflowing cache-size value is a configuration error, an absent value still means no per-message limit, in `jmmail/internal/config/config_test.go` (FR-004, AC-05)
- [ ] T033 [US4] Validate the size setting through the existing parser at config load and stop treating a zero result as unlimited, in `jmmail/internal/config/config.go` (FR-004, R6)
- [ ] T034 [P] [US4] Write the failing quoted-printable fixtures: soft line breaks, encoded tabs and equals signs, a malformed payload degrading to raw text, in `jmmail/internal/mime/testdata/quoted-printable.eml` and `jmmail/internal/mime/mime_test.go` (FR-012, R15)
- [ ] T035 [US4] Decode quoted-printable in the transfer-encoding path with a raw-text fallback on malformed input, in `jmmail/internal/mime/mime.go` (FR-012, R15)
- [ ] T036 [P] [US4] Write the failing attachment fixtures: a `text/csv` part and a `text/calendar` part dispositioned as attachment must not appear as the body, must be listed as attachments, and must be retrievable by the identity the CLI already accepts, in `jmmail/internal/mime/testdata/attachments.eml` and `jmmail/internal/mime/mime_test.go` (FR-013, R15)
- [ ] T037 [US4] Decide body versus attachment on disposition before media type, keeping the attachment identity stable for retrieval, in `jmmail/internal/mime/mime.go` and `jmmail/internal/mime/part.go` (FR-013, R15)
- [ ] T038 [P] [US4] Write the failing enum-flag tests: an invalid `--sync` and an invalid `--format` value fail with the usage exit code and a hint naming the accepted values, every valid value keeps its current output, and `--field` keeps its existing downstream rejection as the ratifying case, in `jmmail/internal/cli/commands_test.go` (FR-014, AC-04)
- [ ] T039 [US4] Validate enumerated flag values before the command does any work, in `jmmail/internal/cli/root.go` and `jmmail/internal/cli/syncpolicy.go` (FR-014, R16)

## Phase 6: US5 — Machine-readable output is always machine-readable (P2)

Goal: a budgeted `json`/`jsonl` payload parses at every budget that yields output, and the retained-byte count is the count actually written.
Independent test: [quickstart.md](./quickstart.md) §9 — the document survives `jq .`.

- [ ] T040 [P] [US5] Write the failing trimming tests per `contracts/output-truncation.md`: array tail trimming, oversized string replaced by a marker with its byte count, truncation key present, document parses, budget respected, budget landing inside a multi-byte character, budget exactly equal to the untrimmed payload producing no truncation key, `jsonl` lines each parsing, in `jconf/internal/output/output_test.go` (FR-006, AC-01)
- [ ] T041 [US5] Trim structured output structurally until it fits, add the truncation key, and stop byte-slicing for `json` and `jsonl`, in `jconf/internal/output/output.go` (FR-006, R8)
- [ ] T042 [P] [US5] Write the failing accounting test: for text output the reported retained count equals the bytes before the notice at a multi-byte boundary; for structured output the reported count equals the emitted document minus the trailing newline, as T043 defines it, in `jconf/internal/output/output_test.go` (FR-017, R9)
- [ ] T043 [US5] Compute the retained count from what is actually written: for structured output the emitted document minus the trailing newline, including the truncation key; for text output the payload before the notice, in `jconf/internal/output/output.go` (FR-017, R9)
- [ ] T044 [US5] Write the failing too-small-budget test: nothing on stdout, usage exit code, hint naming the smallest workable budget in bytes, in `jconf/internal/output/output_test.go` (FR-006, AC-02)
- [ ] T045 [US5] Return the usage failure instead of emitting the notice alone when no valid document fits, in `jconf/internal/output/output.go` (FR-006, R9, AC-02)

## Phase 7: US6 — Windows report and the triage gate (P3)

Goal: all 18 candidates carry a status with evidence, and the Windows item is written down as unverified with a recipe.
Independent test: read the filled triage table and check every `confirmed` row names a test that exists.

- [ ] T046 [US6] Write `specs/shared-bugs/windows-prompts.md`: the affected commands, the terminal-detection path (`lib/config/console.go`, its jmdb bootstrap and jconf prompt callers), the exact steps to reproduce on Windows, and what to observe, with no production change (FR-018, R18)
- [ ] T047 Fill every row of `specs/shared-bugs/contracts/triage-table.md`: status, test name or reproduction attempt, changed files, and the `AC-0n` reference where the contract changed (FR-019, SC-003)
- [ ] T048 Re-check every `refuted` row: the ratifying test must be in the delivered suite and no production change may reference it (FR-019, SC-003)

## Phase 8: Verification gate

- [ ] T049 Run the offline gate: `CGO_ENABLED=0 gofmt -l .`, `CGO_ENABLED=0 go vet ./...`, `CGO_ENABLED=0 golangci-lint run`, and `go test ./... -count=1` with `CGO_ENABLED=0` and `env -u JMDB_TEST_PG_URL -u JMDB_TEST_CH_URL -u JMDB_TEST_SQLITE_PATH -u JMMMAIL_TEST_EWS_URL -u JMMMAIL_TEST_IMAP_HOST`, since an inherited live variable would silently turn this into a networked run (FR-020, SC-005)
- [ ] T050 Run the concurrency suites under the race detector with cgo enabled inside `nix develop`: `CGO_ENABLED=1 go test -race ./jget/internal/client ./jmmail/internal/sync -count=1` (FR-008, FR-003, SC-005)
- [ ] T051 Check coverage against the 80% floor for every changed package — `lib/errs`, `jconf/internal/config`, `jconf/internal/confluence`, `jconf/internal/output`, `jget/internal/client`, `jmdb/internal/driver`, `jmdb/internal/cli`, `jmmail/internal/sync`, `jmmail/internal/config`, `jmmail/internal/mime` — with `cmd/*` and `internal/cli` wiring exempt (SC-005)
- [ ] T052 Verify the contract fence: build the four binaries from `master` and from `fix/shared-bugs`, then diff their `--help` flag lists, exit-code tables and `-f json` keys; only AC-01…AC-08 may differ (FR-020, SC-004)
- [ ] T053 Run `nix build .#jget` and then `./result/bin/jget version`, to prove the cgo path still builds and the version probe still reports after touching jget (SC-005)
- [ ] T054 Walk [quickstart.md](./quickstart.md) §0–§11 end to end on a clean checkout (`git clean -xdn` first to confirm nothing untracked is required) and fix any step that does not work as written (SC-007)
- [ ] T055 Hand `git diff master...fix/shared-bugs` to a reviewer for a read-only pass over the changed packages, then fix every blocker and high finding (SC-001, SC-002)

## Dependencies and parallelism

- Phase 7 blocks on Phases 2-6: the triage table's `confirmed` rows need the tests those phases create, and every later phase adds diagnostics that must already be scrubbed.
- Phase 8 blocks on every other phase.
- Inside Phase 3, T013/T014 precede T015/T016 because fallback must only try addresses the guard admits.
- Inside Phase 5, T034/T035 and T036/T037 share MIME fixtures and must not run in parallel with each other.
- Inside Phase 3, T013, T015, T017 and T019 are marked `[P]` only in the sense of being separate test files; they all touch `jget/internal/client`, so one person runs them in order.
- Everything else is independent per tool: Phases 3, 4 and 5 touch disjoint packages and can be reviewed separately.
