# Tasks: jmdb Connection Store in TOML

**Input**: Design documents from `specs/jmdb-toml-config/`
**Prerequisites**: `plan.md`, `spec.md`, `research.md`, `data-model.md`, `contracts/`

**Tests**: required (constitution II: test-first, 80% coverage for `jmdb/internal/store`).
Every implementation task is preceded by the test task that fails without it.

**Format**: `[ID] [P?] [Story] description` — every task names the requirement it serves and
the file it touches.

---

## Phase 1: Setup

- [ ] **T001** Record the baseline: `make jmdb-test` and `make lint` pass before any change, so
  a later failure is attributable. Paths: `jmdb/Makefile`, `.golangci.yml`. Serves the VI gate;
  no requirement.

---

## Phase 2: Foundational — TOML codec (blocks every story)

**Goal**: the store is TOML-shaped, encoded and decoded with the library the sibling tools use.

- [ ] **T002** [US1] Write failing round-trip tests: save three connections (one read-only, one
  with a dot in the alias), reload, assert alias/url/driver/readonly/active survive.
  Path: `jmdb/internal/store/store_test.go`. FR-001, FR-002, FR-003, FR-004, SC-001.
- [ ] **T003** [US1] Write failing decoder tests: empty file → zero connections; comment and blank
  line tolerated; unknown key ignored; JSON body at the new path → parse error naming the path
  with the file bytes unchanged. Path: `jmdb/internal/store/store_test.go`. FR-005, FR-010,
  FR-011, FR-013.
- [ ] **T004** [US1] Change `fileName` to `config.toml`, swap the struct tags to `toml:`, decode
  with `toml.Unmarshal`, and keep the nil-map initialisation. Paths:
  `jmdb/internal/store/store.go`. FR-001, FR-003, FR-006, FR-011, FR-013.
- [ ] **T005** [US1] Encode with `toml.Marshal` in both write paths, keeping `MkdirAll 0750`,
  `0600`, and the atomic `libconfig.WriteNew` call. Paths: `jmdb/internal/store/store.go`,
  `jmdb/internal/store/write.go`. FR-002, FR-012.
- [ ] **T006** [P] [US1] Convert every test fixture that seeds or asserts a store from a JSON body
  to a TOML body; keep every assertion. Paths: `jmdb/internal/cli/bootstrap_test.go`,
  `jmdb/internal/cli/complete_test.go`, `jmdb/internal/cli/cli_test.go`,
  `jmdb/internal/cli/meta_test.go`, `jmdb/internal/cli/readonly_test.go`,
  `jmdb/internal/cli/readonly_contract_test.go`, `jmdb/internal/cli/write_test.go`. SC-002.
- [ ] **T007** [P] [US1] Update the `--config` help text to name `config.toml`. Path:
  `jmdb/internal/cli/root.go:68`. FR-006.

**Checkpoint**: `make jmdb-test` green; US1 deliverable (read and hand-edit TOML) works.

---

## Phase 3: User Story 2 — old store refused loudly (P2)

**Goal**: a `connections.json` anywhere on the search order blocks with one actionable line.

- [ ] **T008** Write failing probe tests: old file only in the project directory; only in the
  legacy home directory; both names present (new wins, no refusal); old path passed explicitly;
  refusal writes nothing. Path: `jmdb/internal/store/legacy_test.go`. FR-009, FR-021.
- [ ] **T009** Add `legacyFile`, `ErrLegacyStore` and the probe; raise it from `Locate()`, and
  switch `load()` from `Path()` to `Locate()` so the error cannot be swallowed. Paths:
  `jmdb/internal/store/store.go`. FR-009, FR-021.
- [ ] **T010** Write the failing CLI test: one stderr line `error:no_conn|…`, exit 3, empty
  stdout, old file byte-identical; `jmdb version` still exits 0 with the old file present.
  Path: `jmdb/internal/cli/legacy_test.go`. FR-009, FR-014.
- [ ] **T011** Map `errors.Is(err, store.ErrLegacyStore)` to `dberr.Config` in `classify()`.
  Path: `jmdb/internal/cli/root.go:86-92`. FR-014, FR-020.
- [ ] **T012** Confirm the refusal message names the old path, `jmdb connect`, `--as`, the
  read-only case and the deletion step, and contains no URL or password. Paths:
  `jmdb/internal/store/store.go`, `jmdb/internal/store/legacy_test.go`. FR-020.

**Checkpoint**: US2 deliverable tested; no silent "no connections".

---

## Phase 4: User Story 3 — one format across the toolchain (P3)

- [ ] **T013** Generate the declarative store with `pkgs.formats.toml`, install it as
  `home.file.".jmdb/config.toml".source`, keep the `active` assertion and the secret-URL
  warning, and update the option description. Path: `nix/home-manager/jmdb.nix`. FR-016.
- [ ] **T014** Update the skill: search order with the new name, the comment/normalisation limit,
  the read-only key, and the conversion steps. Path: `skills/jmdb/SKILL.md`. FR-015, FR-020.
- [ ] **T015** [P] Update the README path and format lines. Path: `jmdb/README.md:31-32`. FR-015.
- [ ] **T016** [P] Update the tool/env table row. Path: `llms.txt:86`. FR-015.
- [ ] **T017** [P] Update the wiki pages that name the store or quote its read-only key. Paths:
  `wiki/jmdb/pages/lint-gate.md`, `wiki/jmdb/pages/nix-toolchain.md`,
  `wiki/jmdb/pages/read-only-guard.md`, `wiki/jmmail/pages/lint-gate.md`. FR-015.

**Checkpoint**: SC-004 — no stale name outside historical specs.

---

## Phase 5: Verification

- [ ] **T018** Run S1–S7 of the quickstart in a throwaway HOME and record the outcome of each.
  Path: `specs/jmdb-toml-config/quickstart.md`. Serves FR-001…FR-014; SC-005.
- [ ] **T019** Run S8: `nix build .#jmdb && ./result/bin/jmdb version`; evaluate the Home Manager
  module in a scratch profile and load the generated file. Paths: `nix/home-manager/jmdb.nix`,
  `nix/package.nix`. FR-016, FR-017.
- [ ] **T020** Quality gates: `make jmdb-test`, `make lint`. Paths: `jmdb/Makefile`,
  `.golangci.yml`. Constitution VI.
- [ ] **T021** Sweep: `rg -n 'connections\.json' skills/ jmdb/README.md llms.txt wiki/ nix/`
  returns nothing. Serves SC-004.

---

## Dependency order

```text
T001 -> T002/T003 -> T004/T005 -> T006/T007 -> (US1 done)
                                  T004/T005 -> T008 -> T009 -> T010 -> T011 -> T012 -> (US2 done)
(T004/T005) -> T013 -> T018 -> T019
(T004/T005) -> T014..T017 (parallel) -> T021
all -> T020
```

Parallel-safe pairs: T006 and T007; T015, T016, T017.

## Requirement coverage

| Requirement | Tasks |
| --- | --- |
| FR-001, FR-003 | T002, T004 |
| FR-002, FR-012 | T002, T005 |
| FR-004 | T002 |
| FR-005, FR-010, FR-011, FR-013 | T003 |
| FR-006 | T004, T007 |
| FR-007, FR-008 | unchanged behaviour, guarded by T006 |
| FR-009, FR-021 | T008, T009 |
| FR-014 | T010, T011 |
| FR-015 | T014, T015, T016, T017 |
| FR-016, FR-017 | T013, T019 |
| FR-020 | T012, T014 |
| SC-001 | T002 |
| SC-002 | T006, T020 |
| SC-003 | T008, T018 |
| SC-004 | T017, T021 |
| SC-005 | T018 |
