# Feature Specification: GitHub Repository Access for jget

**Feature Branch**: `feat/jget-github-repos`

**Created**: 2025-12-02

**Status**: Draft

**Input**: User description: "for jget a separate way of working with GitHub repositories — a token is attached to requests, or e.g. `git clone --depth 1` and then work with the git repository as an ordinary `cat`. Brainstorm further; the goal is that GitHub does not reject work done through jget."

## Problem

An agent that reads GitHub through `jget` hits three failures today:

1. **Refusals.** Anonymous GitHub requests run into a low request ceiling and abuse checks, and every refusal arrives as an HTTP error or as a page that looks like content but is not.
2. **Private repositories are invisible.** Without a credential the same page that exists for an owner is answered as "not found".
3. **Source files convert badly.** A file page is a JavaScript-heavy view; scraping it yields partial or empty text, so the agent gets a fragment instead of the file.

The user wants jget to be a reliable read path for GitHub repositories first, and only then a generic web reader for them.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Read a file from a GitHub repository (Priority: P1)

An agent is given a GitHub file link and needs the file's text, exactly as the repository stores it.

**Why this priority**: this is the single most common GitHub task, and today it is the one that fails most often. A working file read makes jget usable for code review, issue reproduction and documentation lookup.

**Independent Test**: fetch a known file link in a public repository with no credential configured; the output is the file's text, with the language marked, and no navigation, sidebar, star counts or JavaScript payload.

**Acceptance Scenarios**:

1. **Given** a link to a file in a public repository, **When** the agent fetches it, **Then** the output is that file's text, fenced with the language implied by the file name, and no page furniture.
2. **Given** a link to a file on a branch whose name contains a slash, **When** the agent fetches it, **Then** the branch is resolved correctly and the file text is returned.
3. **Given** a link to a file at a specific commit, **When** the agent fetches it, **Then** the file content at that commit is returned and stays stable across repeated fetches.
4. **Given** a binary file or a file above the configured size limit, **When** the agent fetches it, **Then** jget says so and returns no mangled text.

---

### User Story 2 - Browse a repository structure (Priority: P1)

An agent is given a repository link or a directory link and needs to know what is inside, or needs the project's README.

**Why this priority**: browsing is the second half of every repository task. Without it an agent can only follow links it already has, and the repository root — the most natural link to hand an agent — returns a rendered page instead of a structure.

**Independent Test**: fetch a repository root and a directory link; the answers list the entries as files or directories, and the root also carries the README text.

**Acceptance Scenarios**:

1. **Given** a directory link, **When** the agent fetches it, **Then** the answer lists every entry with its kind and size, and no page furniture.
2. **Given** a repository root link, **When** the agent fetches it, **Then** the answer carries the repository description, the default branch, the top-level entries and the README body.
3. **Given** a repository with no README, **When** the agent fetches its root, **Then** the answer lists the entries and states that no README exists, with no empty heading left behind.
4. **Given** a `tree` link pointing at a file, **When** the agent fetches it, **Then** the file text is returned rather than an empty listing.

---

### User Story 3 - Read a repository with a credential (Priority: P1)

An agent works with a private repository and with enough traffic that the anonymous ceiling is reached within minutes.

**Why this priority**: refusals are the reason this feature exists. A credential that reaches every GitHub endpoint the feature uses is what removes the ceiling.

**Independent Test**: configure a token, fetch a private repository's file and its directory listing; both succeed, and the token appears in no output, log line or error message.

**Acceptance Scenarios**:

1. **Given** a configured credential, **When** the agent fetches a file from a private repository, **Then** the file text is returned.
2. **Given** a configured credential, **When** the agent fetches a directory listing and a README of a private repository, **Then** both are returned.
3. **Given** a configured credential, **When** any command prints diagnostics, the configuration or an error, **Then** the credential never appears.
4. **Given** no configured credential, **When** the agent fetches a private repository, **Then** the answer names the missing credential instead of a bare "not found".

---

### User Story 4 - Understand a GitHub refusal (Priority: P2)

An agent runs in a loop over many links and one of them is refused.

**Why this priority**: a refusal that is indistinguishable from a page wastes the agent's whole loop; a refusal that names the cause and the wait lets it back off once and continue.

**Independent Test**: drive jget into a refusal condition and read the answer; it states the cause, the wait, and carries an exit status that differs from a successful fetch.

**Acceptance Scenarios**:

1. **Given** the credential has exhausted its quota, **When** the agent fetches any repository link, **Then** the answer states that the quota is exhausted and when it resets.
2. **Given** the credential is rejected, **When** the agent fetches any repository link, **Then** the answer names a rejected credential, not a missing page.
3. **Given** a refusal happened, **When** the agent fetches the same link later, **Then** the cached earlier refusal is not served as content.
4. **Given** a batch of links where one is refused, **When** the batch finishes, **Then** the refused link is marked as refused and the rest are unaffected.

---

### Out of Scope: Local Checkout (follow-up feature)

A local checkout ("clone then cat") is deliberately not part of this feature. It needs a source-control tool at runtime and its own cache lifecycle, and it does not remove any GitHub refusal. The follow-up feature owns it, with these acceptance scenarios carried over: a repository becomes available locally on request; a second file read works with network access disabled; no checkout is created unless requested; a missing source-control tool is named without breaking the rest of the fetch.

---

### Edge Cases

- A repository link with a trailing slash, a query string, or a `#L10-L20` line anchor.
- A `tree` link pointing at a file, and a `blob` link pointing at a directory.
- A link to a submodule entry, or to a file stored through large-file storage (the stored pointer, not the content).
- A link to an issue, a pull request, a wiki page or a gist in the same repository — these must keep working as they do today.
- A repository whose default branch is unknown and no ref is given in the link.
- A redirect from a repository page to an archive or raw host.
- A credential configured for a GitHub Enterprise host, alongside github.com.
- The same URL fetched with and without a credential in one process: the answers must not be mixed in the cache.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: jget MUST recognize the GitHub repository link shapes: repository root, directory link, file link, and their raw and line-anchored variants, on any host the settings declare as GitHub.
- **FR-002**: A file link MUST be answered with the file's stored bytes as text, marked with its language, without page navigation or scripts, without re-encoding the content, and without the size ceiling a structured interface applies to file bodies.
- **FR-003**: A directory link MUST be answered with the entries it contains, each marked as file or directory; a repository root MUST be answered with the repository description and its README.
- **FR-004**: A branch name containing a slash, a tag and a commit identifier MUST all resolve to the intended revision, and a link carrying an explicit revision MUST be answered from that revision.
- **FR-005**: jget MUST attach the configured GitHub credential to every request the feature makes, on every host it needs for GitHub: the site host, the raw-content host, the archive host and the interface host.
- **FR-006**: The credential MUST be readable from a dedicated GitHub settings section (a token, and optionally the GitHub host it answers for) in the user settings file and in the project settings file, and from dedicated environment variables, with the project file winning over the user file and the environment winning over both.
- **FR-007**: The credential MUST never reach command-line arguments, standard output, standard error, archive contents or log lines; configuration printing MUST redact it.
- **FR-008**: A refusal MUST be classified and named in plain words: credential rejected, quota exhausted (with the reset time taken from the service's own quota headers), repository or path absent, and network failure. Each class keeps its own exit status.
- **FR-009**: A refused fetch MUST NOT be stored as page content and MUST NOT be re-served from the archive as if it had succeeded.
- **FR-010**: A refused repository link inside a batch MUST NOT abort the remaining links.
- **FR-011**: The credential-scoped cache rules that exist today MUST apply unchanged: the same link fetched with and without a credential MUST NOT share a stored answer.
- **FR-012**: Directory listings and file text obtained this way MUST be readable offline after a successful fetch, under the existing freshness rules.
- **FR-013**: When no credential is configured, public repository links MUST keep working through the existing generic path; the feature MUST NOT make them harder to read.
- **FR-014**: Issue, pull-request, wiki and gist links MUST keep their current behaviour, including when a credential is configured.
- **FR-015**: Diagnostics MUST report which credential source answered a request, by name only, never by value.
- **FR-016**: The new settings, environment variables, flags and exit statuses MUST be documented in the tool's configuration document, its agent skill and its README.

### Key Entities

- **GitHub credential**: one secret naming the GitHub host it answers for, supplied through a dedicated GitHub settings section or the environment; never printed.
- **Repository reference**: owner, repository, revision (branch, tag, commit, or the default one), and an optional path inside the repository.
- **Repository entry**: a name, a kind (file or directory), and for a file a size and a language hint.
- **Refusal**: a class, a human-readable cause, and where applicable a reset time.
- **Local checkout**: one repository reference, the revision it was taken at, the moment it was taken, and the directory holding it.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Reading a file from a repository takes one command and returns text that matches the repository's stored bytes for at least 10 sampled files of different types.
- **SC-002**: With a credential configured, 100 consecutive file reads in one run produce 0 refusals; without one, the same run states its refusals clearly instead of failing silently.
- **SC-003**: 0 refusals are presented as page content, and 0 stored refusals are served as content on a later read.
- **SC-004**: 0 occurrences of the configured secret in any output, error message, archive file or log line across the test suite.
- **SC-005**: An agent gets a whole repository's file listing and one file's text in 2 commands, not one command per file, and the listing is parseable in one pass.

## Assumptions

- The feature targets github.com by default and any other host the user's settings explicitly declare as GitHub; GitHub Enterprise is covered by that declaration rather than by a separate code path.
- The existing per-origin credential mechanism (a settings entry naming an origin and a token, already used for another site integration) is the pattern to follow: one credential record per host family, resolved through the same layering and redaction. The GitHub credential gets its own settings section rather than a reused one, because a single token must answer for every GitHub host the feature uses.
- The credential source precedence is the existing one: environment over project settings over user settings. A generic GitHub token variable is honoured as a fallback when the tool-specific one is absent.
- The tool's read path stays read-only: no write, no branch creation, no pull-request action.
- A refused request stays refused until the quota resets. The transport already retries every `429` or `503` once, hint or not (`Retries: 1`, `jget/internal/cli/fetch.go:500`), so the classifier reads the final answer; this path adds no retry loop of its own.
- Large-file storage pointers are reported as such; resolving them to the real bytes is out of scope.
- Submodule contents are out of scope; the entry is listed as a submodule.
- A credential is one per GitHub origin; rotating it is a settings edit, not a command.

## Decisions

- **D-1 (scope)**: authenticated read path only. The local checkout is a separate follow-up feature; its requirements were removed from this spec, not dropped.
- **D-2 (credential)**: a dedicated GitHub settings section holding one token and an optional host, layered like every other setting, with dedicated environment variables and a generic GitHub token as fallback.
- **D-3 (content sources)**: hybrid. File bytes come from the raw-content host (exact bytes, no re-encoding, no small-file ceiling). Directory listings, repository metadata and the quota headers come from the programmatic interface, which is the only source that can supply them.

## Open Questions

- **OQ-2 (credential surface)**: Should the GitHub credential be a new dedicated GitHub settings section with its own environment variable, or reuse the existing per-origin settings entries and their documented environment names?
- **OQ-3 (interface use)**: May the feature call GitHub's programmatic interface (which gives listings, READMEs, metadata, and an authenticated quota), or must it stay on the raw-content host only to avoid any interface traffic?
