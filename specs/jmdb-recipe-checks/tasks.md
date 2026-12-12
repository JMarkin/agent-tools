# Tasks: jmdb SQL Recipes

**Feature**: `specs/jmdb-recipe-checks` | **Branch**: `feat/jmdb-recipe-checks` | **Date**: 2025-12-04

**Input**: [spec.md](./spec.md), [plan.md](./plan.md), [research.md](./research.md), [data-model.md](./data-model.md), [contracts/](./contracts/)

Format: `- [ ] [TaskID] [P?] [Story?] Description with file path and requirement IDs`.

Order follows the constitution's test-first gate: every test task precedes the implementation it exercises, and no test touches a live server unless it skips on an empty `JMDB_TEST_*` variable. `[P]` marks tasks safe to run concurrently (different files).

## Phase 1 — Setup

- [x] T001 [P] Write the failing `UserDir` cases in `lib/config/config_test.go`: `$XDG_CONFIG_HOME` set, unset with `HOME`, both unset (error, no panic) — FR-004
- [x] T002 Implement `UserDir(t Tool) (string, error)` in `lib/config/config.go`, reusing the private `xdgPath`/`homePath` helpers — FR-004, research R10
- [x] T003 [P] Create `jmdb/internal/cli/recipes/NOTICE` with the upstream `dataegret/pg-utils` URL, pinned commit `dc2abfeba584a294940875b0ec2d55e1567d629a`, and its MIT text — FR-003, research R9
- [x] T004 Add `postInstallExtra` to the jmdb entry of `flake.nix` installing `jmdb/internal/cli/recipes/NOTICE` to `$out/share/jmdb/recipes/NOTICE`, and check it with `nix build .#jmdb && ls result/share/jmdb/recipes/NOTICE` — FR-003

## Phase 2 — Foundational (loader and body guard)

- [x] T005 [P] Write the failing body-guard cases in `jmdb/internal/cli/recipe_guard_test.go`: multi-statement, `SELECT … INTO new_table`, `WITH d AS (DELETE … RETURNING …) SELECT …`, `WITH … INSERT`, semicolon inside a string literal and inside a dollar-quoted body, `FOR UPDATE`, quoted identifier named `merge`, `COPY`, psql meta-command, bind placeholder `$1`, psql variable `:name`, a `::` cast that must stay legal, empty body, comment-only body — FR-006, FR-016
- [x] T006 [P] Write the failing header cases in `jmdb/internal/cli/recipe_catalog_test.go`: missing required key, unknown key, duplicate key, name≠stem, `min_version`/`requires` without `engines: postgres`, bad `cost`, CRLF, tabs around `:` — FR-002, FR-005
- [x] T007 Implement `checkBody`, `firstStatementWord`, `mutationKeyword` in `jmdb/internal/cli/recipe_guard.go`: skip leading comments, allow `SELECT|WITH|TABLE|VALUES`, refuse mutation keywords **at any depth** outside strings, dollar-quoted bodies, quoted identifiers and comments, refuse a second statement, refuse psql meta-commands, refuse `$<digit>` placeholders and `:<letter>` variables outside a `::` cast — FR-006, FR-016
- [x] T008 Implement `recipe`/`origin`/`problem`/`catalog` types plus `parseHeader`, `parseRecipe`, `loadFS`, `loadDir`, `embeddedCatalog` and `//go:embed recipes` (the directory, so the package compiles while `recipes/` holds only `NOTICE`; non-`.sql` files are skipped) in `jmdb/internal/cli/recipe_catalog.go`, with `origin` ordered by precedence and problems aggregated per file — FR-002, FR-004, FR-005, FR-010

## Phase 3 — User Story 1: run a shipped PostgreSQL check (P1)

**Goal**: a named shipped recipe executes against the active PostgreSQL connection and prints rows, with pre-flight refusals for engine, version and extension.

**Independent test**: `jmdb recipe run` each shipped recipe on the seeded PostgreSQL server returns rows or an empty result with exit 0; the same recipe on SQLite exits 2 without opening a connection.

- [x] T009 [US1] Write the failing catalog self-test in `jmdb/internal/cli/recipe_catalog_test.go` before the recipe files exist: the embedded catalog contains exactly the 17 names from research.md R8 (including `pg_config_drift`), each parses, `name` equals its stem, engines are declared, the body passes `checkBody` and is one statement, every `AS <alias>` is lowercase snake_case, and shipped recipes carry `source` — FR-001, FR-014, FR-015
- [x] T010 [P] [US1] Make T009 pass for the structural batch in `jmdb/internal/cli/recipes/`: `pg_strange_fk.sql`, `pg_config_drift.sql`, `pg_redundant_indexes.sql`, `pg_indexes_with_nulls.sql`, `pg_low_used_indexes.sql`, `pg_seq_scans.sql`, `pg_write_activity.sql`, `pg_partial_index_candidates.sql` — ≤4 columns, `ORDER BY`, bounded rows, full header with `source` — FR-001, FR-013, FR-015
- [x] T011 [P] [US1] Make T009 pass for the heavy and replication batch: `pg_index_bloat.sql`, `pg_table_bloat.sql` (`requires: pgstattuple`, `cost: heavy`, the upstream `\prompt` threshold becomes a literal), `pg_blocking.sql`, `pg_replication.sql` (`pg_current_wal_lsn`, not the removed `pg_current_xlog_location`) — FR-001, FR-013, FR-015
- [x] T012 [P] [US1] Make T009 pass for the activity and performance batch: `pg_long_activity.sql`, `pg_index_progress.sql` (`min_version: 120000`), `pg_vacuum_progress.sql` (`min_version: 90600`), `pg_statements.sql` (`requires: pg_stat_statements`, `LIMIT 20`), `pg_top_tables.sql` — FR-001, FR-013, FR-015
- [x] T013 [US1] Write the failing harness cases in `jmdb/internal/cli/recipe_test.go` for the run path: no active connection (exit 3), unknown name (exit 4), engine mismatch on a sqlite connection with the refusal text asserted (exit 2), a recipe declaring `min_version: 999999` refused with both versions named and no recipe SQL sent, a recipe declaring an unknown extension refused with the `CREATE EXTENSION` hint, a server SQL error mapped to exit 12 carrying the recipe name — FR-008, FR-012
- [x] T014 [US1] Write the failing benchmarks in `jmdb/internal/cli/recipe_bench_test.go`: `BenchmarkRecipeOverhead` (catalog load plus preflight against a stub driver) and `BenchmarkQueryEquivalent` (the same SQL through the existing query path); the recorded delta must stay under 5 ms — SC-007
- [x] T015 [US1] Implement `newRecipeCmd`, `newRecipeRunCmd`, `preflight`, `probeVersion`, `probeExtensions`, `runRecipe` in `jmdb/internal/cli/recipe.go`: resolve the name, gate on `driver.Detect(info.URL)` before `openActive`, probe `SHOW server_version_num` and `SELECT extname FROM pg_extension`, then execute through `queryOptions`/`renderResult` — FR-007, FR-008, FR-012
- [x] T016 [US1] Register `newRecipeCmd()` in `root.AddCommand` in `jmdb/internal/cli/root.go` and print `note:recipe <name> from <path>` (plus ` (overrides <origins>)`) to stderr when the resolved recipe is not shipped — FR-007, FR-010
- [x] T017 [US1] Write `jmdb/internal/cli/recipe_live_test.go`, gated on `JMDB_TEST_PG_URL`: run every shipped recipe whose `min_version`/`requires` the server satisfies and assert exit 0 with a well-formed result; seed a schema that trips `pg_strange_fk`, `pg_seq_scans`, `pg_blocking` and assert the expected row — FR-007, FR-013, SC-003

## Phase 4 — User Story 2: house checks from recipe directories (P1)

**Goal**: `*.sql` files in `<user config dir>/recipes/` and `./.jmdb/recipes/` load on top of the embedded catalog, project wins, and a bad file never hides the rest.

**Independent test**: place one team recipe in the project directory and one in the user directory, list and run both; break one file and confirm the healthy ones still list while the command reports the fault.

- [x] T018 [US2] Write the failing unit cases in `jmdb/internal/cli/recipe_catalog_test.go`: `recipeDirs` returns the user and project paths with their origins, missing directory adds no problem, unreadable directory adds one problem, subdirectories and non-`.sql` files skipped, a name claimed twice inside one directory drops both with one problem naming both files, project overrides user, project overrides shipped with `Overrides == [shipped]` — FR-004, FR-005, FR-010, SC-006
- [x] T019 [US2] Write the failing harness cases in `jmdb/internal/cli/recipe_test.go`: run a file recipe from a temp project directory, the stderr origin note, stdout carrying rows only, and a healthy `run` exiting 0 while an unrelated broken file only costs a stderr problem — FR-010, FR-012
- [x] T020 [US2] Implement `recipeDirs()` and the directory rules in `loadDir` in `jmdb/internal/cli/recipe_catalog.go`: `libconfig.UserDir(store.Tool) + "/recipes"` and `store.Tool.Project + "/recipes"`, each tagged with its `origin` — FR-004, FR-005, research R10
- [x] T021 [US2] Implement the merge in `loadCatalog` (ascending shipped → user → project, later replaces earlier and appends to `Overrides`) with `Problems` sorted by path — FR-004, FR-005, FR-010

## Phase 5 — User Story 3: discover what is available (P2)

**Goal**: `list` and `show` work with no connection and no config, in text and in one JSON array, with origin and shadow marks.

**Independent test**: `jmdb recipe list --json` on a machine with no config file parses as one array and contains every shipped recipe with its SQL; `jmdb recipe show <name>` prints header and body.

- [x] T022 [US3] Write the failing harness cases in `jmdb/internal/cli/recipe_test.go`: list text shape (TAB-separated, sorted), `list --json` parsing as a single array with `name`/`engines`/`origin`/`path`/`overrides`/`description`/`cost`/`min_version`/`requires`/`source`/`sql`, `--engine sqlite` filtering PostgreSQL recipes out, `show` and `list` with no config file, `run`/`show` with no name (exit 2) — FR-009
- [x] T023 [US3] Write the failing case in `jmdb/internal/cli/recipe_catalog_test.go` that a recipe file whose name breaks `^[a-z][a-z0-9_]*$` (uppercase, dash, leading digit) is rejected at load with a problem naming the file — FR-005
- [x] T024 [US3] Implement `newRecipeListCmd` in `jmdb/internal/cli/recipe.go`: text output sorted by name, `--engine` filter, `--json`/`--pretty` emitting one array per `contracts/recipe-cli.md` — FR-009, FR-010
- [x] T025 [US3] Implement `newRecipeShowCmd` in `jmdb/internal/cli/recipe.go`: header fields then the body verbatim, no connection, unknown name exits 4 with the `jmdb recipe list` hint — FR-009
- [x] T026 [US3] Implement the name regex rule in `parseRecipe` in `jmdb/internal/cli/recipe_catalog.go`, so a name can never be read as a flag or a path — FR-005

## Phase 6 — Polish and contract safety

- [x] T027 [P] Document the command family in `skills/jmdb/SKILL.md`: `recipe list|show|run`, exit codes, the JSON field list, the origin note, and the body guard's known limits (side-effecting functions pass; a `readonly` connection adds a server-side transaction, a normal connection does not) — FR-011
- [x] T028 [P] Add one line to the command table in `jmdb/README.md` for `jmdb recipe` — FR-011
- [x] T029 Verify `audit` is untouched: `git diff --stat -- jmdb/internal/cli/analytics.go` is empty and the existing cases in `jmdb/internal/cli/analytics_test.go` pass unmodified — FR-011
- [x] T030 Measure coverage for the only changed package outside the exempt `internal/cli` wiring: `go test ./lib/config/ -cover` reported at or above 80%, with the `UserDir` branches covered — constitution II
- [x] T031 Run the gates: `gofmt -l .`, `go vet ./...`, `golangci-lint run`, `make test`, `go test ./jmdb/internal/cli -run '^$' -bench 'Bench' -benchtime=20x` (the Makefile does not run benchmarks), `make jmdb-integration` (needs docker compose), `nix build .#jmdb` — FR-014, SC-007

## Dependencies

```text
Phase 1 (T001→T002, T003→T004)
   └─→ Phase 2 (T005→T007, T006→T008)   loader and guard block everything
        ├─→ Phase 3 / US1 (T009-T017)   catalog self-test first, then the run path
        ├─→ Phase 4 / US2 (T018-T021)   directories and merge
        │     └─→ Phase 5 / US3 (T022-T026)  the listing shows the resolved origin
        └─→ Phase 6 (T027-T031)         docs, coverage, gates
```

- T007 and T008 are independent of each other; both must land before T015.
- T009 is written before T010-T012 and stays red until they land (test-first for the catalog).
- T013 and T014 are written before T015 (test-first for the run path); both need only T008 to compile.
- T010-T012 need T008's `//go:embed recipes` to compile the package.
- T018 and T019 are written before T020-T021 (test-first for the directory rules). T020 needs T002.
- T022 and T023 are written before T024-T026; T024 needs T021, because the listing prints the resolved origin and shadow marks.
- T031 runs last; T027-T030 can run any time after their phases.

## Parallel execution

- **Phase 1**: `T001`/`T003` in parallel; `T004` after `T003`.
- **Phase 2**: `T005` and `T006` in parallel, then `T007` and `T008` in parallel.
- **US1**: `T010`, `T011`, `T012` in parallel after `T009` (disjoint recipe files, same red test); `T013`/`T014` in parallel; `T015`→`T016`; `T017` after `T016`.
- **US2**: `T019` after `T018`; `T020` and `T021` after both; the harness cases in `T019` run green only after `T016` and `T021`.
- **US3**: `T022`/`T023` in parallel; `T024` and `T025` in parallel after `T022`; `T026` after `T023`.
- **Phase 6**: `T027`/`T028`/`T029`/`T030` in parallel; `T031` last.

## Implementation strategy

MVP = Phase 1 + Phase 2 + US1: an operator can run any of the 17 shipped PostgreSQL checks by name. US2 adds the team's own files, US3 adds discovery. Both need the merge from T020, so US2 ships first and US3 follows. `audit` is never modified; its tests are the regression signal for the whole feature.

## Coverage check

| Requirement | Tasks |
| --- | --- |
| FR-001 | T009, T010, T011, T012 |
| FR-002 | T006, T008 |
| FR-003 | T003, T004, T009 |
| FR-004 | T001, T002, T008, T018, T020 |
| FR-005 | T006, T008, T019, T020, T023, T026 |
| FR-006 | T005, T007 |
| FR-007 | T015, T016, T017 |
| FR-008 | T013, T015 |
| FR-009 | T022, T024, T025 |
| FR-010 | T008, T016, T019, T020, T021, T024 |
| FR-011 | T027, T028, T029 |
| FR-012 | T013, T015, T021 |
| FR-013 | T010, T011, T012, T017 |
| FR-014 | T009, T031 |
| FR-015 | T009, T010, T011, T012 |
| FR-016 | T005, T007 |
