# Feature Specification: Shared `config` and `auth` commands for every tool

**Feature Branch**: `master` (no branch created; spec-kit git hook not installed)

**Created**: 2026-02-14

**Status**: Draft

**Input**: User description: "давай добавим во все тулзы команду config/auth где будет интерактивная настройка различных конфиг параметров и запись config.toml файлов" — refined in conversation to: a shared `config` command (show/path/set/unset/edit/init) and a read-only `auth status` in every tool, git-style `--global`/`--local` scope flags, `rbw` keyring support next to macOS `security`, and removal of config-file generation from the home-manager modules.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Inspect and change one setting without an editor (Priority: P1)

An agent or developer wants to know which config file a tool actually uses and change a single value there, without opening an editor and without guessing key names.

They run the tool's `config` command and see the resolved file path plus every effective setting as `key = value`, with secret values masked. They then change one value by naming its dotted key, and the same file now reports the new value.

**Why this priority**: this is the whole point of the feature. Today there is no way to see a tool's effective settings, and every write path is a one-off (`jconf` bootstrap, `jmdb connect`, `jget cookies session`).

**Independent Test**: run `config show` in a clean home, then `config set <key>=<value>`, then `config show` again: the key appears with the new value and the file path stays the same.

**Acceptance Scenarios**:

1. **Given** no config file exists for a tool, **When** the user runs `config show`, **Then** the output names the path the tool would read and the values the tool would use by default, marked as defaults.
2. **Given** a config file with three keys, **When** the user runs `config set` for a fourth key, **Then** the file keeps the three original keys and gains the fourth.
3. **Given** a config key that holds a credential, **When** the user runs `config show`, **Then** the value is rendered as masked and never printed in full.
4. **Given** a key name the tool does not know, **When** the user runs `config set`, **Then** the command succeeds and the value stays readable by the tool, because an unknown key is not silently dropped from the file.

---

### User Story 2 - Choose where the setting lives (Priority: P1)

The same user wants a per-project configuration for work that belongs to one repository, and a global one for everything else. They force the destination explicitly instead of relying on the search order.

**Why this priority**: all four tools can be configured per project and per user, and they differ in which one a user normally reaches for (`jmdb`, `jconf`, `jmmail` are usually per project; `jget` is usually global); without an explicit destination a write lands somewhere the user did not intend.

**Independent Test**: run `config set --local k=v` inside a repository: the file appears under the project directory and is git-ignored. Run `config set --global k=v`: the file appears under the user config directory and the project file is untouched.

**Acceptance Scenarios**:

1. **Given** neither flag, **When** the user sets a key, **Then** the command writes to the file the tool already resolves, and when no file exists it writes to the tool's user-level location.
2. **Given** `--local`, **When** the command creates a new project config directory, **Then** the directory is owner-only and carries an ignore file covering the config and its temporary names.
3. **Given** both `--global` and `--local`, or a flag combined with an explicit config path, **When** the command runs, **Then** it fails with a usage error and writes nothing.

---

### User Story 3 - See where a credential comes from (Priority: P2)

A user whose command failed for a missing credential asks the tool where it looks for that credential. The answer names the environment variable, the keyring entry and the config key, in the order the tool tries them, and says which one currently answers — without printing the value.

**Why this priority**: secret resolution is invisible today, so every missing credential becomes a round of guessing between env, keychain and file.

**Independent Test**: with the credential in the environment, `auth status` reports the environment as the answering source; with it removed, the same command reports the file or reports that nothing answers.

**Acceptance Scenarios**:

1. **Given** a credential present in the environment, **When** the user runs `auth status`, **Then** the output names the environment variable as the source and prints no part of the value.
2. **Given** no source holds the credential, **When** the user runs `auth status`, **Then** the output lists every source it tried, with the exact names, and exits non-zero.
3. **Given** a keyring entry, **When** the keyring is locked or its client is missing, **Then** the command still answers within a bounded time and names the next source it tried.

---

### User Story 4 - Set a tool up from nothing (Priority: P2)

A user on a machine with no configuration asks the tool for one thing: a setup command that asks only what the tool cannot default, writes the file once, atomically, and leaves the tool working.

**Why this priority**: two tools used to prompt in the middle of an ordinary command, with duplicated code; the others refused. One explicit `config init` for all four removes the duplication and the surprise, and keeps every ordinary command non-interactive.

**Independent Test**: with no config in an empty home, run `config init` from a terminal: the prompts cover exactly the required fields, a file appears, and the next ordinary command works. Run an ordinary command with no config: it fails with the existing "no config at <path>" diagnostic, now with a hint naming `config init`, and creates nothing.

**Acceptance Scenarios**:

1. **Given** no config and a terminal, **When** the user runs `config init`, **Then** the prompts ask only the required fields and the resulting file is readable by the tool.
2. **Given** no config, **When** the user runs an ordinary command that needs configuration, **Then** it fails with the existing diagnostic plus a hint naming `config init`, and never prompts.
3. **Given** the user answers nothing at the first prompt, **When** the setup ends, **Then** no file and no directory are left behind.
4. **Given** a credential would land in a file git would publish, **When** the setup reaches that field, **Then** the file is written without the credential and the output says which environment variable to set instead.
5. **Given** a config already exists, **When** the user runs `config init`, **Then** it refuses to overwrite and names the path it kept.

---

### User Story 5 - Edit the file by hand without losing comments (Priority: P3)

A user keeps comments and ordering in their config file. They ask the tool to open the file in their editor and validate it on save, instead of having the tool rewrite the file from parsed values.

**Why this priority**: the tool's programmatic writes re-serialize the file and drop comments; an editor path is the cheap escape hatch.

**Independent Test**: a file with comments is opened through the edit command, one value changes, and the comments are still there afterwards; an invalid file is reported and the command exits non-zero.

**Acceptance Scenarios**:

1. **Given** a config file with comments, **When** the user edits it through the tool, **Then** comments survive and the tool reports the file as valid.
2. **Given** a file that no longer parses, **When** the editor exits, **Then** the command reports the parse error and exits non-zero.
3. **Given** no editor is configured and no terminal is available, **When** the user runs the edit command, **Then** it fails with a usage error and touches nothing.

---

### User Story 6 - Keyring that works on Linux too (Priority: P3)

A user on Linux wants the tools to read a credential from their Bitwarden-backed keyring client, the same way macOS users read it from the system keychain, and wants a way to unlock that keyring when it is locked.

**Why this priority**: without it, every non-macOS user is limited to environment variables or a plaintext config file; and a locked vault makes the keyring silently useless.

**Independent Test**: with a configured keyring entry, `auth status` reports the keyring as the answering source on Linux; on macOS both backends are tried in a fixed order; with a locked vault every command reports it as locked, never prompts, and suggests unlocking by hand.

**Acceptance Scenarios**:

1. **Given** the Bitwarden client is installed and unlocked, **When** a credential is resolved, **Then** it is read from that client before the macOS keychain is tried.
2. **Given** the client is installed but locked, **When** an ordinary command resolves a credential, **Then** the command neither waits nor prompts, reports the source as locked, and moves on to the next source.
3. **Given** neither backend is installed, **When** a credential is resolved, **Then** the environment and the file remain the only sources and no command fails because of the missing backend.
4. **Given** a locked vault, **When** any command resolves that credential, **Then** it neither waits nor prompts, reports the source as locked, tries the next source, and the hint tells the user to unlock the keyring in their own terminal.
5. **Given** the tools are asked to unlock, **Then** they never do: unlocking stays a manual step in the user's terminal.

---

### Edge Cases

- A config file is a read-only symlink into a package-manager store: the write fails with a message naming the managed location and the way out, not a bare filesystem error.
- A config path is an environment override or an explicit flag: setup never prompts for it and never creates it.
- A secret-bearing key is set while the destination is a git work tree that ignores neither the file nor its temporary names: the credential is not written.
- Two `config set` invocations in a row: the second merges into what the first wrote, including keys the tool does not know.
- A value that is a nested table (`accounts.<name>.<field>`) is set through a dotted key without erasing sibling entries.
- A value with the wrong type for a known key is either rejected or stored verbatim; the tool's own load decides, and the failure never leaves a half-written file.
- A key removed with `unset` that never existed: the command reports that and exits zero only when the file stays unchanged.
- The keyring client returns an error other than "not found": resolution continues to the next source rather than aborting the command.

## Requirements *(mandatory)*

### Functional Requirements

**Discovery and inspection**

- **FR-001**: Every tool MUST expose a `config` command whose default action prints the resolved configuration file path and every effective setting as `key = value`.
- **FR-002**: The inspection output MUST distinguish a value read from the file from a value the tool would use by default.
- **FR-003**: The inspection output MUST mask every value the tool treats as a credential, at every nesting level.
- **FR-004**: Every tool MUST expose a `config path` action that prints only the resolved path, for scripts.

**Writing**

- **FR-005**: Users MUST be able to set one or more values by dotted key in a single invocation, and the write MUST preserve every key already present in the file, including keys the tool does not recognize. A batch either writes completely or is refused completely: no partial file and no silently skipped assignment.
- **FR-006**: Users MUST be able to remove a value by dotted key.
- **FR-007**: A write MUST be atomic: an interrupted or failed write leaves the previous file intact.
- **FR-008**: Users MUST be able to force the destination to the user-level location or to the project-level location; combining the two, or either with an explicit path, MUST fail as a usage error.
- **FR-009**: A project-level write MUST create an owner-only directory and an ignore file covering the config file and its temporary names.
- **FR-010**: The system MUST refuse to write a credential into a file a git work tree would publish, and MUST tell the user which environment variable to use instead.
- **FR-011**: A write that fails because the destination is managed by an external package manager MUST be reported as a managed-configuration problem with the way out, not as a raw filesystem error.

**Setup**

- **FR-012**: Every tool that has required fields MUST expose a setup action (`config init`) that asks only for those fields, writes one file atomically, and is the only interactive write path besides manual editing. It is the only setup path: no ordinary command prompts.
- **FR-013**: Setup MUST ask nothing and create nothing when no controlling terminal is available, and the ordinary-command failure for a missing config MUST be preserved, extended with a hint naming `config init`.
- **FR-014**: Aborting setup MUST leave no file and no directory behind.
- **FR-015**: A command that needs a config and finds none MUST fail with its existing diagnostic plus the `config init` hint, MUST NOT prompt, and MUST NOT create anything. The implicit setup two tools previously performed is removed.

**Editing**

- **FR-016**: Every tool MUST expose an action that opens the resolved file in the user's editor and validates it on exit, failing non-zero when the result does not parse.

**Credentials**

- **FR-017**: Every tool MUST expose a read-only `auth status` that lists every credential source in resolution order with its exact name, and names the one that currently answers.
- **FR-018**: `auth status` MUST NOT print any part of a credential value. A credential is *required* when the tool cannot work without it for the entities the user configured (the active `jmdb` connection whose URL carries no password, the default `jconf` target token, the `jmmail` account password); everything else is optional. The command MUST exit non-zero when any required credential has no answering source, and MUST exit zero when none is required or none is configured.
- **FR-019**: Credential resolution MUST try the Bitwarden keyring client first, then the macOS keychain, then the environment, then the file, and MUST move on to the next source when a backend is missing, locked or erroring.
- **FR-020**: Credential resolution MUST be bounded in time and MUST NOT prompt, unlock or wait for a keyring. A locked backend MUST be reported as locked, the next source MUST be tried, and the diagnostic MUST name the manual command that unlocks it.
- **FR-021**: No new login flow is introduced: the existing login command of the one tool that has one keeps its current behaviour, prompts and flag names.
- **FR-026**: The tools MUST NEVER unlock a keyring. Unlocking stays a manual step in the user's own terminal; the tools only detect the locked state, report it, and stop depending on that backend.

**Contracts and packaging**

- **FR-022**: Existing command names, flags, environment variable names, exit codes and output formats MUST NOT change, except for the removal listed in FR-024 and the removal of the implicit setup named in FR-015.
- **FR-023**: Diagnostics and prompts MUST go to stderr; only payload goes to stdout.
- **FR-024**: Packaged (declarative) configuration that writes a tool's config file MUST be removed; packaged environment-variable settings MUST stay.
- **FR-025**: The shared machinery MUST live in the shared library layer, and per-tool key sets, defaults and required fields MUST stay with their tool.

### Key Entities

- **Config location**: the file a tool reads — either explicitly named, project-level, or user-level. Carries whether it is trusted to receive secrets and whether it exists.
- **Setting entry**: one dotted key, its effective value, its origin (file or default), and whether it is a credential.
- **Credential source**: one way to obtain a credential — environment variable, keyring client, OS keychain, config value — with its exact lookup name and whether it currently answers.
- **Setup field list**: the required fields of one tool, in order, each marked as visible or secret.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A user can go from "which file does this tool use" to "I changed one value in it" in two commands, without opening an editor.
- **SC-002**: For each of the four tools, one command answers where each credential comes from, and its answer costs a single invocation.
- **SC-003**: Zero duplicated setup implementations remain: exactly one interactive setup code path serves all four tools, verified by the removal of the two existing copies.
- **SC-004**: No command introduced by this feature invents a new exit code or output stream: payload on stdout, diagnostics on stderr, existing failure codes reused.
- **SC-005**: Every credential-handling path is covered by a test that asserts the value never reaches the output.
- **SC-006**: Setting a value never destroys an unrelated key: a file with unknown keys round-trips through a write unchanged outside the targeted key.
- **SC-007**: A user with no configuration file at all can complete setup for any tool without reading documentation, because the prompts name every required field.

## Assumptions

- The four tools are invoked mostly by programs, so interactive behaviour is limited to `config init` and `config edit`; inspection, writes and credential resolution never prompt.
- Keyring unlocking is out of scope by measurement, not by preference: driving `rbw unlock` from a child process makes `pinentry-tty` reject correct passwords and leaves the terminal without echo (probe evidence in research R-06).
- A credential may legitimately live in a config file when that file is not publishable; the existing rule (file must be git-ignored) is the whole check.
- The Bitwarden keyring client is addressed as `rbw get <service> <account>`: the entry name is the keyring service the tools already use, the user is the account. Both macOS and Linux users may have `rbw` installed; macOS keeps the system keychain as the second backend.
- Comment preservation is not required for programmatic writes; the existing re-serialize behaviour stays, and the editor path covers users who care.
- Removing packaged config-file generation does not break anyone in practice: this project has no external users, so no migration path or deprecation note is needed.
- Every tool already reports which config file it uses in its own diagnostics; this feature makes that a first-class, uniform command rather than inventing new information.
- Existing tests that rely on the implicit setup flow are rewritten to assert the new failure: a missing config never prompts, it names `config init`. The old prompt labels and validators survive inside the wizard.
- Every credential a tool can consume, including jget's optional fetch tokens, is addressable through `config set`; being optional only means `auth status` does not fail when no source answers.

## Out of Scope

- Full-screen or menu-driven editing of every key.
- Machine-readable output (`--json`) for the config commands: the repository has no global output-format flag, and each tool already owns its own formatting.
- Writing credentials into a keyring from the CLI.
- Migrating existing config files or renaming any existing environment variable.
- Any change to the one existing login flow.
