# Implementation Plan: shared `config` and `auth status` commands

**Branch**: `master` (no branch created; spec-kit git hook not installed) | **Date**: 2026-02-14 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/tool-config-auth/spec.md`

## Summary

Four agent-facing CLIs (`jmdb`, `jget`, `jmmail`, `jconf`) get the same two commands: `config` (show / path / set / unset / init / edit) and read-only `auth status`. Shared machinery goes into `lib/config` (scope selection, TOML document operations, atomic replace, one setup runner), `lib/configcmd` (the Cobra surface), and `lib/secret` (an `rbw` keyring backend and source reporting). Each tool keeps its own key space, defaults, secret predicates and required setup fields in one adapter file. The two existing interactive bootstraps collapse into the shared runner, and the home-manager modules stop generating config files.

Technical approach and rejected alternatives: [research.md](research.md). Entities: [data-model.md](data-model.md). CLI contract: [contracts/cli.md](contracts/cli.md). Library API: [contracts/library-api.md](contracts/library-api.md).

## Technical Context

**Language/Version**: Go, module `git.jmarkin.ru/jmarkin/agent-tools`, `go 1.26.10`

**Primary Dependencies**: `github.com/spf13/cobra v1.10.2`, `github.com/pelletier/go-toml/v2 v2.4.3`, `golang.org/x/term`; external binaries `rbw` (keyring, optional) and `security` (macOS keychain, optional); `git` for the ignore check (optional, fail-closed)

**Storage**: TOML files on disk — `<XDG or home>/<tool>/<file>`, `./<tool.Project>/<file>`, or an explicit path. No database changes.

**Testing**: `go test ./...` via `make test` (unit only, no network, no real keyring, no real editor, no controlling terminal); per-tool CLI scenario tests; `make lint`; `nix build .#jmdb .#jget .#jmmail .#jconf`

**Target Platform**: Linux and macOS; four CLI binaries installed through Nix

**Project Type**: Go monorepo of CLIs with a shared library layer

**Performance Goals**: no new latency budget; `auth status` must answer within a few seconds even when the keyring is locked (2 s bound per external backend)

**Constraints**: payload on stdout only, diagnostics on stderr; no new exit codes; complexity limits `gocognit 15`, `gocyclo 10`, `funlen 100`; unit tests offline

**Scale/Scope**: 4 tools, ~6 new files under `lib/`, 1 adapter file per tool, 2 bootstrap files deleted, 2 Nix modules trimmed

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Verdict | Note |
|---|---|---|
| I. The agent contract is the interface | Pass | FR-001…FR-026 change the contract deliberately and arrive as this spec, which the principle requires. Prompts are limited to `config init` and `config edit`; credential resolution never prompts, because the probe proved that driving a keyring unlock from a child process breaks the terminal (research R-06). |
| II. Test-first | Pass | Every task below lands tests with the code; suites stay offline. |
| III. One module, one library boundary | Pass | New code sits in `lib/`; tools import it. Each tool keeps its own key space, so nothing tool-specific enters `lib/`. |
| IV. Security | Pass with a required fix | `SecretAllowed` currently fails open when git is unknown; the plan closes that hole before any new write path exists. Values never reach output; every error passes the existing scrubbing. |
| V. Commit convention | Pass | One commit per task, `--no-verify`, no pushes. |
| VI. Quality gates | Pass | `make lint`, `make test`, Nix builds in the task list; changed non-CLI packages hold ≥80% coverage. |

**Complexity Tracking**: none. No new dependency, no new package beyond `lib/configcmd`, and the largest new function (the merge) stays well inside the limits because it is split into parse / apply / publish.

## Project Structure

### Documentation (this feature)

```text
specs/tool-config-auth/
├── plan.md              # this file
├── research.md          # Phase 0
├── data-model.md        # Phase 1
├── quickstart.md        # Phase 1
├── contracts/
│   ├── cli.md
│   └── library-api.md
└── tasks.md             # Phase 2 (/speckit.tasks)
```

### Source Code (repository root)

```text
lib/
├── config/
│   ├── config.go        # + Scope, LocateScope
│   ├── write.go         # + WriteAtomic, fail-closed SecretAllowed
│   ├── document.go      # NEW: ReadDocument, SetValues, UnsetValue
│   ├── document_test.go # NEW
│   ├── setup.go         # NEW: SetupField, SetupNotice, SetupBuild, RunSetup (config init only)
│   └── setup_test.go    # NEW
├── configcmd/           # NEW package
│   ├── configcmd.go     # Adapter, Entry, Add
│   ├── show.go          # show / path formatting, masking
│   ├── write.go         # set / unset command wiring
│   ├── edit.go          # editor resolution and validation
│   ├── auth.go          # auth status rendering
│   └── *_test.go
└── secret/
    ├── secret.go        # + Chain; Resolve gains keyring-before-env order (FR-019)
    ├── rbw.go           # NEW: RBW, bounded exec seam
    ├── status.go        # NEW: Credential, SourceStatus, StatusResult, Status
    └── *_test.go

jmdb/internal/cli/config_commands.go      # NEW adapter (store keys, alias, password env)
jmdb/internal/cli/root.go                 # register the commands; missing-config hint replaces the bootstrap call at :119
jmdb/internal/cli/bootstrap.go            # DELETED
jmdb/internal/cli/bootstrap_test.go       # DELETED (coverage moves to shared + scenario test)
jconf/internal/cli/config_commands.go     # NEW adapter (targets, TokenEnv)
jconf/internal/cli/root.go                # register the commands
jconf/internal/cli/client.go              # missing-config hint replaces the bootstrap call at :20
jconf/internal/cli/prompt.go              # DELETED (interactive part moves to RunSetup)
jconf/internal/cli/prompt_test.go         # rewritten against the shared runner
jconf/internal/cli/bootstrap_test.go      # rewritten against the shared runner (it tests bootstrap)
jconf/internal/config/config.go           # keychain lookup becomes secret.Chain (:31, :208)
jmmail/internal/cli/config_commands.go    # NEW adapter (accounts, EWS/IMAP)
jmmail/internal/cli/deps.go               # lookup becomes secret.Chain
jget/internal/cli/config_commands.go      # NEW adapter (all settings, layered origins)
jmdb/internal/store/store.go              # lookup becomes secret.Chain

nix/home-manager/jmdb.nix, nix/home-manager/jmmail.nix   # home.file blocks removed
```

**Structure Decision**: the existing single-module layout is kept. `lib/config` grows the file/document concerns it already owns (locate + write); `lib/configcmd` is the one new package and holds no schema; each tool contributes exactly one adapter file plus the deletion of its own bootstrap copy. `jget` has no required fields, so it registers no `config init`.

## Phase 0: Research outcomes

See [research.md](research.md). The decisions that shaped the plan: no reflection for keys (R-02), document-space merge for writes (R-03), fail-closed git check (R-04), scope around `Locate` rather than a second search order (R-05), composite `Chain` lookup with a keyring-first `Resolve` so the reported order is the real order (R-06), conservative masking of unknown keys (R-08), and one setup runner built from fields + a builder (R-09).

## Phase 1: Design outcomes

[data-model.md](data-model.md) fixes the entities and the seven-step write transition. [contracts/cli.md](contracts/cli.md) fixes the exact stdout/stderr split and the failure classes; [contracts/library-api.md](contracts/library-api.md) fixes the Go surface so the tasks can name files.

## Landing order

1. `lib/config`: fail-closed git state, `WriteAtomic`, `Scope`/`LocateScope` — the write foundation, testable alone.
2. `lib/config/document.go`: read / set / unset over `map[string]any`.
3. `lib/secret`: `RBW`, `Chain` with locked/unavailable classification, `Status`, and the `Resolve` precedence change (keyring before environment, spec FR-019) with all three call sites — `jmmail/internal/cli/deps.go`, `jmdb/internal/store/store.go`, `jconf/internal/config/config.go` — switched in the same step, plus a test that keeps a real keyring out of the suite.
4. `lib/config/setup.go` + the `config init` wizard wiring; remove both implicit bootstraps and give the two call sites the `config init` hint, pinned by rewritten tests.
5. The four adapters, mapping every setting and every credential.
6. Nix module trim, then `make test`, `make lint`, `nix build`.

Changing credential precedence before the trust gates are updated could send a secret to an untrusted endpoint; removing the Nix files before writable commands exist would strand configuration. Both are ordered after their prerequisites above.

## Decisions settled with the owner (gate answers)

1. **No implicit setup**: the previous jconf/jmdb prompt on a missing config is removed; `config init` is the only setup path, and an ordinary command fails with its existing diagnostic plus the `config init` hint (spec FR-015). No constitution amendment is needed.
2. **jget credentials are optional**: every jget token, session and login credential is settable through `config set` (and through `config init` where the tool has required fields), but `auth status` never fails on a missing one. Task T003 records the inventory.
3. **Unknown TOML keys are masked** when their name matches the conservative pattern (`password|token|secret|passwd|pwd|api_key|credential|auth`) or their value carries URL userinfo.
4. **Keyring unlocking is out of scope**, measured rather than chosen: driving `rbw unlock` from a child process prompts through a detached agent, rejects a correct password and leaves the terminal without echo (research R-06). The tools detect `locked`, report it and fall back to the environment or the file; the hint says to unlock in the user's own terminal.

## Post-design constitution re-check

Principle I passes without an amendment, because the only interactive commands are explicit ones. Principle IV's fail-open hole in `SecretAllowed` is closed in landing step 1, before any new write path exists. Everything else passes.
