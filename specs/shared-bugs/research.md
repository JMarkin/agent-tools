# Research: Cross-Tool Bug Batch

**Feature**: [spec.md](./spec.md) | **Branch**: `fix/shared-bugs` | **Date**: 2026-12-03

Every decision below rests on an audit of the current code, not on the backlog wording. Two candidate defects were partly refuted by that audit and are marked so; they become regression tests rather than fixes.

## R1 — Where the shared secret scrubber lives

**Decision**: Move `Register`, `ResetSecrets` and `Scrub` from `jmmail/internal/errs/errs.go:73,88,95` into `lib/errs`, keeping the same names, the same registry semantics and the same URL user-info pattern (`(://)[^/@\s]+@`). `jmmail/internal/errs` keeps thin forwarding wrappers so its existing call sites do not move. `jconf` registers its token and calls `errs.Scrub` at the one place every diagnostic passes through (`jconf/internal/cli/root.go` `report`, plus `jconf/internal/errs/errs.go` `Render`). The registry's 3-character floor stays, and `jconf` closes the gap it leaves by rejecting a configured token shorter than the floor at load (AC-08): no credential exists that the scrubber cannot mask, and no short value is masked at the cost of mangling ordinary text.

**Rationale**: Constitution III puts logic in `lib/` when two tools need it byte-for-byte, and two tools now do. One scrubber means one set of rules to review for a security property. The wrappers keep the jmmail diff small and its tests meaningful.

**Alternatives rejected**: a second scrubber in `jconf` (diverging security rules — exactly the defect being fixed); a `lib/scrub` package of its own (the registry is secret bookkeeping that belongs with the error type that already lives in `lib/errs`); scrubbing only in the renderer (leaves structured payloads and pre-config-load failures unscrubbed).

## R2 — Which jconf diagnostics must be scrubbed

**Decision**: Scrub in the single `report` path that renders every error, so text, JSON and JSONL are covered by construction, and register the configured token plus the password from a URL user-info section at config load. Errors raised before config load carry no configured secret by definition; they can still carry a URL from the command line, which the user-info pattern covers.

**Rationale**: A per-format scrub invites a fourth format bypassing it. The audit found the token reaching output through messages that embed the request URL and through HTTP error paths, both of which converge on `report`.

**Alternatives rejected**: scrubbing at each `fmt.Errorf` (easy to miss, and the leak sites are in the client package, not the CLI); scrubbing stdout payloads for successful reads (no secret is written to stdout today, and redacting payloads would corrupt content).

## R3 — IPv6 transition forms in the address guard

**Decision**: Unwrap an address to its embedded IPv4 before the existing policy check for: NAT64 `64:ff9b::/96` and `64:ff9b:1::/48`, IPv4-mapped `::ffff:0:0/96`, 6to4 `2002::/16`, and Teredo `2001::/32` (embedded address is the inverted client field). Keep the existing verdict for already-handled IPv4-mapped forms. Apply the same function on both the plain transport and the impersonated transport.

**Rationale**: The policy already refuses the embedded address; the bug is that the transition wrapper hides it. Teredo's inverted encoding is the case a naive "check the last four bytes" gets wrong, so it gets its own decode plus its own test.

**Alternatives rejected**: string-prefix matching on rendered addresses (misses compressed forms); refusing all transition addresses outright (breaks legitimate public NAT64 egress, which is FR-002's second clause); leaving Teredo uncovered as "rare" (it is the one form an attacker controls end to end).

## R4 — Address fallback without DNS rebinding

**Decision**: Resolve once per fetch attempt, validate the whole resolved set, then dial only literal validated addresses in order, moving to the next on connection failure. No second resolution between validation and connect.

**Rationale**: FR-016 wants the remaining addresses tried; the naive loop (re-resolve per attempt) reintroduces the rebinding window the guard exists to close. Dialing literals keeps the validated set authoritative.

**Alternatives rejected**: `net.Dialer`'s own multi-address fallback (it dials unvalidated addresses); retrying at the caller level (each retry re-resolves); happy-eyeballs in parallel (more concurrency than this defect warrants).

## R5 — Full resync after a UIDVALIDITY change

**Decision**: Make `jmmail/internal/sync/sync.go:84` treat the IMAP layer's `TookFullSync` as a full pass, so `dropVanished` runs, and perform the epoch swap plus the marker write inside one transaction. The marker carries the new validity value only after the drop commits.

**Rationale**: The audit shows the flag is computed at `jmmail/internal/mailbox/imap/sync.go:104,133` and never read by the cache-sync layer, which then writes `FullSyncDone: true` (`sync.go:92-104`) over a cache that still holds the previous epoch. A transaction is what makes the interrupted case in the spec's edge cases expressible.

**Alternatives rejected**: deleting rows keyed only on UID (a UID is meaningful only within one validity epoch); forcing `--full` on every run (defeats incremental sync); clearing the whole cache on an epoch change (loses bodies that are still valid when UIDs happen to match — correctness without the cost).

## R6 — Validating the cache-size setting

**Decision**: Call the existing size parser in `config.validate()` so a non-empty, unparseable or negative value fails as a configuration error, and make the runtime guard treat a zero result as zero rather than as "unlimited".

**Rationale**: `config/config.go:177-179` defaults only the empty string, and `validate()` (`:185-200`) never parses the value, so the error surfaces as a zero that means unlimited. Two small changes, one test each.

**Alternatives rejected**: validating at first use in the cache layer (the command has already opened the mailbox by then); keeping zero as unlimited (that is the defect).

## R7 — Quoting the SQLite table name in the row count

**Decision**: Build the row-count statement with the driver's own `Quote`/`quoteDouble` (`jmdb/internal/driver/sqlite.go`) instead of wrapping the name in literal quotes, and remove the refusal in `jmdb/internal/cli/analytics.go:528-530` that currently rejects a table name containing `"` — that refusal exists only because the quoting is broken. Removing it is covered by AC-07.

**Rationale**: One quoting implementation, used by every statement the driver builds. The refusal is the tell that the bug was known and worked around.

**Alternatives rejected**: escaping `"` by hand at the call site (a second quoting rule to keep in sync); rejecting such names permanently (would make FR-005 meaningless).

## R8 — Document shape for budgeted structured output

**Decision**: For `json` and `jsonl`, trim structurally, never by bytes: the payload is always a top-level object, so trimming drops array elements from the tail and replaces an oversized string value with a marker object carrying its original byte count, then adds one top-level key `"truncated"` holding `{"kept_bytes":N,"original_bytes":M}`. `.Bytes` in `output.Info` is the byte count actually written. `text` output keeps byte slicing plus its notice.

**Rationale**: Appending a notice to marshaled bytes (`output.go` `truncate`) is what makes parsers fail, and no byte-level trick can repair an already-invalid document. Because `Payload.Fields` is always an object (`output.go` `Payload`), a sibling key is available without changing any existing key — AC-01 in the smallest possible form. Structural trimming is also what makes SC-006's boundary cases pass by construction.

**Alternatives rejected**: wrapping every document in an envelope (changes the shape of untruncated output, far beyond AC-01); emitting a partial document and calling it truncated (invalid JSON); ignoring `--max-bytes` for JSON (violates FR-006's budget clause); byte-slicing then re-parsing with a repair pass (a JSON parser in the truncation path).

## R9 — Truncation accounting and an unusable budget

**Decision**: Compute `kept_bytes` from the final marshaled document — which includes the truncation key, since that key is part of what the caller received — and `original_bytes` from the untrimmed marshaling; both exclude the trailing newline. Text output reports the payload bytes before its notice. When even the minimal document does not fit, fail with the usage exit code and a hint naming the smallest workable budget in bytes.

**Rationale**: FR-017 is about the number an agent uses to decide whether to re-request; today `truncate` reports `limit`, not what was kept (`output.go:93-96`). AC-02 authorizes the failure, and the usage code is what the shared table already uses for a caller-supplied value that cannot work.

**Alternatives rejected**: emitting an empty document (an agent cannot tell it from no results); silently exceeding the budget (the notice already does this when `keep <= 0`); a sentinel exit code (would change the exit-code contract).

## R10 — Body budget against compressed responses

**Decision**: Bound the compressed read and the decoded read separately in `jget/internal/client/transport_plain.go` (`readCapped`): stop reading compressed input at a fixed multiple of the body budget, decompress streaming, count decoded bytes, and report the documented truncation once decoded bytes cross the budget. A decode failure after we stopped early is truncation; a decode failure on a stream we read to its end stays a network error. Same treatment where auto-decompression is disabled for the impersonated transport (`transport_azure.go:62,138`).

**Rationale**: The audit shows the current order truncates the compressed stream and then decodes an incomplete archive, so the decode error becomes `networkError` (exit `Network`) and FR-007's truncation never appears. Counting decoded bytes is what the caller asked to be capped.

**Alternatives rejected**: disabling decompression (breaks the tool's contract); a decompression-bomb guard only (does not fix the reported symptom); treating every decode failure as truncation (hides real corruption).

## R11 — Session state under concurrency

**Decision**: Hold the session mutex (`transport_azure.go:36`, today only around the env-proxy step at `:111-115`) across every read and write of `session.HTTP3Config.Enabled` (`:123,129,131`) and around the fallback switch itself. Isolate impersonation configuration per fetch rather than mutating shared state.

**Rationale**: The write outside the lock is a race by inspection; whether the upstream session object is itself race-free is a runtime question, so the reproduction is a `-race` test with two differing configurations. The audit refutes the backlog's broader claim: there is no second mutable structure besides this one and the guarded peer map in `ssrf.go:25`.

**Alternatives rejected**: one global session for the process (defeats per-fetch configuration); a fresh session per fetch and no lock (loses the warm connection pool the flag exists for); disabling HTTP/3 (a behavior change nobody asked for).

## R12 — Detecting an existing result limit

**Decision**: Replace the trailing-`LIMIT` regex scan with a single-pass scanner over the statement that tracks single-quoted strings, double-quoted and backtick identifiers, line and block comments, and parenthesis depth, and reports whether a top-level limit clause exists. Insert an appended limit before trailing comments. Cover SQLite, PostgreSQL and ClickHouse.

**Rationale**: FR-009 needs `LIMIT n OFFSET m` and comment cases; the audit refutes the string-literal case (literal stripping already covers it), so that case becomes a test that ratifies current behavior. A scanner is the smallest thing that handles nesting and dialects without per-dialect regexes.

**Alternatives rejected**: a second regex per dialect (grows combinatorially, still fails nesting); counting on the server to error out (silently changes results, which is the defect); wrapping the query as a subquery (breaks clauses that must follow the limit and changes plans).

## R13 — Connection-string scheme detection

**Decision**: In `jmdb/internal/driver/driver.go` `Detect`, treat an explicit `scheme://` prefix as a scheme: known schemes map as today, anything else is rejected as unsupported. Keep `file:`, relative and absolute paths, and Windows drive-letter paths (`C:\…`, `C:/…`) resolving as they do now. A prefix without `//` (a bare `word:value`) follows the existing interpretation.

**Rationale**: The audit shows only known unsupported schemes are rejected, so an unknown explicit scheme falls through to the SQLite path branch. Requiring `//` is what separates a scheme from a Windows drive letter and from a SQLite path containing a colon.

**Alternatives rejected**: allow-listing path shapes (would reject valid paths nobody enumerated); rejecting every string with a colon (breaks Windows and `file:`); a URL-scheme regex alone (matches `C:`).

## R14 — Splitting script files

**Decision**: Extend the statement splitter used by `exec-file` (`jmdb/internal/cli/write.go:43`, `source.go:28`) with `$tag$`/`$$` delimiter state, and return a syntax error before executing anything when a dollar-quoted string is unterminated.

**Rationale**: The audit shows a split inside a dollar-quoted body succeeds silently. Erroring before execution keeps a half-run script off the database, which matters more than matching PostgreSQL's own error timing.

**Alternatives rejected**: letting the server reject the fragments (some will succeed); a full SQL lexer (more than this needs); skipping dollar quotes in SQLite (the splitter is dialect-agnostic and one rule is simpler than two).

## R15 — MIME decoding and attachment precedence

**Decision**: Add quoted-printable to `decodeTransferEncoding` in `jmmail/internal/mime/mime.go`, decoding soft line breaks and falling back to the raw text when the payload is malformed. Decide body-versus-attachment on `Content-Disposition` before media type, so a `text/*` part dispositioned as an attachment becomes an attachment with the same identity it has today.

**Rationale**: The audit shows base64 is decoded and quoted-printable is not, and that the `text/` check runs first, which is why a CSV or calendar part lands in the body. Both fixes are local to the part-classification path that `Part` and retrieval already share.

**Alternatives rejected**: decoding quoted-printable in the CLI (the body reaches output through several paths); classifying on file name extension (a calendar part without a name is still an attachment); treating `inline` text parts as attachments (they are the body).

## R16 — Validating enumerated flags

**Decision**: Validate every enumerated flag value before the command does work, rejecting an unknown value with the usage exit code and a hint listing the accepted values. The audit confirms the defect for `--sync` (`normaliseFormat`-style silent default) and `--format`; it refutes it for `--field`, which already fails downstream with `unknown search field %q` (`jmmail/internal/cache/search.go:65-66`) — that case gets a ratifying test only.

**Rationale**: FR-014 wants rejection without changing any valid value's behavior, so the change is a check in front of the existing switch, not a rewrite of it.

**Alternatives rejected**: a shared enum flag type in `lib/` (one tool needs it, so constitution III keeps it local); validating inside the switch's `default:` (the work has already begun by then); accepting any value and warning (a silent fallback with extra noise).

## R17 — Redirect origin comparison

**Decision**: Compare scheme, case-folded host name, and effective port (default port derived from the scheme) against the original origin in `jconf/internal/confluence/client.go:172-177`, and drop the credential when any component differs.

**Rationale**: The audit shows a raw `req.URL.Host != via[0].URL.Host` comparison with no scheme component, so an HTTPS→HTTP redirect on the same host forwards the token in clear text, while a case-only difference or an explicit default port is treated as cross-origin and breaks a legitimate redirect. Both directions are wrong for the same reason: the comparison is not an origin comparison.

**Alternatives rejected**: `strings.EqualFold` alone (still ignores scheme and port); comparing full URLs (query strings legitimately differ on redirect); never following cross-origin redirects (Confluence instances redirect across hosts legitimately).

## R18 — The Windows prompt report

**Decision**: Deliver a written reproduction recipe naming the affected commands and the terminal-detection paths (`lib/config/console.go`, which opens `/dev/tty`, reached from jmdb's bootstrap and jconf's prompt), with no production change. The item is recorded as unverified, not as refuted.

**Rationale**: FR-018 forbids an unverified behavior change, and this feature has no Windows environment. `/dev/tty` is a POSIX path, so a Windows failure there is plausible and testable later, but plausible is not confirmed.

**Alternatives rejected**: shipping a `CONIN$` fallback now (an unverified change to a path every tool's bootstrap touches); dropping the item (SC-003 requires a status for all 18); marking it refuted (the report exists).
