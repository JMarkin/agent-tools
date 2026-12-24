# Feature Specification: shared jconf/jget/jmmail navigation and jconf page cache and edits

**Feature Branch**: `master`  
**Created**: 2026-12-24  
**Status**: Draft  
**Input**: Let agents check freshness once, read local Markdown repeatedly and change only a known fragment.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Read a complete local page (Priority: P1)

As an agent I need a private local copy and explicit freshness evidence.

**Why this priority**: Every later selection depends on the same complete page.
**Independent Test**: Fetch a long page twice, advance the remote version, then disconnect.
**Acceptance Scenarios**:
1. **Given** a cold cache, **When** stdout stops early, **Then** the file still contains the last line.
2. **Given** a saved copy, **When** versions agree, **Then** only metadata crosses the network; a changed version replaces the entire copy.
3. **Given** a remote failure, **When** a valid matching copy exists, **Then** return it with the error tag; otherwise keep the original failure.
4. **Given** local-only or bypass mode, **When** reading, **Then** avoid the network or cache respectively.

### User Story 2 - Navigate long pages (Priority: P2)

As a reader I want an outline, a heading subtree or exact lines without loading irrelevant text into context.

**Why this priority**: Reduces repeated agent output.
**Independent Test**: Compare selected lines against the local file including Unicode and fenced examples.
**Acceptance Scenarios**:
1. **Given** nested headings, **When** requesting the outline, **Then** each range includes its children and stops before the next peer or ancestor.
2. **Given** duplicate headings, **When** selecting by name, **Then** reject ambiguity and allow selection by range instead.

### User Story 3 - Patch without destroying surrounding content (Priority: P3)

As an editor I want a reviewed, version-bound change without losing macros.

**Why this priority**: Publishing needs stronger safeguards than reading.
**Independent Test**: Edit one paragraph next to a macro, then retry with a stale version.
**Acceptance Scenarios**:
1. **Given** an exact unique phrase or safe block range, **When** previewing, **Then** show the proposed change without publishing or touching the cache.
2. **Given** matching versions, **When** publishing, **Then** only the selected source changes and the local view refreshes.
3. **Given** a concurrent edit or unsafe match, **When** publishing, **Then** do not overwrite or retry.

### User Story 4 - Select the same content in jget (Priority: P2)

As an agent I want the same line and heading operations for fetched and local Markdown without changing what the archive stores.

**Why this priority**: Reuse the navigation vocabulary without duplicating parsing or weakening guards.
**Independent Test**: Select a late section from a guarded web fixture and a stored copy with a small token budget.
**Acceptance Scenarios**:
1. **Given** identical rendered Markdown, **When** either CLI selects a range, section or outline, **Then** the selected body agrees before formatting and budgets.
2. **Given** a first fetch with selection, **When** a later offline request selects a different part, **Then** the complete available source remains accessible with the same guard evidence.
3. **Given** an invalid combination, **When** invoking fetch, **Then** return usage before acquiring the source or modifying an output file.

### User Story 5 - Read late lines of a message (Priority: P2)

As a mail reader I need a precise range without losing the complete cached body or marking mail read.

**Why this priority**: Long plain-text messages benefit from the same numbering as the document tools.
**Independent Test**: Select lines beyond byte 4,000 from cached and lazily loaded mail, then read a different range offline.
**Acceptance Scenarios**:
1. **Given** a cached message, **When** selecting with --sync never, **Then** only the body changes and no backend or secret provider runs.
2. **Given** missing content, **When** selecting offline, **Then** report not found without a connection; ordinary reads keep their current fallback.
3. **Given** a lazy MIME load, **When** selecting and limiting output, **Then** save full content after successful output and preserve read status.

### Edge Cases

Treat corrupt or mismatched copies as absent. Reject conflicting modes, impossible selections and unsafe paths. Never conceal a failed freshness check behind truncation. A successful publish followed by failed local refresh must not cause another publish.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Store each downloaded current page from read commands (including attachment download --all and attachment images page resolution, excluding mutation preflight and historical bodies) as complete clean Markdown at .jconf/cache/<target>/<id>.md for project configuration or $XDG_CONFIG_HOME/jconf/cache/<target>/<id>.md globally (default ~/.config/jconf). Retain ID, server, URL, title, space, version, updated and fetched dates and integrity evidence separately. Never replace current with history.
- **FR-002**: Limit directories/files to owner access (0700/0600), isolate targets and servers, reject unsafe paths and inconsistent pairs; concurrent reads must never combine revisions. Exclude every managed cache file, including temporary files, from ordinary Git staging before writing private data. Never persist credentials or log page content.
- **FR-003**: On page get, fetch once on a miss; otherwise check remote version without body and reuse only on equality. Do not accept a reload older than its probe. Preserve the existing list of dropped element names and warnings on cached Markdown reads. Reject missing or null remote storage values; accept explicit empty strings. Refresh changed content in full before selection, independent of stdout limits.
- **FR-004**: On any remote read failure including 401/403/404, return a valid matching copy with :stale and :error:<status-or-category>, exit 0 when a marked response fits. If mandatory tags cannot fit, fail with usage (2) and no data, overriding fallback success. Without one propagate the error. A version regression returns :stale :error:upstream without replacing the snapshot. Never fallback on user input errors or writes.
- **FR-005**: Support --offline without network or secret resolution, --no-cache without snapshot reads or writes (explicit -o outside the cache remains available with path protection), and --path for metadata plus local path only. Reject incompatible combinations. Offline miss returns not found.
- **FR-006**: Preserve existing metadata, exit codes unless specified, and text/JSON/JSONL envelopes. Add page get tags, path when available and selection bounds where applicable. Distinguish :hit, :miss, :refreshed, :offline, :no-cache, :stale; add :partial and :truncated independently. Keep tags out of Markdown. Never emit unmarked stale data.
- **FR-007**: Support mutually exclusive --lines N, A:B, A:, :B (one-based inclusive), --toc and --section NAME over full Markdown. Include nested sections, ignore fenced headings, reject missing or ambiguous names and invalid ranges with usage errors. Apply stdout limits last; -o saves the entire selection.
- **FR-008**: Add page update --lines with replacement body and --old-text with --new-text for a single literal match. Require an ID-bearing reference (ID or supported page URL) on the configured origin and base path and positive --version for both preview and publish of these new forms. Preserve existing whole-page and section commands. Reject conflicting inputs and ambiguous or absent matches.
- **FR-009**: Read live source for edits, reject stale pins and server conflicts (exit 7), never retry conflicts or follow publication redirects. Preserve every source byte outside the selected span. Reject unsafe mappings before publication. Support --dry-run without remote or cache mutation. With --max-bytes 0 the preview must show the replacement even beyond the default cap.
- **FR-010**: Refresh the affected page after successful create, update, move or copy; invalidate after confirmed delete. A reload below the confirmed version is a failed refresh. After a confirmed publish with failed refresh invalidate only snapshots older than the confirmed revision, never an equal or newer verified copy, warn explicitly if removal is impossible, and report refresh failure separately without changing publish success. No cache mutation on failed writes. A copy with failed attachment transfer is a failed command even if the destination page exists. Preserve its error; never retry the create. A later explicit read can populate that snapshot.
- **FR-011**: Document agent and human workflows, including freshness tags, direct read-only file use, warnings for stale data, and prohibition on automatic edits from offline/stale reads. Require approved failing tests before implementation.

- **FR-012**: Both jconf page get and jget fetch MUST apply FR-007 identically to rendered Markdown. Exclude metadata, use the same boundaries and usage errors, and preserve the original bytes before tool-specific presentation.
- **FR-013**: jget MUST select after ordinary acquisition, guard checks and any archive handling but before token limits, including local, web, Git/Gist, stored, offline, revalidated and --at results. Never archive only the selection. Preserve original truncation, guard, cache, credential and warning signals and recompute output tokens. Save the complete selected payload with -o.
- **FR-014**: Restrict jget selectors to fetch. Reject combinations with --route-only, --raw-html, --diff, --focus or --json-path and reject automatic raw output. Preserve existing CLI behavior without selectors, including context and submit. New jget archive metadata may carry optional evidence of completed guards. Document both tools and test parity.

- **FR-015**: jmmail read MUST support the FR-007 --lines forms on full plain BodyText after MIME conversion, excluding headers, recipients and attachments. Preserve ID/prefix, folder checks, attachment flags, formats and read-only mailbox state. Support mutually exclusive --toc and --section on explicit Markdown and HTML headings. No inferred headings or search flags.
- **FR-016**: With any mail selector, enforce --sync never without backend, secrets or update checks, and return 4 for unavailable body. Preserve auto/force policies and backend errors. Save full lazy-loaded BodyText and MIME atomically together only after complete successful output; on writer failure return 1 without saving. Without a selector preserve existing mail behavior.
- **FR-017**: Apply --body-bytes after line selection, then enforce JMMMAIL_BUDGET on complete selected mail output including framing. Only real shortening counts as truncation. Preserve UTF-8, structured syntax, metadata and warning signals. Reject invalid or insufficient budgets (3) without partial output.
- **FR-018**: jget selectors must reject guard bypass, never serve an unverified archive rendition, respect credential and storage policy, and report findings even outside selected content, in every format. Require both checks to complete on the actual source behind the rendered result, including browser-generated markup. Incomplete checks fail closed for selectors. Never reuse focused or JSON-subtree results as full content. Never overwrite archive files through output aliases. Retain the stronger archive entry even when ineligible to serve. Do not deduplicate a changed guard report just because Markdown matches.

### Key Entities

- Page snapshot: target, server, page identity, revision and complete local text.
- Selection: inclusive bounds or heading subtree in one revision.
- Edit: pinned revision, unique source span and replacement.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Across ten unchanged repeat reads, users download zero additional page bodies. Offline reads make zero network calls.
- **SC-002**: Users recover the last line of a 100,000-byte page despite the default output limit; all tested ranges match the local copy.
- **SC-003**: In all simulated remote failures readers see a marked fallback or a failure, never an apparently fresh copy.
- **SC-004**: All accepted edits preserve surrounding content byte for byte; unsafe or stale proposals cause zero successful writes.
- **SC-005**: An agent following only the skill can locate, inspect, preview and safely update a page without manually editing cache files.

- **SC-006**: Both tools return identical pre-budget selections for every common fixture. A later offline fetch can read a different section with no additional request. No selection suppresses a guard finding elsewhere in the source.

- **SC-007**: On plain text shared by all three tools, every range yields identical body bytes before presentation. Selected mail reads beyond byte 4,000 make zero status writes and zero offline connections. Subsequent reads can retrieve unselected text.

## Assumptions

Confluence version, not local time, determines freshness. A local copy can remain readable after remote deletion or revocation; this is intentional. Use a separate target for each account. No background sync, attachment ranges, new historical cache, heuristic mail heading detection or search. FR-001 through FR-011 describe jconf; FR-012 through FR-014 and FR-018 concern jget selection; FR-015 through FR-017 cover jmmail read only. Backlog: evaluate --grep with external rg/grep versus native Go; share via lib only with a second identical consumer.
