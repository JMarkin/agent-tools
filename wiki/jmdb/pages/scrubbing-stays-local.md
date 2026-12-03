---
title: Secret scrubbing stays local
type: decision
sources: [S005]
updated: 2026-12-03
---

# Secret scrubbing stays local

The batch asked whether the per-tool scrubbing rules can move into one shared
place. The answer is recorded instead of a refactor: **they stay in their tools**
(S005 — `specs/improvements/scrubbing-decision.md`, commit `f0a74a6`).

## Rule inventory

| # | rule | where | removes | consumer |
|---|---|---|---|---|
| 1 | `Redact` | `jmdb/internal/driver/redact.go:7` | password → `***`, keeps user and host | driver unsupported-URL error, `status` output, completion hash input |
| 2 | `WithoutPassword` | `jmdb/internal/driver/redact.go:13` | password entirely | persisting a config a commit may publish |
| 3 | `Scrub`, registered values | `jmmail/internal/errs/errs.go:86,95` | every registered secret → `********` | all jmmail stderr and error lines |
| 4 | `Scrub`, URL userinfo | `jmmail/internal/errs/errs.go:70,101` | `scheme://user:pass@` → `scheme://***@` | the same three call sites |
| 5 | `scrubURL` | `jget/internal/cli/credentials.go:366` | userinfo, query, fragment | jget error paths |
| 6 | `scrubRaw` | `jget/internal/cli/credentials.go:378` | the same three parts on an unparsable URL | fallback inside `scrubURL` |
| 7 | `Resolve` / `WithPassword` | `lib/secret/secret.go:33,50` | nothing; keeps secrets out of argv and config by construction | jmdb, jget |

(S005 — same file, "What exists today")

Coverage already exists for every rule: `redact_test.go`, `store_test.go`,
`errs_test.go`, `commands_test.go`, `config_test.go`, `codehosts_test.go`,
`diagnostics_test.go` (S005).

## Blocking differences

1. Different secrets, different shapes. `jmdb` must keep user and host so a
   connection stays recognisable and `status` stays parseable; `jget` must drop
   the query string because a token lives there — the query `jmdb` happily prints
   as `?sslmode=disable`; `jmmail` scrubs a runtime registry of values that appear
   in no URL (S005).
2. The differences are each tool's error contract, asserted by that tool's own
   tests, and a shared implementation would make every tool's error text depend on
   a file outside the tool — the library boundary forbids that (S005 —
   constitution III).
3. The candidate was conditional: "avoid a broad refactor unless reuse pays for
   itself". Here reuse is one function with three policies and three suites
   re-asserting identical output (S005).
4. The audit found no case where one tool prints a secret another would catch
   (S005).

## What the decision commits to

- A new scrubbing rule states which of the four shapes it follows (S005).
- A rule that is byte-for-byte identical across two tools moves to `lib/` then,
  with its tests (S005).
- `lib/secret` stays a secret source, not a scrubber (S005).

## Verification

No scrubbing code and no error-text assertion changed; the jmdb, jmmail, jget and
`lib/secret` suites pass unchanged (S005 — commit `f0a74a6`). A hand-triggered
failure carrying a DSN password, a mail token and a URL query keeps those values
out of stdout and stderr (S005 — `specs/improvements/testing.md`).

## Open follow-up

jmdb driver errors are not scrubbed. `exec`, `exec --file` and the query commands
pass a database error through verbatim, so a constraint violation can carry a data
value (PostgreSQL `DETAIL: Key (email)=(…) already exists`). DSN credentials are
redacted; data values are not. Shrinking it needs a decision about which parts of a
driver error are safe plus new error-text contracts — a specification, not a
refactor (S005 — `specs/improvements/tasks.md` follow-ups).

## Related

- [One place decides the driver and the pool](./driver-and-pool.md) — the driver
  package whose error text this decision leaves alone
