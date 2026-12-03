# Feature Specification: jmdb Connection Store in TOML

**Feature Branch**: `feat/jmdb-toml-config`

**Created**: 2026-12-03

**Status**: Draft

**Input**: User description: "давай сменим для jmdb конфигурацию с json на toml как у остальных тулзов"

## Context

`jmdb` keeps saved connections in a JSON file. `jget`, `jmmail` and `jconf` keep theirs
in TOML. An agent or a human moving between tools reads two formats and hand-edits two
formats, and jmdb is the only outlier. This feature makes jmdb's connection store TOML,
with the same file discipline the other tools already use.

The connection store is an agent contract: its path is documented in the jmdb skill,
in `jmdb/README.md`, in `llms.txt` and in the Home Manager module. A format change is
therefore a contract change, not a refactor, and it ships with its own acceptance
scenarios.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Read and hand-edit the store as TOML (Priority: P1)

An operator (human or agent) opens jmdb's connection store and sees the same shape the
other jmdb-adjacent tools use: tables, `key = value`, and comments allowed. They add a
connection by hand, add a comment next to it, save, and the next `jmdb status` uses it.

**Why this priority**: This is the reason for the feature. Without it nothing else
matters, because no other behavior changes.

**Independent Test**: Write a store file by hand in TOML with two connections, one
marked read-only and one comment, then run a read-only jmdb command against the active
alias and confirm the alias, URL and read-only flag are honored.

**Acceptance Scenarios**:

1. **Given** a hand-written TOML store with an active alias, **When** the operator runs
   a command that needs a connection, **Then** jmdb connects with that alias, URL and
   driver.
2. **Given** a hand-written TOML store where a connection is marked read-only, **When**
   the operator runs a write statement, **Then** jmdb refuses it with the existing
   read-only error and leaves the file untouched.
3. **Given** a hand-written TOML store containing a `#` comment and a blank line,
   **When** a jmdb command loads it, **Then** the command succeeds and does not complain
   about the comment.
4. **Given** a store saved by jmdb, **When** the operator re-reads it as text, **Then**
   the file is valid TOML, human-diffable, and contains no password that the previous
   format would have stripped.

---

### User Story 2 - An old store is refused loudly, not ignored (Priority: P2)

An operator who still has a store from the previous format upgrades the binary. jmdb
never reads the old file and never silently pretends there are no connections: the first
command that would have used it stops with an error that names the file and says how to
convert it. After the conversion the operator continues with the same alias.

**Why this priority**: The dangerous outcome of a hard format break is the silent one -
a reader that finds nothing, treats the operator as new, and prompts for a connection
while their real connections sit unread on disk. It ranks below P1 because it happens
once per operator, while P1 applies to every read.

**Independent Test**: Start from a store written by the previous version, run a command
that needs a connection, and confirm it fails with an error naming that file plus a
conversion instruction, writes nothing, and passes once the file is converted.

**Acceptance Scenarios**:

1. **Given** a previous-format store at a location jmdb searches and no new-format file,
   **When** the operator runs a command that needs a connection, **Then** jmdb fails with
   an error naming that file and the conversion step, and creates nothing.
2. **Given** a previous-format store passed explicitly by flag or path environment
   variable, **When** the operator runs any connection command, **Then** the same
   refusal happens, naming the explicit path.
3. **Given** a previous-format store and a new-format store at the same location,
   **When** jmdb resolves the store, **Then** the new-format file is used and no error is
   raised about the old one.
4. **Given** a new-format file with content that is not valid TOML, **When** a command
   loads it, **Then** jmdb fails with an error naming the file and the parse problem,
   and does not overwrite the file.

---

### User Story 3 - One format across the toolchain (Priority: P3)

An agent that owns several of these CLIs documents one config format. The jmdb skill,
`jmdb/README.md`, `llms.txt`, the wiki and the Home Manager module all name the same
file and the same format, so no reader is sent to a file that no longer exists.

**Why this priority**: Documentation drift only misleads readers, it does not break a
command. Still mandatory, because the skill and the Home Manager module are the two
places an agent learns the path from.

**Independent Test**: Grep the repository for the old file name and format after the
change; only historical specs may still mention it.

**Acceptance Scenarios**:

1. **Given** the jmdb skill, the README, `llms.txt`, the wiki pages and the Home Manager
   module as shipped after this change, **When** a reader follows any of them, **Then**
   the described file path and format match what the binary actually reads.
2. **Given** a Home Manager configuration that declares jmdb connections, **When** the
   module is evaluated, **Then** the generated file is valid TOML in the new location
   and jmdb loads it without an extra step.

### Edge Cases

- Store file exists but is empty (zero bytes): treated as "no connections" rather than a
  parse failure, matching the previous behavior for an empty JSON file.
- Store file contains JSON at the new path (an operator renamed the file by hand):
  reported as a parse failure naming the file, never silently ignored.
- A previous-format store exists next to a new-format store: the new one wins and the
  old one is not mentioned, because the operator already converted.
- A previous-format store exists in a searched location that the operator no longer
  expects (for example only the legacy home directory): still named in the refusal, so
  the operator learns which file to convert.
- A previous-format store lies beside a `config.toml` in the same directory: the new file
  wins, no refusal.
- An operator passes the old-style path explicitly (`--config …/connections.json`):
  refused with the conversion instruction, not parsed.
- No terminal attached and an old store present: the refusal uses the normal non-zero
  exit path, never an interactive prompt.
- Store file contains TOML keys jmdb does not know: unknown keys are tolerated on read,
  so a newer binary's file does not break an older one.
- Active alias names a connection that is not in the file: no active connection, the same
  outcome as today.
- Two store candidates exist on the search order (project file and XDG file): precedence
  is unchanged; only the file name inside each location changes.
- `--config` or the path environment variable points at an explicit path: an explicit path
  that does not exist is still an error, never traded for a discovered file.
- A store inside a cloned repository stays untrusted: no password from the environment or
  the keychain for it, unchanged.
- Writes keep their current permissions and atomicity: owner-only file in an owner-only
  directory; the bootstrap write is atomic and the incremental save is a plain write.
- A URL whose password would be published by a commit is still written without the
  password, and the hint still names the password environment variable and the keychain.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: jmdb MUST read its connection store from a TOML file.
- **FR-002**: jmdb MUST write the connection store as TOML for every write path: saving a
  connection, saving it read-only, and changing the active alias.
- **FR-003**: The store MUST carry the same information as today: a named connection per
  alias with a URL, an optional driver, an optional read-only flag, and the active alias.
- **FR-004**: The read-only flag MUST stay optional; an absent flag means writable, and
  hand-editing the file MUST be able to set and clear it.
- **FR-005**: The new format MUST allow comments and blank lines, since hand-editing is a
  supported workflow.
- **FR-006**: Every path on the store search order MUST be preserved: explicit flag,
  path environment variable, project directory, XDG config directory, home config
  directory, and the legacy home directory. The file inside each location becomes
  `config.toml`, matching the name jmdb's sibling tools use (clarified: `config.toml`).
- **FR-007**: An explicit path that does not exist MUST stay an error. Discovery MUST
  never fall through to another candidate after an explicit path is given.
- **FR-008**: jmdb MUST keep resolving aliases, URLs, drivers, read-only flags and
  passwords identically to today: `JMDB_URL` beats the stored active alias, environment
  and keychain passwords apply only to a trusted store, a URL password wins.
- **FR-009**: jmdb MUST NOT read a store written in the previous format (`connections.json`
  at any searched location, or any explicit path). A hard break is intended, and when no
  new-format store is resolved it MUST be loud: a command that needs a connection MUST fail
  with an error naming that file, MUST NOT create or overwrite a store, and MUST NOT fall back
  to treating the operator as new.
- **FR-018**: The refusal in FR-009 MUST tell the operator how to convert, and the same
  conversion steps MUST be documented in the jmdb skill and `jmdb/README.md`. The steps MUST
  move the old file aside before any alias is re-added; otherwise the refusal blocks the very
  command the recipe tells the operator to run.
- **FR-019**: A previous-format store produces a refusal only when no new-format store is
  resolved. When a new-format store is resolved and an old file also exists, at any
  precedence, the new-format store MUST be used and the old file MUST produce no error.
  Finding the conversion target in the wrong location is the operator's mistake to notice, not a
  reason to block a working store.
- **FR-010**: A store that cannot be parsed MUST produce an error naming the file and the
  parse problem, MUST NOT be overwritten, and MUST NOT be treated as an empty store.
- **FR-011**: An empty store file MUST be treated as "no connections", not as a parse
  error.
- **FR-012**: A store file written by jmdb MUST remain owner-only (`0600`) inside an
  owner-only directory, and the password-stripping behavior MUST stay as it is. This feature
  changes neither the permissions nor the atomicity of either write path.
- **FR-020**: The git-ignore entry that protects a project-directory store MUST follow the
  renamed file: after a project store is written, `<project>/.jmdb/.gitignore` MUST ignore the
  new name and its temp names, including in a project whose ignore file still lists the old name.
- **FR-021**: An explicit path MUST be refused only when the file it names is the old name.
  An explicit existing path with any other name MUST be read as the store, and an explicit
  missing path MUST keep its current `no config at <path>` failure — the legacy probe must
  never turn a valid explicit path into a refusal.
- **FR-013**: Unknown keys in a store file MUST be tolerated rather than rejected.
- **FR-014**: Exit codes, stdout payloads, error envelope types and error text shapes for
  connection handling MUST NOT change, except the file name and format they name.
- **FR-015**: The jmdb skill, `jmdb/README.md`, `llms.txt`, the wiki pages that name the
  store, and the Home Manager module MUST all describe the new file and format.
- **FR-016**: The Home Manager module MUST emit the new format at the new path, so a
  declarative configuration keeps producing a loadable store.
- **FR-017**: The store must remain usable without any other tool installed; no new
  runtime dependency for the user.

### Key Entities

- **Connection**: one saved database address. Alias (the name a user types), URL, optional
  driver name, optional read-only flag.
- **Connection store**: the whole file. A set of connections keyed by alias plus the
  optional active alias. Owned by the user, hand-editable, ignored by git when it sits in
  a project directory.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A store written and read back by the new binary round-trips every field
  (alias, URL, driver, read-only flag, active alias) with 100% fidelity in tests.
- **SC-002**: All pre-existing store-path and connection-resolution tests pass with only
  fixture files changed to the new format, and zero assertions weakened or deleted.
- **SC-003**: An operator upgrading with an old store present gets exactly one blocking
  error that names the file and the conversion step; after following it, every saved
  alias resolves (verified by a start-from-old-file test and a post-conversion test).
- **SC-004**: No document, skill or module presents the old file name as the live store: the
  only occurrences of `connections.json` left are the sentinel constant and legacy tests in
  `jmdb/internal/store`, and the conversion steps that FR-018 requires.
- **SC-005**: Every command that reads the store reports the same alias, URL, driver and
  read-only state as before the change, for the same logical input.

## Assumptions

- Only the file format and file name change. The search order, trust model, password
  sources, exit codes and output shapes stay as they are; this feature is not an
  opportunity to redesign connection handling.
- Migration is a manual, documented, one-time step (clarified: hard break). jmdb ships no
  auto-conversion code; the only obligation is that the break is impossible to miss and
  the conversion is written down.
- The existing shared path-resolution and secret helpers stay shared; this feature does
  not move them.
- A TOML library already used by the other tools in this monorepo is reused; no new
  dependency is introduced for the user or the build.
- Users hand-edit the store; therefore comments must survive a read and formatting must
  be stable enough to review in a diff.
- Historical specs under `specs/` that describe the old format are not rewritten; they
  describe a past state.
