# Tasks: shared `config` and `auth status` commands

**Input**: Design documents from `specs/tool-config-auth/`

**Prerequisites**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [data-model.md](data-model.md), [contracts/](contracts/)

**Tests**: required — the project constitution makes test-first non-negotiable, so every behaviour task is preceded by its test task.

**Organization**: grouped by user story from spec.md, in priority order. Each story is independently testable.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: parallel-safe (different files, no dependency on an unfinished task). Tasks that touch the same file are never both `[P]`.
- **[Story]**: US1…US6 from spec.md
- Every task names its requirement ID and the exact file path

## Path Conventions

Monorepo: shared code in `lib/`, per-tool code in `<tool>/internal/`, packaging in `nix/`. Tests sit next to the file they cover (`*_test.go`).

---

## Phase 1: Setup

**Purpose**: record the baseline and the labels the wizard must keep.

- [ ] T001 Record the pre-change baseline in the PR notes: `make test`, `make lint`, `nix build .#jmdb .#jget .#jmmail .#jconf` outputs (FR-022)
- [ ] T002 [P] Capture the field labels, validation rules and retry behaviour of the two existing prompt flows (`jconf/internal/cli/prompt.go`, `jmdb/internal/cli/bootstrap.go`) into `lib/config/testdata/setup/*.txt`, since the wizard keeps them while the implicit trigger goes away (FR-012, FR-015)
- [ ] T003 [P] Inventory jget credential paths in `jget/internal/cli/credentials.go` and `jget/internal/cli/config.go` (per-host `token`, `GITHUB_TOKEN`/`GITLAB_TOKEN`, `JGET_LOGIN_*`, cookie sessions), mark every one optional per the gate decision, confirm each is settable through `config set`, and record the table in `specs/tool-config-auth/research.md` (FR-005, FR-017, FR-018)

---

## Phase 2: Foundational (blocking — every story depends on it)

**Purpose**: the write foundation and the shared document layer. No command works before this phase lands.

- [x] T004 [P] Test fail-closed git state: unknown state (no `git`, `rev-parse` failure) reports not-allowed for a secret, in `lib/config/write_test.go` (FR-010)
- [x] T005 Make `queryGitIgnore`/`SecretAllowed` fail closed in `lib/config/write.go` (FR-010)
- [x] T006 Test the publishing path in `lib/config/write_test.go`: `WriteAtomic` creates a `0600` temp file in the same directory and renames it over the destination; no partial file on write/close/rename failure; a symlink destination is refused with the managed-config message; a local write creates a `0700` directory plus an ignore file covering `TempNameShape`; a failed write removes only what the command created (FR-007, FR-009, FR-011)
- [x] T007 Implement `WriteAtomic`, the symlink refusal and the local-directory/ignore-file creation in `lib/config/write.go`, next to `EnsureIgnoreFile` and `TempNameShape`; state in the doc comment that `WriteNew` refuses to replace while `WriteAtomic` replaces (FR-007, FR-009, FR-011)
- [x] T008 [P] Test `Scope`/`LocateScope` in `lib/config/config_test.go`: default follows `Locate`; a missing default falls to the user-level path; `--global` and `--local` force their paths; `global`+`local`, and either with an explicit path or the config environment variable, are usage errors before any filesystem change (FR-008)
- [x] T009 Implement `Scope`, `ScopeDefault/Global/Local` and `LocateScope` in `lib/config/config.go` (FR-008)
- [x] T010 [P] Test `ReadDocument`/`SetValues`/`UnsetValue` over `map[string]any` in `lib/config/document_test.go`: scalar types, quoted dotted names (`targets."team.prod".token`), arrays of tables, unknown-key survival, sibling survival, duplicate assignments, traversal through a scalar rejected, out-of-range index rejected, batch refused as a whole on any bad key, absent `unset` reports false (FR-005, FR-006)
- [x] T011 Implement `ReadDocument`, `SetValues`, `UnsetValue` in `lib/config/document.go` (FR-005, FR-006)

---

## Phase 3: US1 — inspect and change one setting (P1)

**Goal**: `config`, `config show`, `config path`, `config set`, `config unset` work in all four tools.

**Independent test**: with an empty home, `jconf config` prints defaults; `jconf config set targets.dev.url=…` then `jconf config` shows the value with `# file` and keeps a handwritten unknown key.

- [x] T012 [P] [US1] Test `Entry` collection, origin labelling (`file`/`default`/`env`/`flag`), lexicographic ordering, flattening of nested tables and `[n]` array paths, in `lib/configcmd/show_test.go` (FR-001, FR-002)
- [x] T013 [US1] Test masking in `lib/configcmd/show_test.go` as well (same file as T012): adapter predicate, conservative name pattern for unknown keys, URL userinfo detection, no prefix or suffix survives (FR-003)
- [x] T014 [US1] Implement `Adapter`, `Entry` and the show/path rendering in `lib/configcmd/configcmd.go` and `lib/configcmd/show.go` (FR-001, FR-002, FR-003, FR-004)
- [x] T015 [P] [US1] Test `config set`/`unset` wiring in `lib/configcmd/write_test.go`: batch applied or refused as a whole, usage errors, secret refusal naming the key and the env hint, managed-symlink message, unparsable-file refusal (FR-005, FR-006, FR-010, FR-011)
- [x] T016 [US1] Implement the set/unset commands and error mapping in `lib/configcmd/write.go` (FR-005, FR-006, FR-010, FR-011)
- [ ] T017 [P] [US1] Add the jconf adapter (keys `default`, `targets.<name>.*`, secret predicate for `token`) in `jconf/internal/cli/config_commands.go` and register it in `jconf/internal/cli/root.go` (FR-001, FR-025)
- [ ] T018 [P] [US1] Add the jmdb adapter (keys `active`, `connections.<alias>.{url,driver,readonly}`, URL userinfo as secret) in `jmdb/internal/cli/config_commands.go` and register it in `jmdb/internal/cli/root.go` (FR-001, FR-025)
- [ ] T019 [P] [US1] Add the jmmail adapter (`default_account`, every `accounts.<name>.*` field including `keychain_service` and the `ews`/`imap` tables, `password` predicate) in `jmmail/internal/cli/config_commands.go` and register it in `jmmail/internal/cli/root.go` (FR-001, FR-025)
- [ ] T020 [P] [US1] Add the jget adapter (all `Config` fields with loader provenance, `github.*`, `code_hosts[*].*`, `confluence.instances.*`, session and `JGET_LOGIN_*` credentials as settable keys) in `jget/internal/cli/config_commands.go` and register it in `jget/internal/cli/root.go` (FR-001, FR-002, FR-025)
- [ ] T021 [US1] Add per-tool scenario tests: `config`, `config path`, `config set`, `config unset` against a temporary home, including dynamic account/alias names and a jget token set through `config set`, in `jconf/internal/cli/config_commands_test.go`, `jmdb/internal/cli/config_commands_test.go`, `jmmail/internal/cli/config_commands_test.go`, `jget/internal/cli/config_commands_test.go` (FR-001…FR-006)

---

## Phase 4: US2 — choose where the setting lives (P1)

**Goal**: `--global` and `--local` on every `config` action, conflicts refused before any write.

**Independent test**: `config set --local` inside a repository writes under `./.<tool>/` with an ignore file; `config set --global` writes under `$XDG_CONFIG_HOME` and leaves the project file alone.

- [x] T022 [P] [US2] Test scope flags end to end across the shared commands in `lib/configcmd/write_test.go`: default/global/local destinations, both-flag conflict, conflict with `--config` and with the tool config env variable, nothing written on any conflict (FR-008, FR-009)
- [x] T023 [US2] Wire the `--global` and `--local` flags into every `config` action and the conflict checks into `lib/configcmd/configcmd.go` (FR-008)
- [ ] T024 [US2] Add scope cases to each per-tool scenario test (local directory creation, ignore file, global path) in the four `*/internal/cli/config_commands_test.go` files (FR-008, FR-009)

---

## Phase 5: US3 — see where a credential comes from (P2)

**Goal**: read-only `auth status` in all four tools, naming sources in order, never a value.

**Independent test**: with the credential in the environment the environment is `selected`; with it removed the file or nothing answers; exit non-zero only for a required credential with no source.

- [x] T025 [P] [US3] Test `Status` in `lib/secret/status_test.go`: source order `rbw` → `security` → `env` → `file`, `selected`/`unavailable`/`locked`/`not applicable (untrusted config)`/`not tried`, no value retained, a failing or locked backend advancing instead of aborting, required versus optional (FR-017, FR-018, FR-019, FR-020)
- [x] T026 [US3] Implement `Credential`, `SourceStatus`, `StatusResult` and `Status` in `lib/secret/status.go` (FR-017, FR-018)
- [ ] T027 [P] [US3] Test the `configcmd` auth rendering in `lib/configcmd/auth_test.go`: block layout, stream separation (payload on stdout, diagnostics on stderr), non-zero only for a required credential with no source, exit zero when nothing is configured, untrusted config marking, no prompt when a backend is locked (FR-017, FR-018, FR-020, FR-023)
- [ ] T028 [US3] Implement the `auth status` command in `lib/configcmd/auth.go` (FR-017, FR-018, FR-023)
- [ ] T029 [US3] Supply `Credentials` in all four adapters, using the T003 table and existing names (`store.PasswordEnv`, `config.TokenEnv`, `Account.EnvPasswordName`, jget's `GITHUB_TOKEN`/`GITLAB_TOKEN`/`JGET_LOGIN_*`), in the four `*/internal/cli/config_commands.go` files; set `Required: true` only for the three cases named in `contracts/cli.md` (active jmdb connection whose URL carries no password, default jconf target token, jmmail account password) and leave every other credential false (FR-017, FR-018, FR-025)
- [ ] T030 [US3] Add `auth status` scenarios to the four `*/internal/cli/config_commands_test.go` files, asserting the value never appears in either stream (FR-018)

---

## Phase 6: US4 — set a tool up from nothing (P2)

**Goal**: one shared wizard behind `config init`; the two implicit bootstraps are removed and replaced by a diagnostic with a hint.

**Independent test**: with no config and a terminal, `config init` asks exactly the required fields and writes one file; an ordinary command with no config fails with today's diagnostic plus the `config init` hint and prompts nothing.

- [ ] T031 [P] [US4] Test `RunSetup` in `lib/config/setup_test.go`: field order, hidden input, one retry per invalid answer, default prefill, cancellation at every prompt leaves nothing behind, no terminal refuses, existing destination refused and the kept path named (FR-012, FR-013, FR-014)
- [ ] T032 [US4] Implement `SetupField`, `SetupNotice`, `SetupBuild` and `RunSetup` in `lib/config/setup.go` (FR-012, FR-013, FR-014)
- [ ] T033 [US4] Rewrite the jconf missing-config path: delete `jconf/internal/cli/prompt.go`, replace the `bootstrap(cmd, loc.Path)` call at `jconf/internal/cli/client.go:20` with the existing diagnostic plus a `jconf config init` hint, and move the URL/token/name validators and labels into the adapter's `Setup` using the T002 fixtures; update `jconf/internal/cli/prompt_test.go` and `jconf/internal/cli/bootstrap_test.go` to assert the new failure (FR-015, FR-016, FR-012)
- [ ] T034 [US4] Rewrite the jmdb missing-config path: delete `jmdb/internal/cli/bootstrap.go` and its test, replace the `bootstrap(cmd, location.Path)` call at `jmdb/internal/cli/root.go:119` with the diagnostic plus a `jmdb config init` hint, and move the URL/alias validators, driver detection and password-stripped notices into the adapter's `Setup` (FR-015, FR-012)
- [ ] T035 [US4] Add `config init` to `lib/configcmd/configcmd.go` for the tools that supply `Setup`; set `Setup` in the jconf and jmdb adapters, and add the jmmail builder (account, protocol, e-mail, endpoint, password) in `jmmail/internal/cli/config_commands.go` (FR-012, FR-013)
- [ ] T036 [US4] Confirm jget registers no `config init` (no required fields) and that a `Setup`-less adapter omits the subcommand, in `jget/internal/cli/config_commands_test.go` (FR-012)

---

## Phase 7: US5 — edit the file and keep comments (P3)

**Goal**: `config edit` opens `$VISUAL`/`$EDITOR`, then validates.

**Independent test**: a commented file survives an edit; an invalid result exits non-zero and stays on disk.

- [ ] T037 [P] [US5] Test editor resolution (`$VISUAL` before `$EDITOR`, whitespace split, no shell), the no-editor usage error, and post-edit parse validation with an injected editor seam, in `lib/configcmd/edit_test.go` (FR-016, FR-023)
- [ ] T038 [US5] Implement the `config edit` command and its exec seam in `lib/configcmd/edit.go` (FR-016)

---

## Phase 8: US6 — keyring that works on Linux too (P3)

**Goal**: `rbw` first, then macOS `security`, bounded and noninteractive; a locked vault is reported, never acted on.

**Independent test**: a configured rbw entry answers before the keychain; a locked vault is reported `locked`, the next source answers, and no command ever prompts or unlocks.

- [x] T039 [P] [US6] Test `RBW` in `lib/secret/rbw_test.go` with a swapped exec seam and golden stdout/stderr fixtures taken from the real probe: bare password line, trailing newline trimmed, empty output, missing binary, non-zero exit, timeout, stderr never surfaced, argument vector is `rbw get <service> <account>` with no `--raw`, a timeout kills the whole child process group so a `pinentry` helper cannot keep the terminal (FR-019, FR-020)
- [x] T040 [US6] Implement `RBW` with an argument vector, its own process group, a 2 s context deadline that kills the group, no stdin and a stderr-to-error mapping that keeps the client's text out of user output, in `lib/secret/rbw.go` (FR-019, FR-020)
- [x] T041 [P] [US6] Test the composite `Chain` lookup and the new precedence in `lib/secret/secret_test.go`: rbw hit, rbw miss then security hit, both miss, keyring beats the environment for a trusted config, untrusted config attaches neither. Invert the two tests that assert the old order: `TestResolvePrefersEnv` in the same file and `TestTrustedConfigPrefersTheEnvironment` in `jmmail/internal/cli/deps_test.go` (FR-019)
- [x] T042 [US6] Implement `Chain` in `lib/secret/secret.go`, change `Resolve` so the keyring wins over the environment, and apply the same 2 s deadline, process-group kill and noninteractive rule to the `security` caller (FR-019, FR-020)
- [x] T043 [US6] Switch all three call sites to `secret.Chain` — `jmmail/internal/cli/deps.go`, `jmdb/internal/store/store.go`, `jconf/internal/config/config.go` — update their test seams so no test reaches a real keyring, and correct the now-stale resolution order in the `--token` help text at `jconf/internal/cli/root.go:90` (FR-019, FR-020)
- [x] T044 [P] [US6] Test the locked/unavailable classification in `lib/secret/secret_test.go` and `lib/secret/rbw_test.go`, with golden stderr fixtures from the probe: a failed read with empty stdout triggers exactly one `rbw unlocked` probe; `agent is locked` and `agent not running` become `ErrLocked`; `unlocked` exit 0 means unavailable; `pinentry cancelled`, `Inappropriate ioctl for device` and `No such device or address` mean unavailable, never locked; no command ever runs `rbw unlock` or `rbw stop-agent`; `auth status` reports `locked` without prompting (FR-020, FR-026)
- [ ] T045 [US6] Implement the classification step in `Chain` in `lib/secret/secret.go` (probe `rbw unlocked` on a failed read, map lock/agent messages to `ErrLocked`, everything else to unavailable) and the manual-unlock hint in the adapters' diagnostics; assert no `unlock`/`stop-agent` call exists anywhere in `lib/secret` (FR-020, FR-026)

---

## Phase 9: Polish and packaging

**Purpose**: packaged configuration removal, contract documentation, full verification.

- [ ] T046 [P] Remove the `home.file` block and the `connections`/`active` options from `nix/home-manager/jmdb.nix`, keeping `sessionVariables` and the URL-secret warning (FR-024)
- [ ] T047 [P] Remove `settings.config`, its `home.file` block, the `configLooksSecret` binding and its `warnings` entry from `nix/home-manager/jmmail.nix`, keeping `sessionVariables` (FR-024)
- [ ] T048 [P] Document the eight command surfaces (`config`, `config show`, `config path`, `config set`, `config unset`, `config init`, `config edit`, `auth status`), the `rbw` source and the locked-keyring behaviour in `jmdb/README.md`, `jget/README.md`, `jmmail/README.md`, `jconf/README.md` (user-facing, Russian) and in `skills/jmdb/SKILL.md`, `skills/jget/SKILL.md`, `skills/jmmail/SKILL.md`, `skills/jconf/SKILL.md`; jget documents no `config init`, matching T036, and every tool documents the missing-config hint and that a locked keyring is never unlocked by these tools (FR-013, FR-020, FR-022, FR-023, FR-026)
- [ ] T049 [P] Assert `jget login` and `jget otp` keep their flags, prompts and behaviour (no new `auth` parent above them) in `jget/internal/cli/auth_test.go` (FR-021)
- [ ] T050 Run `make test` and `make lint`, fix every regression, and confirm changed non-CLI packages hold ≥80% coverage (FR-025)
- [ ] T051 Run `nix build .#jmdb .#jget .#jmmail .#jconf` and `<tool> version` for each binary (FR-022)
- [ ] T052 Walk `specs/tool-config-auth/quickstart.md` against a throwaway home and record the result in the PR notes (FR-001…FR-026)

---

## Dependencies

```text
T001-T003  (setup; T001 first, T002/T003 parallel)
   ↓
Phase 2: T004→T005, T006→T007, T008→T009, T010→T011
   ↓
US1 (T012-T021)  ← needs T007, T009, T011
   ↓
US2 (T022-T024)  ← needs T009 plus the US1 command surface
   ↓
US3 (T025-T030)  ← needs the US1 surface; T029 needs T003
US4 (T031-T036)  ← needs T007 for the publish path
US5 (T037-T038)  ← needs the US2 scope flags
US6 (T039-T045)  ← T042 (Resolve order) blocks the US3 precedence case in T025; T039-T041 run earlier; T045 adds only the classification and hint, never an unlock
   ↓
Phase 9: T046-T052  ← last
```

## Parallel execution examples

```text
Batch A: T002, T003                          (different files)
Batch B: T004, T008, T010                    (three test files: write_test, config_test, document_test)
Batch C: T012, T015                          (show_test, write_test)
Batch D: T017, T018, T019, T020              (four adapter files)
Batch E: T039, T041, T044                    (rbw_test, secret_test, auth_test)
Batch F: T046, T047, T048, T049              (nix + docs + jget regression test)
```

## Implementation strategy

MVP = Phase 1 + Phase 2 + US1: after that, a user can inspect and change any setting in any tool without an editor, which is the reason the feature exists. US2 (destination control) is the second half of P1 and ships in the same release, because US1 writes into a destination the user cannot yet choose. US3 and US4 follow: US4 is the one breaking change in the set — it stops `jconf` and `jmdb` from prompting on a missing config — so it lands with its rewritten tests in a single commit. US5 and US6 close the set; US6's `Resolve` change must land before the US3 precedence test is declared done. Phase 9 closes the packaging contract and runs the gates.
