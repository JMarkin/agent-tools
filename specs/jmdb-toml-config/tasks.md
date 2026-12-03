# Tasks: jmdb Connection Store in TOML

**Input**: Design documents from `specs/jmdb-toml-config/`
**Prerequisites**: `plan.md`, `spec.md`, `research.md`, `data-model.md`, `contracts/`

**Tests**: required (constitution II: test-first, 80% coverage for `jmdb/internal/store`).
Every implementation task is preceded by the test task that fails without it; a test task is
only useful if it is red before its implementation lands.

**Format**: `[ID] [P?] [Story] description` — every task names the requirement it serves and
the file it touches.

---

## Phase 1: Setup

- [ ] **T001** Record the baseline: `make jmdb-test` and `make lint` pass before any change, so
  a later failure is attributable. Paths: `jmdb/Makefile`, `.golangci.yml`. Serves the VI gate;
  no requirement.

---

## Phase 2: Foundational — TOML codec (blocks every story)

**Goal**: the store is TOML-shaped, both encoded and decoded with the library the sibling tools
use, and the project store's ignore entry follows the rename.

- [ ] **T002** [US1] Write the red codec test: after `Save`, the bytes on disk decode with
  `toml.Unmarshal` into the store structs and contain `[connections.` — asserting that
  `encoding/json` on the same bytes fails. A round-trip assertion alone is green against today's
  JSON store and is not sufficient. Path: `jmdb/internal/store/store_test.go`. FR-001, FR-002,
  FR-003, FR-004, SC-001.
- [ ] **T003** [US1] Write failing decoder tests: empty file → zero connections; comment and blank
  line tolerated; unknown key ignored; JSON body at the new path → parse error naming the path
  with the file bytes unchanged. Path: `jmdb/internal/store/store_test.go`. FR-005, FR-010,
  FR-011, FR-013.
- [ ] **T004** [US1] Change `fileName` to `config.toml`, swap the struct tags to `toml:`, decode
  with `toml.Unmarshal`, keep the nil-map initialisation, and update the package comment that
  names the old file. Path: `jmdb/internal/store/store.go`. FR-001, FR-003, FR-006, FR-011, FR-013.
- [ ] **T005** [US1] Encode with `toml.Marshal` in both write paths, keeping `MkdirAll 0750`,
  `0600`, and the existing writer calls unchanged (incremental save stays a plain `os.WriteFile`,
  bootstrap stays `libconfig.WriteNew`). Paths: `jmdb/internal/store/store.go`,
  `jmdb/internal/store/write.go`. FR-002, FR-012.
- [ ] **T006** [US1] Migrate every fixture that seeds, asserts or greps a store to the new name and
  format, keeping every assertion: `jmdb/internal/store/store_test.go` (~13 seeded JSON bodies at
  lines 83/104/218/246/263/296/332 and the exact-bytes assertion at 143-160),
  `jmdb/internal/cli/bootstrap_test.go`, `jmdb/internal/cli/complete_test.go`,
  `jmdb/internal/cli/cli_test.go`, `jmdb/internal/cli/find_test.go:226`,
  `jmdb/internal/cli/meta_test.go`, `jmdb/internal/cli/readonly_test.go`,
  `jmdb/internal/cli/readonly_contract_test.go`, `jmdb/internal/cli/write_test.go`. SC-002.
- [ ] **T007** [P] [US1] Update the `--config` help text to name `config.toml`. Path:
  `jmdb/internal/cli/root.go:68`. FR-006.
- [ ] **T008** [US1] Write the failing ignore-entry test: a project store written into a directory
  whose `.gitignore` still lists only `connections.json*` gains a `config.toml*` line, and no
  duplicate line is added on a second write. Path: `jmdb/internal/store/store_test.go`. FR-020.
- [ ] **T009** [US1] Make the project write ensure the ignore entry: reuse
  `libconfig.EnsureIgnoreFile` when the file is absent and append the missing glob when it exists.
  Path: `jmdb/internal/store/store.go`. FR-020.

**Checkpoint**: `make jmdb-test` green; US1 deliverable (read and hand-edit TOML, ignored in a
project) works.

---

## Phase 3: User Story 2 — old store refused loudly (P2)

**Goal**: a `connections.json` on the search order blocks with one actionable line, while an
explicit path with any other name keeps working.

- [ ] **T010** Write failing probe tests: old file only in the project directory; only in the
  legacy home directory; old and new both present at any precedence (new wins, no refusal);
  `--config <existing>.toml` accepted; `--config connections.json` refused; explicit missing path
  still `no config at`; refusal writes nothing. Path: `jmdb/internal/store/legacy_test.go`.
  FR-009, FR-019, FR-021.
- [ ] **T011** Add `legacyFile`, `ErrLegacyStore` and the probe with the two disjoint rules
  (explicit path never probed; discovery probed only when the new-name location is missing), raise
  it from `Locate()`, and switch `load()` from `Path()` to `Locate()` so the error cannot be
  swallowed. Paths: `jmdb/internal/store/store.go`. FR-009, FR-019, FR-021.
- [ ] **T012** Write the failing CLI test: one stderr line `error:no_conn|…`, exit 3, empty
  stdout, old file byte-identical; `jmdb version` still exits 0 with the old file present.
  Path: `jmdb/internal/cli/legacy_test.go`. FR-009, FR-014.
- [ ] **T013** Map `errors.Is(err, store.ErrLegacyStore)` to `dberr.Config` in `classify()`.
  Path: `jmdb/internal/cli/root.go:86-92`. FR-014.
- [ ] **T014** Confirm the refusal message names the old path, the move-aside step first, then
  `jmdb connect` with `--as`, the `--readonly` case, and the deletion last, and contains no URL or
  password. Paths: `jmdb/internal/store/store.go`, `jmdb/internal/store/legacy_test.go`. FR-018.

**Checkpoint**: US2 deliverable tested; no silent "no connections", no false refusal on an
  explicit path.

**Checkpoint**: US2 deliverable tested; no silent "no connections", no false refusal.

---

## Phase 4: User Story 3 — one format across the toolchain (P3)

- [ ] **T015** Generate the declarative store with `pkgs.formats.toml`, adding `active` through
  `lib.optionalAttrs (cfg.active != null)` (TOML has no null), install it as
  `home.file.".jmdb/config.toml".source`, keep the `active` assertion and the secret-URL warning,
  and update the option description. Path: `nix/home-manager/jmdb.nix`. FR-016.
- [ ] **T016** Update the skill: search order with the new name, the comment/normalisation limit,
  the read-only key, and the conversion steps in the order FR-018 requires. Path:
  `skills/jmdb/SKILL.md`. FR-015, FR-018.
- [ ] **T017** [P] Update the README path and format lines, including the conversion steps. Path:
  `jmdb/README.md:31-32`. FR-015, FR-018.
- [ ] **T018** [P] Update the tool/env table row. Path: `llms.txt:86`. FR-015.
- [ ] **T019** [P] Update the wiki pages that name the store or quote its read-only key. Paths:
  `wiki/jmdb/pages/lint-gate.md`, `wiki/jmdb/pages/nix-toolchain.md`,
  `wiki/jmdb/pages/read-only-guard.md`, `wiki/jmmail/pages/lint-gate.md`. FR-015.

**Checkpoint**: SC-004 — no stale name outside historical specs.

---

## Phase 5: Verification

- [ ] **T020** Run S1–S7 **plus S6b** of the quickstart in a throwaway HOME and record the
  outcome of each. Path: `specs/jmdb-toml-config/quickstart.md`. Serves FR-001…FR-006,
  FR-009…FR-012, FR-018, FR-020; SC-005 and, through S4/S5, SC-003.
- [ ] **T021** Run S8: `nix build .#jmdb && ./result/bin/jmdb version`; evaluate the Home Manager
  module in a scratch profile and load the generated file. Paths: `nix/home-manager/jmdb.nix`,
  `nix/package.nix`. FR-016, FR-017.
- [ ] **T022** Quality gates: `make jmdb-test`, `make lint`, and
  `go test ./jmdb/internal/store -cover` reporting ≥80%. Paths: `jmdb/Makefile`, `.golangci.yml`.
  Constitution II, VI.
- [ ] **T023** Sweep `rg -n 'connections\.json' jmdb/ skills/ llms.txt wiki/ nix/` and confirm
  every hit is one of: the sentinel constant and legacy tests in `jmdb/internal/store`, or the
  conversion steps in the skill/README. Any hit presenting the old file as the live store fails
  the task. Serves SC-004.

---

## Dependency order

```text
T001 -> T002/T003 -> T004/T005 -> T006/T007 -> T008 -> T009 -> (US1 done)
                     T004/T005 -> T010 -> T011 -> T012 -> T013 -> T014 -> (US2 done)
(T004/T005) -> T015 -> T020 -> T021
(T004/T005) -> T016..T019 (parallel) -> T023
all -> T022
```

Parallel-safe: T006 with T007; T017, T018, T019 together.

## Requirement coverage

| Requirement | Tasks |
| --- | --- |
| FR-001, FR-003 | T002, T004 |
| FR-002, FR-012 | T002, T005 |
| FR-004 | T002 |
| FR-005, FR-010, FR-011, FR-013 | T003 |
| FR-006 | T004, T007 |
| FR-007, FR-008 | unchanged behaviour, guarded by `store_test.go` path-resolution tests kept in T006 |
| FR-009, FR-019 | T010, T011 |
| FR-014 | T012, T013 |
| FR-015 | T016, T017, T018, T019 |
| FR-016, FR-017 | T015, T021 |
| FR-018 | T014, T016, T017 |
| FR-020 | T008, T009, T020 |
| FR-021 | T010, T011 |
| SC-001 | T002 |
| SC-002 | T006, T022 |
| SC-003 | T010, T020 |
| SC-004 | T019, T023 |
| SC-005 | T020 |
