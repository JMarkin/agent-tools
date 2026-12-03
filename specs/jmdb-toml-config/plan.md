# Implementation Plan: jmdb Connection Store in TOML

**Branch**: `feat/jmdb-toml-config` (intended name; the working tree still sits on `master` — no branch was created, see Gate notes) | **Date**: 2026-12-03 | **Spec**: `specs/jmdb-toml-config/spec.md`

**Input**: Feature specification from `specs/jmdb-toml-config/spec.md`

## Summary

`jmdb` reads and writes its saved connections as TOML in `config.toml` at every location it
already searches, using the TOML library the sibling tools already link. A store left in the
old `connections.json` is never read: every command that touches the store refuses with
`error:no_conn|…` (exit 3) naming the old file and the one-step conversion, and writes
nothing. The Home Manager module, the jmdb skill, `jmdb/README.md`, `llms.txt` and the wiki
learn the new name and format in the same change.

## Technical Context

**Language/Version**: Go 1.25 (module `git.jmarkin.ru/jmarkin/agent-tools`)

**Primary Dependencies**: `github.com/pelletier/go-toml/v2 v2.4.3` (already direct, `go.mod:22`);
`lib/config` for path resolution and secret variables — unchanged

**Storage**: one TOML file per user, `config.toml`, at `./.jmdb/`, `$XDG_CONFIG_HOME/jmdb/`,
`~/.config/jmdb/` or the legacy `~/.jmdb/`, or an explicit path

**Testing**: `make jmdb-test` (`go test ./jmdb/...`); no live service needed — every test
uses a temp directory

**Target Platform**: Linux and macOS, single static binary (`CGO_ENABLED=0`)

**Project Type**: CLI inside a Go monorepo

**Performance Goals**: unchanged; one small file read per command, no network

**Constraints**: keep exit codes, envelope types, stdout payloads, flag names, environment
variable names and the store search order identical; the file stays `0600` in a `0750`
directory, and neither write path's atomicity changes (bootstrap atomic, incremental save plain)

**Scale/Scope**: 3 production files (`jmdb/internal/store/store.go`, `jmdb/internal/store/write.go`,
`jmdb/internal/cli/root.go`), 2 new test files, 7 existing test files with fixtures, 1 Nix module,
6 documents. Roughly 150 lines of production code changed or added.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Gate | Status |
| --- | --- | --- |
| I. Agent contract is the interface | A store path/format change needs a spec; exit codes, envelopes, flags and env vars stay | PASS — this spec is the vehicle; FR-007/FR-014 pin the rest; the refusal reuses `error:no_conn` so the envelope is untouched |
| II. Test-first | Tests before implementation, red-green-refactor, 80% coverage for changed packages, no live service | PASS — tasks put failing tests first per slice; `jmdb/internal/store` carries the coverage; nothing dials a database |
| III. One module, one library boundary | `lib/` only for byte-identical shared logic; tools never import another tool's `internal/` | PASS — the legacy probe stays in `jmdb/internal/store` (only jmdb has an old name); `lib/config` keeps its current `Tool` shape |
| IV. Security | Secrets only from env, owner-only file, keychain; no secrets in the Nix store; every message scrubbed | PASS — password sources unchanged; the module's secret-URL warning stays; the refusal names a path, never a URL or password |
| V. Commit convention | `feat/<n>-<desc>` or descriptive subject, English code/specs, a commit per task | PASS — one commit per numbered step in tasks.md |
| VI. Quality gates | `make lint`, `make test`, `nix build .#jmdb` + `jmdb version` | PASS — final tasks run all three |

No violations, so the Complexity Tracking table stays empty.

**Re-check after Phase 1 design**: unchanged. The design adds one exported sentinel and one
constant to `jmdb/internal/store`, changes no exported CLI surface, and touches no `lib/`
code.

## Project Structure

### Documentation (this feature)

```text
specs/jmdb-toml-config/
├── plan.md              # this file
├── research.md          # Phase 0: decisions and rejected alternatives
├── data-model.md        # Phase 1: store entities and validation rules
├── quickstart.md        # Phase 1: runnable validation scenarios
├── contracts/
│   ├── config-schema.md # the TOML document an operator or the module writes
│   └── error-envelope.md# the refusal line, exit code, and what must not change
├── checklists/requirements.md
├── spec.md
└── tasks.md             # Phase 2 output
```

### Source Code (repository root)

```text
jmdb/
├── internal/store/
├── store.go            # fileName, struct tags, load/write via TOML, legacy probe, ErrLegacyStore,
│                       # git-ignore entry for a project store
│   ├── store_test.go       # fixtures become TOML
│   ├── legacy_test.go      # NEW: probe precedence, refusal, both-present, explicit old path
│   └── write.go            # CreateNew marshals TOML
├── internal/cli/
│   ├── root.go             # --config help text, classify() maps ErrLegacyStore to dberr.Config
│   ├── legacy_test.go      # NEW: envelope text and exit code through ExecuteArgs
│   └── *_test.go           # seeded stores become TOML bodies
nix/home-manager/jmdb.nix   # pkgs.formats.toml, ~/.jmdb/config.toml
skills/jmdb/SKILL.md        # search order, conversion step, comment limit
jmdb/README.md              # path and format
llms.txt                    # tool/env table row
wiki/jmdb/pages/{lint-gate,nix-toolchain,read-only-guard}.md
wiki/jmmail/pages/lint-gate.md
```

**Structure Decision**: single Go module, change confined to `jmdb/internal/{store,cli}` plus
documents. `lib/` and the other tools are untouched: the store format is jmdb's own.

## Phase outcomes

- **Phase 0 (research)** — `research.md`: codec, document shape, file name, legacy probe
  placement, error classification, migration story, Nix generator, and the comment limit, each
  with the rejected alternatives and the experiment that settled it.
- **Phase 1 (design)** — `data-model.md` (entities, validation, state), `contracts/`
  (TOML schema, error envelope), `quickstart.md` (runnable checks, including the upgrade path).

## Risks

- **Silent fallback to "no connections"** if the refusal is only wired into `Locate()`: `Path()`
  swallows `Locate` errors by design, so `load()` must call `Locate()`. Covered by a dedicated
  test that an old file plus no new file fails, and by the CLI envelope test.
- **Over-eager refusal on an explicit path**: reusing `libconfig.Locate` for the probe would
  refuse every `--config mine.toml`, because that call reports any existing file as found. The
  probe therefore skips explicit paths entirely, and a test pins `--config <existing>.toml` as
  accepted and `--config connections.json` as refused.
- **Stale ignore entry**: a converted project keeps `connections.json*` in `.jmdb/.gitignore`, so
  the new store would not be ignored and a URL password saved by `jmdb connect` could be
  committed. FR-020 adds the entry on the next write; `quickstart.md` S6b checks it.
- **Old file beside a working new store is ignored** (FR-019): refuses only when no new-format
  store resolves. Accepted: the operator already has a working store; blocking them would punish a
  harmless leftover.
- **Unparseable store keeps exit 12** (`sql_error`): classifying it as `no_conn`/3 would change
  an exit code, which FR-014 forbids. Documented in `contracts/error-envelope.md`, not fixed here.
- **Home Manager users** get a new path; the module must be updated in the same release, or a
  declarative setup writes a file the binary refuses.
- **Comment loss** on the first write after hand-editing: accepted, documented (research D8).
- **Diff noise** on the first save after conversion: map keys are sorted and strings are
  single-quoted (research D9), so it is a one-time reorder, not repeated churn.
