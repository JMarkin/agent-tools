# Feature Specification: Cross-Tool Bug Batch — Security, Data Integrity and Output Contracts

**Feature Branch**: `fix/shared-bugs`

**Created**: 2026-12-03

**Status**: Draft

**Input**: User description: `todos/bugs.md` — a static-review backlog of 18 candidate defects across `jconf`, `jget`, `jmdb` and `jmmail`, plus a verification clause: reproduce each issue with synthetic data before fixing it, priorities reflect potential impact rather than confirmed exploitability, and existing CLI contracts are preserved unless a specification authorizes a change.

## User Scenarios & Testing *(mandatory)*

The consumer of every tool in this repository is a program, not a person. A "user" below is an agent or script that shells out to a tool and parses its exit code, stdout payload and stderr diagnostics. Each story is a defect class that makes such a consumer misbehave: it leaks a credential, reaches a host it should not, runs SQL the caller did not write, shows stale mail, or receives output that is not the format it asked for.

### User Story 1 - Credentials never reach the output (Priority: P1)

An agent calls `jconf` against a Confluence instance with a token in the URL or in config, and the call fails. Today the diagnostic it receives can contain the credential verbatim, and so can the structured error payload; the same failure also follows an HTTP redirect to a host the credential was never meant for. The agent captures stderr into logs and hands it to a model, so a leaked credential is a permanent disclosure.

**Why this priority**: This is the only defect class in the batch that turns an ordinary failure into an irreversible disclosure.

**Independent Test**: Configure a fake token and a URL carrying a fake user info pair, force each error path, and assert that no output stream — text, JSON or JSONL, on any exit code — contains either value. Then point a redirect at a different origin and assert credentials are not forwarded.

**Acceptance Scenarios**:

1. **Given** a configured token and an unreachable or rejecting endpoint, **When** any `jconf` command fails, **Then** neither stdout nor stderr contains the token, and the JSON error payload contains no field carrying it.
2. **Given** a URL whose user info section holds a password, **When** the request fails, **Then** the diagnostic names the host but never the user info section.
3. **Given** a redirect response pointing at a different origin (different host, or the same host with a changed port), **When** the client follows it, **Then** the credential is not attached to the redirected request.
4. **Given** a redirect that only changes the case of the host name, **When** the client follows it, **Then** the credential is still attached, because the origin did not change.

---

### User Story 2 - Outbound fetches stay inside the declared origin (Priority: P1)

An agent pointed `jget` at a user-supplied URL expects the fetch to be confined to hosts the policy allows and bounded in the bytes it consumes. Today the address guard does not cover IPv6 transition forms that embed a private address, the dialer gives up when the first resolved address is unreachable, an oversized compressed response surfaces as a network error instead of the documented truncation, and concurrent workers share mutable impersonated-session state.

**Why this priority**: A bypass of the address guard is a server-side request forgery; the other three turn a bounded, policy-respecting fetch into a failure or an unbounded read.

**Independent Test**: Call the guard with NAT64 and 6to4 forms of private and loopback addresses and assert refusal; serve a host with an unreachable first address and a reachable second and assert the fetch succeeds; serve a compressed body over the byte budget and assert truncation, not an error; run the concurrent path under the race detector.

**Acceptance Scenarios**:

1. **Given** an allow-list and an IPv6 transition address that embeds a private, loopback, link-local or unspecified address, **When** the guard checks it, **Then** the address is refused, and a publicly routable embedded address is still allowed.
2. **Given** a host name whose first resolved address is unreachable and whose second is allowed and reachable, **When** a fetch runs, **Then** the fetch succeeds through the second address, and no address outside the allow-list is ever dialed.
3. **Given** a compressed response larger than the configured body budget, **When** the fetch completes, **Then** the caller receives the documented truncation signal with the retained byte count, not a network failure, and memory use stays bounded.
4. **Given** several fetches running concurrently against the same configured session behaviour, **When** they run under the race detector, **Then** no data race is reported and each fetch keeps the behaviour it was configured with.

---

### User Story 3 - Database commands never run SQL the caller did not write (Priority: P1)

An agent asks `jmdb` for a row count, a limited query or a script file. Today the row count interpolates a table name without quoting, a query whose existing limit carries an offset or a trailing comment gets a second limit appended, an unrecognized URL scheme is treated as a file path on disk, and `exec-file` splits statements inside dollar-quoted strings. Each of these executes or targets something other than what the caller asked for.

**Why this priority**: Silent rewriting of SQL and silent reinterpretation of a connection target are correctness and data-integrity failures, not cosmetic ones.

**Independent Test**: Run each case against an in-process SQLite database and, for the splitting behaviour, against a statement capture with no server; assert the exact SQL text that reaches the engine.

**Acceptance Scenarios**:

1. **Given** a table whose name needs quoting, including names with embedded quotes and spaces, **When** a row count is requested, **Then** the name is quoted with the driver's own quoting rules and the count is correct.
2. **Given** a query that already limits its result, including `LIMIT n OFFSET m`, a limit walked back from a trailing comment, or a limit inside a string literal, **When** the query runs, **Then** no second limit is appended.
3. **Given** a connection string with an unsupported scheme, **When** the tool resolves the target, **Then** it reports an unsupported-scheme usage failure, and every valid SQLite path form — relative, absolute, Windows drive-letter, and `file:` — still resolves as before.
4. **Given** a script containing tagged and untagged dollar-quoted strings that contain semicolons, **When** `exec-file` runs it, **Then** each dollar-quoted body stays one statement and the statements that were intended to be separate remain separate.

---

### User Story 4 - Cached mail matches the mailbox, and bodies are decoded (Priority: P1)

An agent reading a mailbox through `jmmail` trusts the local cache to match the server. Today a `UIDVALIDITY` change may not remove the messages that no longer exist, an invalid cache-size setting may silently mean "unlimited", quoted-printable bodies are not decoded, a text attachment is treated as the message body, and an invalid value for an enumerated flag silently selects a default.

**Why this priority**: Stale or misattributed mail content is a data-integrity failure for the agent consuming it, and an unbounded cache is a denial-of-service on the machine it runs on.

**Independent Test**: Reset a simulated mailbox, resync, and compare the cache against the simulated server; parse fixtures for quoted-printable and for text attachments in listing and retrieval; pass invalid values for every enumerated flag and assert rejection.

**Acceptance Scenarios**:

1. **Given** a cache filled from a mailbox, **When** the mailbox reports a changed validity identifier and a full resync runs, **Then** messages that no longer exist on the server are gone from the cache, the full-sync completion path runs, and the reported counts match the server.
2. **Given** an invalid value for the maximum cached message size, **When** the tool starts, **Then** it reports a configuration failure, and it never treats the value as unlimited.
3. **Given** a message whose body is quoted-printable encoded, including soft line breaks, **When** the body is read, **Then** the decoded text is returned; a malformed payload degrades to the raw text rather than to an empty body or an error.
4. **Given** a message with a text part marked as an attachment, **When** messages are listed and when an attachment is retrieved, **Then** the attachment is not presented as the message body, and it is still retrievable by its attachment identity.
5. **Given** an enumerated flag with a value outside its accepted set, **When** the command runs, **Then** it reports a usage failure naming the accepted values, and every valid value keeps its current behavior and output.

---

### User Story 5 - Machine-readable output is always machine-readable (Priority: P2)

An agent asks `jconf` for JSON and caps the output with a byte budget. Today an oversized payload can receive a truncation marker appended to it, so the caller's parser fails on output it was told was JSON, and the reported retained size can disagree with the bytes actually retained.

**Why this priority**: It breaks consumers only on oversized payloads, but when it breaks them it breaks them totally.

**Independent Test**: Request JSON output with a byte budget smaller than the payload and parse the result; repeat across byte boundaries that fall inside multi-byte characters and inside the truncation envelope itself.

**Acceptance Scenarios**:

1. **Given** JSON output and a byte budget smaller than the payload, **When** the command completes, **Then** the emitted document parses as JSON, carries an explicit truncation indication, and the budget is still respected.
2. **Given** a byte budget that cannot contain even the truncation indication, **When** the command completes, **Then** it reports a failure that names the smallest workable budget, and emits no document at all — never an empty or invalid one — and never ignores the budget.
3. **Given** text output truncated at a multi-byte character boundary, **When** the notice reports how many bytes were retained, **Then** the reported number equals the bytes actually written, excluding the notice's own bytes.

---

### User Story 6 - Interactive prompts on Windows (Priority: P3)

A user reported that interactive prompts do not work under Windows. The affected commands and the terminal-detection paths are unidentified, and no Windows environment is available where this feature is developed.

**Why this priority**: Real but unverifiable here; the batch must not ship an unverified behavioral change for it.

**Independent Test**: Reproduce on Windows, or on a Windows-equivalent console emulation, and record the exact failing command and terminal state.

**Acceptance Scenarios**:

1. **Given** no Windows environment is available, **When** this feature is delivered, **Then** the item is delivered as a written reproduction recipe plus an identification of the terminal-detection code paths involved, and no behavior change.
2. **Given** a reproducible Windows failure, **When** the fix is delivered, **Then** it is accompanied by a reproduction that fails before and passes after.

---

### Edge Cases

- A credential appears in the URL, in config, in a redirect target, and in an error message simultaneously — all four occurrences are redacted in one pass. A credential shorter than the masking floor is rejected at configuration time instead of being carried unmasked.
- A credential is a substring of an unrelated, useful part of the message (a host name, a path, a table name): redaction removes the credential and leaves the diagnostic readable.
- An IPv6 form is not a transition address at all (plain global unicast): it stays allowed.
- A resolved address set contains only refused addresses: the fetch fails as blocked, not as a network error, and names no refused address as reachable.
- A query has a trailing comment after its limit, and that comment itself contains the word `limit`.
- A connection string is a bare word that is a valid SQLite relative path and also looks like a scheme: the existing interpretation is preserved.
- A dollar-quoted body is unterminated at end of file: `exec-file` reports a syntax failure rather than splitting on inner semicolons.
- A mailbox resync is interrupted midway: the cache is never left reporting a state that mixes two validity epochs.
- A message part is both explicitly typed as text and dispositioned as an attachment.
- A truncated JSON payload lands exactly on the budget: the document is still valid.
- Two concurrent `jget` fetches use different impersonated-session configurations: neither observes the other's.

## Requirements *(mandatory)*

### Functional Requirements

Each requirement below corresponds to exactly one candidate from `todos/bugs.md`, in the order given there. Verification is cross-cutting (FR-019) and contract preservation is a standing rule (FR-020).

- **FR-001** (jconf, secrets in errors): Every error path of `jconf` MUST pass its message through secret scrubbing before it is rendered, in text, JSON and JSONL forms, covering configured tokens and URL user-info sections. The scrubbing rules MUST be the same ones `jmmail` already applies, and MUST live in the one shared place both tools can use without one tool importing the other's internals. A configured token shorter than the redaction floor MUST be rejected as a configuration failure, so no credential exists that the scrubber cannot mask.
- **FR-002** (jget, SSRF address coverage): The address guard MUST refuse IPv6 transition addresses — NAT64, 6to4, IPv4-mapped, Teredo — that embed an address the guard already refuses, and MUST keep allowing transition addresses that embed publicly routable addresses.
- **FR-003** (jmmail, IMAP UIDVALIDITY): A full resync following a changed mailbox validity identifier MUST remove cached messages that no longer exist on the server, MUST run the full-sync completion path, and MUST NOT report a cache state that mixes two validity epochs.
- **FR-004** (jmmail, cache size): An invalid maximum-cached-message-size setting MUST be rejected as a configuration failure; it MUST never be interpreted as unlimited.
- **FR-005** (jmdb, SQLite identifiers): `jmdb`'s SQLite row count MUST quote the table name with the driver's own quoting rules, so that identifiers containing quotes, spaces or reserved words resolve correctly.
- **FR-006** (jconf, truncated JSON): Structured output trimmed by a byte budget MUST remain parseable, MUST carry an explicit truncation indication inside the document, and MUST respect the budget. When the budget cannot hold a complete truncated document, the command MUST fail with a message naming the smallest workable budget.
- **FR-007** (jget, compressed body limit): An oversized compressed response MUST produce the documented truncation signal with the retained byte count, not a network failure, and decompression MUST stay bounded.
- **FR-008** (jget, concurrent sessions): State shared between concurrent fetch workers MUST be isolated or synchronized so that the race detector reports no data race and each worker keeps its own impersonation configuration.
- **FR-009** (jmdb, LIMIT detection): `jmdb` MUST NOT append a limit to a query that already constrains its result, including `LIMIT n OFFSET m`, a limit followed by a comment, and a limit inside a string literal, for every supported dialect.
- **FR-010** (jmdb, unknown URL schemes): A connection string with an unsupported scheme MUST be rejected as unsupported, while every currently valid SQLite path form — relative, absolute, Windows drive-letter and `file:` — keeps resolving as it does today.
- **FR-011** (jmdb, dollar-quoted SQL): `exec-file` MUST NOT split statements on semicolons inside tagged or untagged dollar-quoted strings, and MUST report an unterminated dollar-quoted string as a syntax failure.
- **FR-012** (jmmail, quoted-printable): Message bodies encoded as quoted-printable, including soft line breaks, MUST be decoded; a malformed payload MUST degrade to its raw text rather than to an empty body or an error.
- **FR-013** (jmmail, text attachments): A part whose disposition is attachment MUST NOT be presented as the message body, whatever its media type, and MUST remain retrievable by its attachment identity.
- **FR-014** (jmmail, enum flags): Every enumerated flag MUST reject a value outside its accepted set with a usage failure naming the accepted values, and MUST keep the current behavior and output for every valid value.
- **FR-015** (jconf, redirect host comparison): Redirect targets MUST be compared with host-case folding and explicit port normalization. A credential MUST NOT be forwarded to a different origin; it MUST be forwarded across a case-only or default-port-notation difference on the same origin.
- **FR-016** (jget, DNS address fallback): When the first resolved address of a host is unreachable, the fetch MUST try the remaining resolved addresses that the guard allows, and MUST fail as blocked if none is allowed.
- **FR-017** (jconf, truncation accounting): A truncation notice MUST report the byte count actually retained, counting UTF-8 boundaries correctly and excluding the notice's own bytes.
- **FR-018** (Windows, interactive prompts): The report MUST be resolved into either a reproduction recipe naming the affected commands and terminal-detection paths, or a verified fix with a reproduction that fails before and passes after. No unverified behavior change is permitted.
- **FR-019** (verification gate): Each of FR-001…FR-017 MUST be adjudicated by a test written before any production code changes: for a defect that reproduces, a test that fails before the fix and passes after it (`confirmed`); for one that does not reproduce, a test that ratifies the current behaviour (`refuted`); for one no environment can reproduce, a written reproduction attempt (`unverified`). A `refuted` or `unverified` candidate MUST NOT carry a production change. FR-018 is `unverified` by construction and delivers a recipe instead.
- **FR-020** (contract preservation): Exit codes, flag names, JSON envelope keys, text layout and installed skill paths MUST NOT change, except for the changes this specification explicitly authorizes in **Authorized Contract Changes**.

### Authorized Contract Changes

Per the repository constitution, a change to the agent contract needs a specification to authorize it. This specification authorizes exactly these, and no others:

- **AC-01** (FR-006): `jconf`'s structured output gains a truncation indication inside the document, because appending a marker to serialized data is what breaks parsers. Callers reading the document's existing keys see no change.
- **AC-02** (FR-006): `jconf` may fail where it previously emitted an invalid document, when the byte budget cannot hold a valid truncated document.
- **AC-03** (FR-010): `jmdb` may reject connection strings it previously reinterpreted as SQLite file paths. The rejection uses the existing unsupported-scheme error and an existing exit code from the shared table.
- **AC-04** (FR-014): `jmmail` flags may reject values they previously accepted and silently replaced with a default.
- **AC-05** (FR-004): `jmmail` may reject a configuration value it previously accepted.
- **AC-06** (FR-015): `jconf` may surface an authentication or blocked failure where it previously leaked a credential across an origin boundary.
- **AC-07** (FR-005): `jmdb` may accept a table name it previously refused outright, because the refusal exists only to avoid the broken quoting this requirement fixes. No other input becomes accepted or refused.
- **AC-08** (FR-001): `jconf` may reject a configured token shorter than the redaction floor as a configuration failure, where it previously accepted it and could not mask it.

### Key Entities

- **Diagnostic**: everything a tool writes to stderr or embeds in a structured error payload. Attributes it must never carry: configured token values, URL user-info sections.
- **Origin**: scheme, host and effective port of a request target. Two requests share an origin when those three agree under host-case folding and default-port normalization. Credential forwarding is decided per origin.
- **Resolved address**: one address returned for a host name, with its admission decision from the address guard. A fetch is blocked when every resolved address is refused.
- **Byte budget**: the caller's cap on emitted payload bytes, with the retained count and a truncation indication. The notice's own bytes are never counted as payload.
- **Cache epoch**: the state of the local mail cache for one mailbox validity identifier. An epoch change requires the removal of messages absent from the server.
- **Candidate defect**: one entry from `todos/bugs.md`, carrying its confirmed/not-reproduced status and the test that proves it.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: No credential reaches an output stream on a failure path in the tools this feature changes — zero occurrences across text, JSON and JSONL, for every error path exercised by the new tests. The two tools it does not change keep their existing redaction, ratified by an explicit test rather than by assumption.
- **SC-002**: 100% of the confirmed candidate defects carry a regression test that fails before the fix and passes after it.
- **SC-003**: 100% of the 18 candidates from `todos/bugs.md` appear in one triage table with a status (`confirmed`, `refuted` or `unverified`) and a test name or reproduction attempt; no candidate is silently dropped.
- **SC-004**: Zero contract changes beyond AC-01…AC-08; every other exit code, flag name, JSON key and text layout is byte-identical to before.
- **SC-005**: The repository's lint gate and unit suite pass with no new warnings; changed packages keep at least the repository's coverage floor; the concurrent fetch path is race-detector clean.
- **SC-006**: Structured output parses successfully at every byte budget tested, including budgets that land inside multi-byte characters and at the exact payload boundary.
- **SC-007**: An operator can reproduce every confirmed defect from the delivered documentation using synthetic data only, with no live server and no network access.

## Assumptions

- All 18 candidate defects in `todos/bugs.md` are in scope for this feature. Nothing is deferred except FR-018, whose delivery form is fixed by the absence of a Windows environment.
- The reproduction gate (FR-019) is the scope brake: a candidate that does not reproduce costs a written record, not a code change. The backlog is a static review, so some candidates are expected to be refuted.
- "Shared" in this feature means the same defect semantics appearing in several tools; the corresponding helper follows the constitution's rule that logic needed byte-for-byte by two tools lives in the shared library.
- Tests use synthetic tokens, synthetic mailboxes and local fixtures. No test in the delivered suite reaches the live internet or a live mail server; live suites stay opt-in behind their existing environment variables.
- Existing live/integration suites are unchanged and are not run as part of this feature's gates; only their opt-in nature is preserved.
- Severity order for delivery is the one in this specification, not the grouping order in `todos/bugs.md`: security and data integrity first, output contracts second, unverifiable items last.
- The Windows report is taken at face value as a real but unlocated defect, because no Windows environment is available to this feature.
