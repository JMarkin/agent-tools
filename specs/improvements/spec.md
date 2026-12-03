# Feature Specification: Improvement batch for the agent CLIs

**Feature Branch**: `feat/improvements`

**Created**: 2026-12-03

**Status**: Draft

**Input**: User description: "todos/features.md — the improvement candidates: jmdb schema name search, jmdb SQL input from file or stdin, jmmail conversation view, jconf integration coverage, jmdb driver duplication, nix old recipes audit, shared secret handling, shared html conversion tests" (scope confirmed by the owner: all candidates in one specification)

**Contract rule for the whole feature**: command names, flags, exit codes, JSON/text envelopes, and the installed `skills/<tool>/SKILL.md` files are contracts that agents already depend on. Every requirement below is binding together with this rule: **nothing an agent relies on today may change except where a requirement explicitly says it changes.**

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Find a table or column by name in one command (Priority: P1)

An agent knows it needs the `orders` table but not which schema, or remembers a column name and not the table. Today it must dump the full schema of a large database and read through it. With one command it gets a compact list of matching tables and columns — with the owning table and type for columns — so it can go straight to a query.

**Why this priority**: the missing capability with the clearest value: it replaces a large full-schema dump in the most common exploration loop, and the evidence the agent needs is already available from every supported database engine.

**Independent Test**: point the tool at a database with known objects, ask for a name fragment, get exactly the matching tables and columns in the default output format; run it against each supported engine and get the same shape of answer.

**Acceptance Scenarios**:

1. **Given** a database with tables `orders` and `order_items`, **When** the agent searches for `order`, **Then** both tables are listed.
2. **Given** a search that matches a column name only, **When** the agent runs the search, **Then** the column is listed together with its owning table and its type.
3. **Given** a search matching nothing, **When** it completes, **Then** it reports an empty result and a non-error exit status.
4. **Given** any engine jmdb already supports, **When** the same search is run against an equivalent schema, **Then** the result rows have the same columns and the same meaning in every engine.
5. **Given** a database the agent cannot connect to, **When** it searches, **Then** it fails with the same connection error class as existing schema commands.

---

### User Story 2 - Send a large statement without a temporary file (Priority: P2)

An agent composes a long statement — a multi-statement migration, a generated insert batch — and needs to run it. Writing a temp file only to delete it later is clumsy and leaves data on disk. The agent pipes the statement (or names a file) into the same execute command it already uses, with the same output and error behaviour.

**Why this priority**: closes a real workflow gap and needs no new semantics — the input plumbing already exists for reads; the write path just does not accept it.

**Independent Test**: pipe a statement (and separately pass a file) to the execute command; rows or the affected-row summary are identical to the same statement passed inline, and no temporary file is created by the tool.

**Acceptance Scenarios**:

1. **Given** a multi-line statement on standard input, **When** the agent executes it, **Then** it runs as one statement, with inline-equivalent output.
2. **Given** a file containing SQL, **When** the agent executes it, **Then** the result matches the inline form.
3. **Given** both inline SQL and standard input supplied at once, **When** the agent executes, **Then** the tool refuses with an explicit error naming the conflict instead of picking one silently.
4. **Given** empty input, **When** the agent executes, **Then** it refuses with an explicit error and performs no write.
5. **Given** the existing file-based execute command and any of its flags, **When** the agent uses it as before, **Then** behaviour is unchanged.
6. **Given** a connection marked read-only by the existing read-only-provider configuration, **When** the agent executes from input, **Then** the read-only refusal applies exactly as it does for inline statements.

---

### User Story 3 - Read a whole mail conversation (Priority: P3)

An agent triaging mail wants the thread, not one message. It asks for a message's conversation and receives every stored message of that conversation in a single read-only answer, oldest first, with enough identity (folder, subject, sender, date) to cite each message.

**Why this priority**: highest user value among the remaining candidates, but it needs new data captured at sync time, so it lands after the cheaper items.

**Independent Test**: sync a mailbox fixture that contains a conversation of at least three messages, ask for it by any of its message identifiers, and receive all stored members in order; ask again with the cache disconnected from the network and get the same answer.

**Acceptance Scenarios**:

1. **Given** a synced conversation of three messages, **When** the agent requests it, **Then** all three are returned in date order.
2. **Given** a message whose provider gives no conversation identifier, **When** the agent requests its conversation, **Then** that single message is returned without error, and the fallback is visible in the answer.
3. **Given** an older cache created before this feature, **When** the tool starts, **Then** the cache is upgraded in place without losing stored messages, and the conversation command explains that a re-sync is needed for older messages to be grouped.
4. **Given** no network and a synced cache, **When** the agent requests a conversation, **Then** the answer comes from the cache.
5. **Given** any mailbox, **When** the agent requests a conversation, **Then** nothing is marked read, moved, or written back to the provider.

---

### User Story 4 - Trust the HTTP client under bad answers (Priority: P4)

A maintainer testing against a controlled server can point the suite at a fake service that misbehaves on purpose: rejected credentials, a paginated endpoint, a redirect, an error status, an oversized response. Each scenario asserts the client's behaviour — retry or stop, follow or refuse, truncate or fail — so a change to those rules breaks a test instead of production.

**Why this priority**: the tool has no integration suite; these are the paths most likely to silently regress.

**Independent Test**: run the suite with no network and no credentials and see every scenario pass against the local fake server; existing unit tests unchanged.

**Acceptance Scenarios**:

1. **Given** the fake server rejects credentials, **When** the client runs, **Then** the failure is reported once, with a non-retry exit status and no secret in the message.
2. **Given** the fake server paginates, **When** the client fetches, **Then** every page is collected and the result order is stable.
3. **Given** the fake server redirects, **When** the client fetches, **Then** the configured redirect policy is honoured and redirect count is capped.
4. **Given** the fake server returns an error status or a response beyond the output limit, **When** the client fetches, **Then** the documented error or truncation behaviour occurs.
5. **Given** the live-service environment variables are unset, **When** the suite runs, **Then** live tests skip instead of failing.

---

### User Story 5 - One place decides the driver and the pool size (Priority: P5)

A maintainer changing how a connection is resolved or how a pool limit is applied edits one place and sees the change everywhere. The duplicated decisions disappear; error text and behaviour stay byte-identical for every call path.

**Why this priority**: pure cleanup with no user-visible gain, but each duplicate is a place where the next behaviour fix gets half-applied.

**Independent Test**: the covered call paths keep their current observable behaviour (identical errors and resolved drivers for the same inputs) while the duplicated decision code is gone from the tree.

**Acceptance Scenarios**:

1. **Given** each supported engine and configuration combination, **When** a connection is resolved, **Then** the resolved driver and pool limit equal the values produced before the change.
2. **Given** an invalid or missing connection setting, **When** a command runs, **Then** the error text and exit status equal the pre-change ones.
3. **Given** the refactor is complete, **When** a maintainer searches for the limit and driver-selection rules, **Then** each rule exists in exactly one place.

---

### User Story 6 - Stop carrying dead packaging recipes (Priority: P6)

A maintainer asks which packaging recipes are actually used, gets an answer backed by references, and the unused ones are deleted while everything the flake builds keeps building and every published install path keeps working.

**Why this priority**: removes real confusion for the next maintainer, at low risk once references are proven absent.

**Independent Test**: every recipe that no reference reaches is gone; the flake still builds every tool and every install module; no documented install path changes.

**Acceptance Scenarios**:

1. **Given** the reference audit, **When** a recipe has zero references in this repository and in the documented install paths, **Then** it is deleted in this feature.
2. **Given** a recipe that is still referenced anywhere, **When** the audit runs, **Then** it is kept and the reference is recorded.
3. **Given** the deletions, **When** the flake builds and the tool entry points are checked, **Then** all tools build and install exactly as before.

---

### User Story 7 - Decide whether secret scrubbing is shared (Priority: P7)

A maintainer gets a written decision rather than a refactor: either the per-tool scrubbing rules can move into one shared place with no loss of coverage, or they cannot, and the reason is recorded with the cases that block it.

**Why this priority**: the candidate is explicitly conditional; the deliverable is evidence, not code.

**Independent Test**: read the recorded decision, see every existing scrubbing case mapped to either the shared path or a documented reason to stay local, and see all existing scrubbing tests still passing with no error-text change.

**Acceptance Scenarios**:

1. **Given** the current per-tool scrubbing rules, **When** the maintainer reads the decision record, **Then** every rule and its consumer are listed.
2. **Given** the decision is "share", **When** the change lands, **Then** no tool loses a scrubbing case and no error text changes.
3. **Given** the decision is "keep local", **When** the maintainer reads the record, **Then** each blocking difference is named with the case that would break.
4. **Given** any outcome, **When** a secret-bearing failure is produced, **Then** no secret appears in output and existing scrubbing tests pass unchanged.

---

### User Story 8 - Cover the shared HTML conversion once (Priority: P8)

A maintainer changing the shared HTML-to-text conversion runs its tests in the shared package and knows which callers those tests protect, instead of relying on whichever downstream tool happens to exercise the path.

**Why this priority**: cheapest item; it protects code two tools share, but no behaviour changes.

**Independent Test**: the shared package's own test suite covers the conversion cases its callers depend on, and it passes without either tool's fixtures.

**Acceptance Scenarios**:

1. **Given** the shared conversion package, **When** its tests run alone, **Then** they cover the case classes both consuming tools rely on (structure, links, code, tables, whitespace, malformed input).
2. **Given** a deliberate break in the conversion, **When** the shared tests run, **Then** they fail.
3. **Given** the new tests, **When** both consuming tools run their suites, **Then** nothing changes for them.

---

### Edge Cases

- Schema search against a database with thousands of objects: the answer stays compact and bounded, and a narrow pattern is the documented way to narrow it.
- Schema search whose pattern matches the search's own output headers: no confusion between a match and a column heading.
- Execute-from-input where the statement is only whitespace or only comments: refused as empty, no write.
- Execute-from-input that fails mid-statement: the error names the failure and never prints the statement body — statements can carry credentials.
- Mail conversation where the provider changes the conversation identifier after a re-sync: no duplicate members and no lost messages.
- Mail conversation spanning folders: members from every folder are returned and each member names its folder.
- Mailbox with a very large conversation: the answer is bounded and says how many members were omitted.
- Fake-server scenario where the response arrives slowly or is cut off mid-body: the client fails with the documented error class, never with a hang.
- A packaging recipe referenced only from an install module but not from the flake: kept, and the reference is recorded rather than deleted.
- Any item whose investigation concludes "no change needed": the conclusion and its evidence are recorded, and the feature is complete for that item without new code.

## Requirements *(mandatory)*

### Functional Requirements

**Schema name search (jmdb)**

- **FR-001**: Users MUST be able to search table and column names by pattern in one command and receive matches without dumping the full schema.
- **FR-002**: Column matches MUST include the owning table and the column type; table matches MUST identify the object class (table or view).
- **FR-032**: The search MUST return tables and columns in one result set, and MUST let the user restrict the answer to tables only or to columns only.
- **FR-003**: The search MUST support every database engine the tool already supports, producing the same output columns and meaning for all of them.
- **FR-004**: The search MUST support the tool's existing output formats and follow its existing default format, exit-status and error conventions.
- **FR-005**: The search MUST be read-only and MUST NOT modify the database.

**SQL input from file or standard input (jmdb)**

- **FR-006**: The execute command MUST accept SQL from a named file or from standard input in addition to inline text.
- **FR-007**: Supplying more than one input source at once MUST be refused with an explicit error naming the conflict; supplying none MUST be refused as empty input.
- **FR-008**: Output and error behaviour for file and standard-input execution MUST equal the inline form for the same statement.
- **FR-009**: The tool MUST perform no writes on the empty-input and conflicting-input paths.
- **FR-010**: The existing file-based execute command and all its flags MUST keep their current behaviour.

**Mail conversation view (jmmail)**

- **FR-011**: Users MUST be able to request the conversation a stored message belongs to and receive every stored member of that conversation, ordered oldest first, each with folder, subject, sender and date.
- **FR-012**: The view MUST be read-only: no message state is sent back to the provider, nothing is marked read, moved, or deleted.
- **FR-013**: The view MUST work offline from the local cache.
- **FR-014**: Existing caches MUST upgrade in place without losing stored messages, and MUST degrade predictably (single-message answer, stated in the output) when conversation identity is unavailable for a message.
- **FR-015**: Conversation membership MUST be captured during sync for both mail providers, from whatever relationship information each provider exposes, and a member appearing in several folders MUST be returned once per stored message with its folder named.
- **FR-016**: The answer MUST be bounded for very large conversations and MUST state how many members were omitted.

**HTTP integration coverage (jconf)**

- **FR-017**: The test suite MUST cover authentication failure, pagination, redirect policy, error statuses, and output-limit handling against a controlled local server.
- **FR-018**: Those scenarios MUST run with no network access and no live credentials, as part of the tool's normal test target.
- **FR-019**: Live-service tests MUST remain optional and MUST skip when their environment is unset.

**Driver and pool-limit consolidation (jmdb)**

- **FR-020**: Driver selection and pool-limit decisions MUST each exist in exactly one place in the codebase.
- **FR-021**: Consolidation MUST NOT change observed behaviour: identical resolved values for every supported engine and configuration, and identical error text and exit status for invalid settings.
- **FR-022**: Existing behaviour MUST be pinned by tests before the duplicate code is removed.

**Packaging recipe audit (nix)**

- **FR-023**: Every packaging recipe with no reference in this repository or in the documented install paths MUST be deleted.
- **FR-024**: Every recipe that is still referenced MUST be kept, with the reference recorded in the audit result.
- **FR-025**: After the audit, every tool MUST build and install through the flake exactly as before, and no documented install path may change.

**Secret scrubbing decision**

- **FR-026**: The feature MUST produce a written decision on sharing secret scrubbing: every current scrubbing rule and its consumers listed, plus either the shared design or the blocking differences.
- **FR-027**: Under any outcome, every existing scrubbing case MUST remain covered and no error text may change.

**Shared HTML conversion tests**

- **FR-028**: The shared conversion package MUST have its own tests covering the case classes its callers depend on.
- **FR-029**: Those tests MUST fail when the conversion is deliberately broken, and MUST NOT depend on either consuming tool's fixtures.

**Cross-cutting**

- **FR-030**: Every new or changed command MUST be documented in the owning tool's installed agent instructions in the same change.
- **FR-031**: No existing flag, exit code, output format, or error contract may change except where a requirement above explicitly changes it.

### Key Entities

- **Schema object match**: an object found by name — object class (table or view), owning schema if any, name; for a column match also the owning table and the column type.
- **Conversation**: a group of stored messages related by provider relationship information; identified by the provider's conversation identity when present; members carry folder, subject, sender, date, and position in time.
- **Packaging recipe**: a build description for one tool, either shared or per tool; referenced or unreferenced by the flake and the documented install paths.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a schema with 200 or more objects, an agent narrows to the right table or column with one search command instead of a full-schema dump — verified on all supported engines.
- **SC-002**: A 5,000-line statement is executed through the tool with zero temporary files created by the tool.
- **SC-003**: A three-message conversation is returned in full by one command, offline, with no message state changed.
- **SC-004**: The HTTP suite covers all five named scenario classes and passes with the network unavailable; live tests still skip when unset.
- **SC-005**: Search for the two consolidated rules yields exactly one definition each, while the pinned tests prove identical behaviour and identical error text.
- **SC-006**: Zero unreferenced packaging recipes remain, and every tool still builds and installs through the flake.
- **SC-007**: The scrubbing decision record maps 100% of current scrubbing cases to an outcome, with all existing scrubbing tests passing unchanged.
- **SC-008**: The shared conversion package's own tests fail on a deliberate break in at least five case classes, with no fixture borrowed from a consuming tool.
- **SC-009**: Every tool's existing agent-facing usage examples still run unchanged after the batch.

## Assumptions

- The owner chose one specification for all candidates; each user story stays independently testable and independently deliverable, and a story may be dropped without touching the others.
- This batch does not depend on the separately specified "per-connection read-only providers" work (`specs/jmdb-readonly-provider/`). The new input path inherits whatever write behaviour the tool has at the time; if that work lands, its refusal applies to the new path with no extra requirement here.
- The search command reuses the tool's existing default output format and format flags; the default is not a new format.
- Clarified with the owner: one combined result set (tables and columns together) plus the ability to restrict to tables only or columns only.
- The existing file-based execute command is kept; subsuming it is a separate contract change.
- Mail relationship data comes from whatever each provider exposes, and both providers are in scope for this batch; where a provider exposes nothing, a single-message answer is an acceptable result.
- Deleting an unreferenced packaging recipe is allowed only when the audit shows no reference in this repository *and* in the documented install paths.
- The scrubbing candidate is investigative: "no change, with evidence" is a successful outcome for that story.
- Documentation-only improvements stay out of scope, as the candidate list states.
- Test servers are local fakes; no new credentials, accounts, or external services are introduced.

## Out of Scope

- Any change to an existing flag, exit code, or output format not named in the requirements.
- Rewriting the mail cache schema beyond what conversation membership needs.
- Adding new database engines or mail providers.
- Broad shared-library refactors that are not justified by a recorded decision.
