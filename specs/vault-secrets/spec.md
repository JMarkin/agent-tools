# Feature Specification: Source references and Vault secret backend

**Feature Branch**: `master` (no `before_specify` hook installed, so no branch was created)

**Created**: 2026-12-14

**Status**: Draft

**Input**: User description: "добавь в секреты и взятия данных из различных vault приложения интеграцию с https://github.com/hashicorp/vault" — then clarified in chat: HashiCorp Vault only in v1, token authentication only, and instead of inserting the vault into a fixed precedence order, config values gain explicit source references such as `{{env:NAME}}`, `{{vault:MOUNT/PATH#FIELD}}` and the same form for the other sources.

## Clarifications

### Session 2026-12-14

- Q: Should a configured jget code-host reference override an ordinary environment token? → A: B. Preserve the existing environment-token priority for jget code-host credentials; make `auth status` and documentation match runtime selection. Other credential flows keep their existing reference semantics.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Point a config key at a secret instead of pasting it (Priority: P1)

An agent or developer keeps credentials in a secret store and does not want a literal value in any config file. They write a config value as a reference to the source, for example an environment variable or a vault path, and the tool resolves it when it reads the config.

The command itself is unchanged: same flags, same output shape, same exit codes. Only the place the value comes from is stated in the config.

**Why this priority**: this is the mechanism the requester asked for and every other story rides on it. On its own it already removes literal secrets from config files for sources that exist today.

**Independent Test**: put a reference in a config value, run a command that reads that key, and confirm the command sees the referenced value while the config file still holds no literal secret.

**Acceptance Scenarios**:

1. **Given** a config value written as a reference to an environment variable, **When** a tool reads that key, **Then** it receives the environment variable's value and the config file contains no secret.
2. **Given** a config value written as a reference to a keyring entry, **When** a tool reads that key, **Then** it receives the keyring value.
3. **Given** a config value written as a plain literal, **When** a tool reads that key, **Then** it receives the literal, unchanged.
4. **Given** a config value holding a reference to a key that does not exist in the named source, **When** the tool reads that key, **Then** it fails with a diagnostic naming the source and the reference, and never substitutes an empty value.

---

### User Story 2 - Read a credential from HashiCorp Vault (Priority: P1)

A user keeps credentials in HashiCorp Vault. They configure the vault address once and reference a path in their config the same way they reference an environment variable. The secret never appears in the config file, the environment or the keyring.

**Why this priority**: the vault is the reason for the feature. Without it, references only rename existing sources.

**Independent Test**: configure a vault address, reference one vault path in a config value, run a command that needs that credential, and confirm the value arrives from the vault with no environment variable set and no keyring entry.

**Acceptance Scenarios**:

1. **Given** a configured vault and a stored credential, **When** a tool reads a config value referencing that path, **Then** the credential arrives from the vault.
2. **Given** a vault path holding several fields, **When** a reference names one field, **Then** only that field is read.
3. **Given** a reference that names a vault path with no stored record, **When** a tool reads it, **Then** the diagnostic says the path is absent rather than "permission denied".
4. **Given** a stored secret, **When** the tool reports the failed lookup, **Then** neither the secret value nor the vault token appears in stdout, stderr or logs.

---

### User Story 3 - See which source answered (Priority: P1)

Someone debugging an authentication failure asks the tool where a value came from. `auth status` and `config show` already report per credential which source answers, with secret values masked.

With references and a vault configured, those reports name the referenced source, and show the reference text instead of the resolved value, so a report can be shared without leaking.

**Why this priority**: these reports are agent-facing contracts. A source that is invisible to them turns "why did this fail" into guesswork.

**Independent Test**: with one reference configured, run `config show` and `auth status`, and confirm both name the referenced source and print no resolved value.

**Acceptance Scenarios**:

1. **Given** a config value written as a reference, **When** the user runs `config show`, **Then** the key is printed as its reference text and marked as a reference, never as the resolved value.
2. **Given** an optional credential whose selected reference source is not configured, **When** the user runs `auth status`, **Then** that source is listed with a "not applicable" or "unavailable" state and the command exits successfully; required credentials retain their documented failure code.
3. **Given** a project-local, untrusted config file containing references, **When** a tool reads it, **Then** vault and keyring references are refused as credentials, matching how environment and keyring values are already refused for untrusted configs.

---

### User Story 4 - Fail clearly when a source does not answer (Priority: P2)

A user's vault is sealed, its token expired, or the server sits behind a VPN that is down. The tool must not hang, must not silently fall through to another source when the config named one explicitly, and must not print the token or the response body.

**Why this priority**: a secret store on the credential path of four CLIs turns a network problem into a hang or a leaked token if handled badly. Still bounded on top of a working story.

**Independent Test**: configure a reference to an address that refuses connections, run a command that needs it, and confirm it returns inside the documented timeout with a diagnostic on stderr and nothing on stdout.

**Acceptance Scenarios**:

1. **Given** an unreachable vault, **When** a command needs the referenced credential, **Then** it gives up within the documented timeout and exits with the code the docs assign to that failure.
2. **Given** a vault that answers "permission denied" for a path, **When** a command reads the reference, **Then** the diagnostic names the backend, mount and path and never echoes the token or raw response.
3. **Given** a command that needs no credential, **When** the tool runs, **Then** it makes no request to the vault at all.

---

### User Story 5 - Use more than one vault (Priority: P3)

One user keeps database passwords in one vault mount and API tokens in another, or works against a dev and a prod vault. The configuration must express which credential lives where.

**Why this priority**: useful, and with references it is mostly a naming problem. Most likely place for scope creep, so it sits last.

**Independent Test**: configure two vault backends, reference one path from each, and confirm each reference resolves from the backend it names.

**Acceptance Scenarios**:

1. **Given** two configured vault backends, **When** two references from different backends are read, **Then** each resolves from the backend it names.
2. **Given** two references from different backends and one from the default backend, **When** `auth status` runs, **Then** every line names its backend.

---

### User Story 6 - Share diagnostics without leaking credentials (Priority: P1)

An operator shares configuration and failure reports before publishing a release. Every
report must mask Vault authentication tokens, and every command must either use the
reported credential source or stop before accessing the target page.

**Independent Test**: use only synthetic credentials, local fixtures and fake renderers to
exercise all five final-review cases without a real secret store, browser or live server.

**Acceptance Scenarios**:

1. **Given** default and named Vault tokens in trusted config, **When** jget prints config or doctor config, **Then** neither token appears in stdout/stderr and repeated reporting leaves the original config unchanged.
2. **Given** private components in a Vault base URL, **When** transport, response-read or HTTP-status failure occurs, **Then** the error retains backend, requested mount/path and failure class without the URL userinfo, base path, query or fragment.
3. **Given** a selected credential reference fails, **When** `jget browser` runs, **Then** the source's existing error code survives and no browser is constructed or renderer/page fetch called; an ordinary absence of cookies without a credential error still permits rendering.
4. **Given** a trusted jget code-host declaration has both an ordinary environment token and a reference, **When** runtime or `auth status` selects a source, **Then** both select the existing winning environment variable without reading the referenced source; if no environment candidate wins, the selected reference alone determines success or failure.
5. **Given** an agent follows `llms.txt`, **When** it requests a version or verbosity, **Then** `--version` prints the version while `-v`/`-vv`/`-vvv` retain logging semantics in all four tools.

---

### Edge Cases

- A selected reference embedded in longer text is a configuration error, not substring expansion or a silent literal; the documented escape remains a literal. Overridden code-host tokens follow FR-006.
- A selected reference to an unknown source (`{{nope:…}}`) or malformed reference produces a configuration error naming the key before any network call; an environment-overridden jget code-host token is not parsed, including malformed/unknown-source text.
- A reference used recursively (a referenced value that itself contains a reference): expansion happens once, never recursively.
- A reference written with surrounding spaces inside the braces (`{{ vault: X }}`): accepted and trimmed, so hand-edited configs still work.
- A literal `{{` that must survive: an escape form is documented, and an unescaped unknown source name is an error, never a silent literal.
- A vault record whose named field exists but is an empty string: treated as a miss with a diagnostic that says the field is empty, because an empty credential is never useful.
- A secret value containing characters that break URL userinfo or TOML: it passes through the existing escaping and URL-encoding helper, never string concatenation.
- Resolved values MUST be scrubbed like every other secret, so a failed command cannot print them.
- Several references resolved in one run: they resolve independently, and one failure does not abandon the others mid-command in a way that leaves a half-configured client.
- A redirect from the vault address MUST NOT carry the vault token to a different host.
- Leases, renewal and revocation are out of scope: the tool reads a value.

## Requirements *(mandatory)*

### Functional Requirements

#### Source references

- **FR-001**: A string configuration value MUST be able to name its source as a reference in the form `{{source:argument}}`, and a value with no reference MUST be used as a literal, unchanged.
- **FR-002**: The reference form MUST be expandable for every source the tools already support, not only for the vault: at minimum the environment and the keyring.
- **FR-003**: A reference MUST be resolved exactly once, when the config value is read, and the resolved value MUST NOT itself be scanned for further references.
- **FR-004**: An unknown source name, malformed reference or reference embedded in longer text MUST produce a configuration error naming the key before any network request when that credential value is selected; an overridden jget code-host declaration under FR-006 is not parsed or resolved.
- **FR-005**: A selected reference that does not resolve MUST fail loudly with a diagnostic naming the source and the reference. It MUST NOT silently become an empty string or fall through to another source; an environment token selected before a reference under FR-006 is not a reference failure.
- **FR-006**: An explicit reference selects its source except for jget code-host credentials (`code_hosts[].token` and legacy `github.token`), where the existing trusted-origin environment-token priority applies before a configured reference or literal; once a reference is selected, it has no fallback.
- **FR-007**: References MUST NOT introduce interactive behaviour. No reference form may cause a prompt.

#### Vault backend

- **FR-008**: The vault backend MUST read one field of one key/value record, given a configured address, an optional namespace, a mount and a path.
- **FR-009**: The reference syntax MUST NOT expose the key/value engine version: v1 and v2 layouts are a backend detail selected by configuration.
- **FR-010**: Only HashiCorp Vault is in scope for v1. A second production backend is out of scope; a fake backend exists for tests only and is named in the plan.
- **FR-011**: Vault authentication in v1 is a token, resolved through the existing credential sources. It MUST NOT be a command-line flag, and the tool MUST NOT persist it.
- **FR-012**: Multiple vault backends MUST be expressible, so two credentials from different mounts can name different backends. The set of backend names MUST be bounded and documented.

#### Ordering, scope and safety

- **FR-013**: The tool MUST bound every vault interaction with a timeout, and MUST treat a timeout, a sealed vault or a refused connection as "this source did not answer".
- **FR-014**: Resolved secret values and vault tokens MUST be scrubbed from every error message, diagnostic and log line, using the scrubbing the tools already apply.
- **FR-015**: A diagnostic for a failed lookup MUST name the backend, mount and path, and MUST NOT echo the token or the raw response body.
- **FR-016**: A reference in a project-local, untrusted config file MUST NOT reach a vault or the keyring, matching the existing refusal of environment and keyring sources for untrusted configs.
- **FR-017**: Resolution MUST be read-only: no create, update, delete, unseal, renew or revoke.
- **FR-018**: The tool MUST NOT write resolved values to disk, to a cache or to the Nix store, and MUST NOT introduce a response cache.
- **FR-019**: A command that needs no credential MUST make no vault request.

#### Reports and contracts

- **FR-020**: `config show` MUST print a referenced value as its reference text, marked as such, and MUST mask it if the reference targets a secret source.
- **FR-021**: `auth status` MUST report each referenced credential's source with one of the existing source states and MUST mask the value.
- **FR-022**: Configuration keys, reference syntax, environment variables, exit codes and report formats MUST be documented in affected tool READMEs and installed skills. Root `llms.txt` is the contract index: it MUST link those details and accurately distinguish version flags from logging verbosity.
- **FR-023**: The source names in scope for v1 are `env`, `keyring` and `vault`. `file:` is out of scope, because reading a secret from a named file is already what a plain config value does. `exec:` is out of scope, because it would let a config file name a command to run.

#### Final-review publication safeguards

- **FR-024**: jget `--print-config` and doctor configuration reports MUST mask every non-empty default/named Vault authentication token, leave empty tokens empty, preserve existing report shapes and never mutate the original configuration while rendering.
- **FR-025**: Every Vault transport, response-read and HTTP failure diagnostic MUST preserve the backend identifier, requested mount/path, reason and existing error code while showing only a safe scheme/host/port identity for the backend URL; it MUST omit URL userinfo, base-address path, query and fragment, including unregistered synthetic secrets and malformed addresses.
- **FR-026**: `jget browser` MUST propagate a selected credential-reference error before browser construction or page rendering, preserving Config 3 / Upstream 13 and preventing fallback to anonymous or session content; ordinary no-cookie success remains unchanged.
- **FR-027**: jget code-host runtime and `auth status` MUST apply the same trusted-origin environment precedence, ambiguity and duplicate-origin rules under FR-006. Reporting MUST identify the winning environment variable without resolving an overridden reference; if no environment candidate wins, it MUST report the selected reference using existing local-availability states without a Vault request. Config reporting still describes the stored reference, not a substituted value.

### Key Entities *(include if feature involves data)*

- **Source reference**: text inside a config value naming where the value comes from. Attributes: source name, argument, optional field selector, whether it resolved.
- **Source**: one kind of place a value can come from (environment, keyring, config file, vault backend). Attributes: name used in a reference, whether it is configured, whether it answered.
- **Vault backend**: a configured store. Attributes: name, address, optional namespace, key/value engine version, optional certificate override, timeout. Holds no secret values.
- **Vault record**: what a path holds. Attributes: mount, path, fields, optional version selection.
- **Resolved value**: what one reference yields. Attributes: the value (never logged), the source that produced it, and the failure reason when it did not resolve.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A user can run a credential-needing command in any of the four tools with zero literal secrets in any config file they own.
- **SC-002**: In reference-resolution and diagnostic runs, zero unmasked resolved credentials or Vault authentication token values appear in stdout, stderr, `auth status`, `config show`, jget `--print-config` or doctor configuration reports; Vault errors reveal no private base-URL components.
- **SC-003**: With a source unreachable, a command returns a diagnostic within the documented timeout and never hangs indefinitely.
- **SC-004**: A config file with no references retains existing behavior and source precedence: existing regressions pass and the reference feature introduces no new secret-source requests; normal destination access remains unchanged.
- **SC-005**: A selected malformed or unknown reference is reported as a configuration error naming the key, in under one second and before any network request; an overridden jget code-host reference follows FR-006 instead.
- **SC-006**: An agent reading only the README and the installed skill file can configure a vault and diagnose a failed reference without asking a human.
- **SC-007**: All five final-review cases in US6 pass offline: token masking plus immutable rendering, safe Vault errors, forced-browser fail-closed behavior, environment-priority report parity and the documented version/verbosity distinction.

## Assumptions

- The reference syntax applies to config values read by the shared config code. A credential flag may also carry a reference and is expanded at the same point; the flag itself stays non-interactive.
- Canonical spelling is `{{source:argument}}` with no inner spaces; surrounding spaces are tolerated and trimmed.
- Expansion happens once, when a value is read. Recursion, watchers and lazy re-resolution are out of scope.
- The vault argument names mount and path in a human-friendly form; the mapping to the engine's API layout belongs to the backend.
- Default behaviour with no reference is unchanged: the existing source order and its trusted/untrusted rule stand. Owner-selected option B also preserves jget code-host environment priority over configured references, including the legacy GitHub compatibility section; this does not change other credential flows.
- Single-user, single-machine use. No shared cache, no daemon, no lease management.
- Live vault tests are opt-in behind an environment variable and skip when it is empty.
- "и подобное для всего" is read as "every source the tools already have" = environment, keyring, vault. Adding a new kind of source (a file, a command) is not implied.