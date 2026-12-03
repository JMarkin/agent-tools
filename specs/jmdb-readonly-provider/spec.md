# Feature Specification: Per-connection read-only providers in jmdb

**Feature Branch**: `master` (no `before_specify` hook configured, so no feature branch was created)

**Created**: 2026-02-14

**Status**: Draft

**Input**: User description: "для jmdb давай добавим опцию read only которая если выставлена в конфиге будет заставлять запросы любые для этого провайдера делать только в read only транзакции и писать ошибку явно что в конфиге стоит readonly не могу запускать write операции"

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Production connection that refuses writes (Priority: P1)

An operator saves a production database connection and marks it read-only once, in the jmdb config. Later, they — or an agent working on their behalf — point jmdb at that connection and send any statement, read or write. Reads work exactly as before. Any statement that would modify data or schema is refused by jmdb with an explicit error, and nothing in the database changes.

**Why this priority**: This is the whole feature. Without it a single mistyped `exec` against production can destroy data; the config flag is the only defence that survives a forgetful user or an autonomous agent.

**Independent Test**: Mark a saved connection as read-only, run one read statement (returns rows) and one write statement against a table (fails, table unchanged, error names read-only). No other story is required for this to be demonstrable.

**Acceptance Scenarios**:

1. **Given** a saved connection whose config entry is read-only, **When** the user runs a `SELECT`, **Then** rows are returned and the exit code is the normal success code.
2. **Given** the same connection, **When** the user runs an `INSERT`/`UPDATE`/`DELETE`, **Then** the command fails, the error line names read-only mode and the connection alias, and the table's contents are unchanged.
3. **Given** the same connection, **When** the user runs schema-changing statements (`CREATE`, `ALTER`, `DROP`, `TRUNCATE`), **Then** they fail the same way and the schema is unchanged.
4. **Given** a read-only connection, **When** the user runs a multi-statement script where an early statement writes, **Then** the command fails at that statement and no statement in the run left a change behind.
5. **Given** a connection whose config entry has no read-only flag, **When** the user runs a write, **Then** it succeeds exactly as it does today.

---

### User Story 2 - An explicit refusal an agent can act on (Priority: P2)

An agent runs jmdb and gets a failure. From the error text alone it learns that the connection is read-only by configuration, which connection that is, and where the configuration lives — so it can stop retrying and report the situation to the user instead of guessing at SQL syntax.

**Why this priority**: The user asked specifically for an explicit error. A generic engine error ("cannot execute INSERT in a read-only transaction") is ambiguous about where read-only came from, and an agent may retry with different SQL forever.

**Independent Test**: Trigger a write on a read-only connection, read the resulting error line, confirm it names read-only, the alias and the config path, and that it is emitted on the existing error stream without a new error prefix.

**Acceptance Scenarios**:

1. **Given** a read-only connection, **When** a write is refused, **Then** the error line follows the documented `error:<type>|<message>` shape and the message states that the connection is read-only by configuration.
2. **Given** the refusal, **When** the user inspects the output, **Then** the message names the connection alias and the config file path so the flag can be found and changed.
3. **Given** the refusal, **When** the user checks the exit code, **Then** it is one of the codes already documented for a failed statement — no new exit code appears.

---

### User Story 3 - Seeing which connections are read-only (Priority: P3)

A user lists their saved connections and sees at a glance which ones refuse writes, before sending anything to them.

**Why this priority**: Cheap observability that prevents the surprise in story 1 from being the first time a user learns about the flag. Not required for safety.

**Independent Test**: Mark one saved connection read-only, list connections, confirm the marker appears for that alias and for no other.

**Acceptance Scenarios**:

1. **Given** two saved connections, one read-only, **When** the user asks for the current connection's status on each, **Then** the read-only one is marked and the other is not (jmdb has no separate list command; `status` is the surface).

---

### Edge Cases

- **Engine without per-statement read-only control**: the guard must still hold for every supported engine, or the feature must refuse to claim protection for that engine. Silent non-enforcement is the dangerous outcome.
- **Connection supplied by environment instead of the config file**: no config entry exists, so no read-only flag applies. The user must be able to learn this rather than assume the flag covers it.
- **Read-only plus a read command that internally needs a write** (temporary tables, profiling helpers): the command fails loudly rather than returning partial data.
- **Statement that is read-only in effect but unparseable as such** (comments, CTEs, `WITH ... SELECT`, vendor-specific syntax): the guard must not block reads; a false refusal on reads is a bug of equal severity to a missed write.
- **Multi-statement script**: the run stops at the first refused statement; already-executed reads have no effect.
- **A write hidden in a procedural block or a statement the engine runs outside the guarded context**: must still be refused.
- **Config file edited down to remove the flag**: the next invocation allows writes; no cached state outlives the invocation.
- **Non-statement commands** (`explain`, schema inspection, saved output to files) keep working unchanged.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: A saved connection in the jmdb config MAY carry a read-only setting. Absence of the setting means read-write, so existing config files keep working untouched.
- **FR-002**: When the connection in use carries the read-only setting, every statement jmdb sends to that database — reads and writes alike — MUST be issued in a context the engine enforces as read-only. Enforcement MUST be the database's own, not only jmdb's inspection of the statement text, and no statement sent through jmdb MAY lift it: a script that changes a session setting and then writes MUST still be refused at the write.
- **FR-003**: Any statement that would modify data or schema on such a connection MUST fail and MUST leave no change behind, including inside multi-statement runs and scripts.
- **FR-004**: The failure MUST be reported on the existing error stream as jmdb's own `error:<type>|<message>` line stating that the connection is read-only by configuration, with the engine's own refusal text following it as described in FR-014.
- **FR-005**: The jmdb-authored refusal line MUST name the connection alias and the config file path that carries the flag.
- **FR-006**: The refusal MUST NOT introduce a new error type prefix or a new exit code; it reuses the existing statement-failure contract, so no agent that already parses jmdb output breaks.
- **FR-007**: Read operations on a read-only connection MUST behave identically to today: same output formats, same truncation notes, same success exit codes.
- **FR-008**: Metadata and schema-inspection commands (listing tables, describing a table, indexes, foreign keys, explaining a plan) MUST keep working on a read-only connection for every supported engine.
- **FR-009**: For engines that cannot enforce read-only per statement, the guard MUST be enforced by the strongest mechanism that engine offers, and a write attempt MUST still fail with the FR-004 error; an engine where writes could slip through MUST NOT be advertised as protected.
- **FR-010**: The read-only state of a connection MUST be visible when the user inspects connections or the current connection's status.
- **FR-011**: A connection supplied through the environment variable rather than the config file is never read-only, because it has no config entry. The tool's own agent-facing documentation MUST state this, so nobody assumes a config flag protects a connection that was selected another way.
- **FR-012**: Saving a connection MUST offer the read-only setting as an option of the save command, and the setting MUST persist on the saved entry so later invocations apply it. Editing the config file by hand MUST remain an equally valid way to set it.
- **FR-013**: No invocation option, environment variable or other runtime setting MAY make a connection that was resolved from the config writable. For such a connection the flag always wins; changing behaviour requires changing the saved connection's setting.
- **FR-014**: The refusal MUST be reported as jmdb's own deterministic line first — stating read-only by configuration, the alias and the config path — followed by the engine's own refusal text on a second line, passed through unchanged. The engine's text MUST NOT itself be rendered as another `error:<type>|<message>` record, so a reader sees exactly one jmdb-authored refusal per failed statement.

### Key Entities

- **Saved connection**: one named entry in the jmdb config. Attributes: name/alias, database address, engine kind, and the new read-only setting.
- **Connection in use**: the saved connection a command resolved for this invocation, together with the read-only setting that applies to it.
- **Refusal**: the reported failure for a statement issued against a read-only connection. Attributes: the connection alias, the config location, and the statement that was refused.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Across every supported engine, 100% of write statements issued against a connection marked read-only fail, with zero data or schema changes observed afterwards.
- **SC-002**: A user can tell from the error line alone that the cause is configuration, and which connection and config file to change — confirmed by a reader who never saw this specification.
- **SC-003**: Existing users upgrading with an unmodified config see no behaviour change at all: every command they ran before produces the same output and exit code.
- **SC-004**: Reads on a read-only connection succeed at the same rate as on a read-write connection in the same test matrix.
- **SC-005**: No documented output contract used by agents changes shape: error prefixes, exit codes, and output formats stay as documented.

## Assumptions

- The flag lives on the saved-connection entry, not on a global setting and not per command; one connection can be read-only while another in the same config stays writable.
- Read-only protects against accidental and agent-driven writes. It is not a security boundary against an attacker with config write access, and it does not replace database-side grants.
- Both ways of setting the flag (save-command option and hand-edited config file) write the same config entry; neither is a second source of truth.
- All three supported engine kinds are in scope; none is silently exempted.
- Changing the flag takes effect on the next invocation; no daemon, no reload signals.
- Documentation for agents (the jmdb skill contract) is updated to mention the new setting and the refusal shape, because agents are primary users of this tool.
