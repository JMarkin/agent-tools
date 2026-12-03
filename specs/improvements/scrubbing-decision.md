# Decision: secret scrubbing stays local

Feature: `specs/improvements/spec.md` (user story 7, FR-026/FR-027)
Date: 2026-12-03 · Decision: **keep the scrubbing implementations in their tools; do not add a shared package.**

## What exists today

| # | Rule | Where | What it removes | Consumer |
| --- | --- | --- | --- | --- |
| 1 | `Redact` | `jmdb/internal/driver/redact.go:7` | password → `***`, keeps user + host | `jmdb/internal/driver/driver.go:105` (unsupported-URL error), `jmdb/internal/cli/meta.go:86` (`status` output), `jmdb/internal/cli/complete.go:98` (hash input) |
| 2 | `WithoutPassword` | `jmdb/internal/driver/redact.go:13` | password removed entirely | `jmdb/internal/store/write.go:31` (persisting a config the commit may publish) |
| 3 | `Scrub` — registered secrets | `jmmail/internal/errs/errs.go:86,95` | every registered secret value → `********` | `jmmail/internal/cli/app.go:164,169`, `jmmail/internal/cli/root.go:77` (all stderr and error lines) |
| 4 | `Scrub` — URL userinfo | `jmmail/internal/errs/errs.go:70,101` | `scheme://user:pass@` → `scheme://***@` | same three call sites |
| 5 | `scrubURL` | `jget/internal/cli/credentials.go:366` | userinfo, query, fragment — the query is a token carry too | `jget/internal/cli/credentials.go:74`, `fetch.go:179,183`, `config.go:118` |
| 6 | `scrubRaw` | `jget/internal/cli/credentials.go:378` | the same three parts on a URL that does not parse | fallback inside `scrubURL` |
| 7 | `Resolve` / `WithPassword` | `lib/secret/secret.go:33,50` | nothing — it keeps secrets out of config files and argv by construction | jmdb, jget |

Existing coverage: `jmdb/internal/driver/redact_test.go`, `jmdb/internal/store/store_test.go`, `jmmail/internal/errs/errs_test.go`, `jmmail/internal/cli/commands_test.go`, `jget/internal/cli/config_test.go`, `jget/internal/cli/codehosts_test.go`, `jget/internal/cli/diagnostics_test.go`.

## Why not one shared scrubber

1. **Different secrets, different shapes.** `jmdb` must keep the host and user for a connection to stay recognisable, and `status` output is parsed by agents expecting `alias|driver|url`. `jget` deliberately drops the query string, because a token lives there — the same input `jmdb` would render as `?sslmode=disable`. `jmmail` scrubs a mutable registry of values learned at runtime plus a URL pattern. One function cannot do all three without a mode switch.
2. **The differences are the contract.** Each tool's error text is asserted by its own tests (`redact_test.go`, `errs_test.go`, `config_test.go`). A shared implementation turns every tool's error text into a dependency on a file outside that tool, which the constitution forbids: `lib/` holds tool-agnostic code, and differing semantics stay local (root constitution III).
3. **The candidate list is conditional.** "Evaluate whether existing scrubbers can move into a shared library without weakening tool-specific coverage or changing error contracts. Avoid a broad refactor unless reuse pays for itself." Reuse here would be one function with three policies and three test suites re-asserting identical output — negative payoff.
4. **No confirmed leak motivates it.** The audit found no case where one tool prints a secret the other would have caught. The blocking difference is real, not incidental: `jmmail` needs value-registry scrubbing (a server token appears in no URL), `jget` needs the query dropped, `jmdb` needs the query kept.

## What this decision does commit to

- Every future scrubbing rule states which of the four shapes it follows.
- If two tools ever need the *same* byte-for-byte rule (same input, same output, same tests), it moves to `lib/` then — with the existing tests moving with it.
- `lib/secret` stays what it is: a secret source, not a scrubber. It keeps credentials out of argv and config files rather than masking them after the fact.

## Verification (FR-027)

`go test ./jmdb/internal/driver/... ./jmdb/internal/store/... ./jmmail/internal/errs/... ./jmmail/internal/cli/... ./jget/internal/cli/... ./lib/secret/... -count=1` passes unchanged; no error-text assertion was touched by this feature. Manually triggered failures containing a password in a DSN, a mail token and a URL query all keep those values out of stdout and stderr.
