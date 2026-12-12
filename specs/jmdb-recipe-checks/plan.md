# Implementation Plan: jmdb SQL Recipes

**Branch**: `feat/jmdb-recipe-checks` | **Date**: 2025-12-04 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/jmdb-recipe-checks/spec.md`

## Summary

Add a `jmdb recipe` command family backed by `*.sql` files with a comment header. jmdb embeds a curated 17-recipe PostgreSQL catalog from `dataegret/pg-utils`, then merges `$XDG_CONFIG_HOME/jmdb/recipes/*.sql` and `./.jmdb/recipes/*.sql` on top by name. Recipes execute through the existing read-only query path and result formatter after a load-time read-only check and a pre-flight engine/version/extension gate. `jmdb audit` is untouched.

## Technical Context

**Language/Version**: Go 1.24 (repo toolchain), single module `git.jmarkin.ru/jmarkin/agent-tools`
**Primary Dependencies**: `spf13/cobra` (CLI), `driver` package (query execution), `internal/format` (output), `lib/config` (directory rules), `lib/errs` (exit codes). No new dependency: no SQL parser, no YAML.

**Storage**: filesystem for recipe files; PostgreSQL/SQLite/ClickHouse only as the queried database

**Testing**: `go test ./...` with `JMDB_TEST_*` blanked; in-process CLI harness `jmdb/internal/cli/cli_test.go`; env-gated live PostgreSQL tests when `JMDB_TEST_PG_URL` is set

**Target Platform**: Linux/macOS CLI binary built by nix, `CGO_ENABLED=0` for jmdb

**Project Type**: CLI (single binary, monorepo tool)

**Performance Goals**: under 5 ms overhead over the same SQL through `jmdb q`; catalog load bounded by directory size (17 embedded + a handful of user files)

**Constraints**: no cgo, one `vendorHash` for every tool in the flake, existing exit-code and output contracts unchanged, `skill/jmdb` contract documented

**Scale/Scope**: 17 shipped recipes, up to a few hundred user recipes, three engines with recipes only for PostgreSQL today

## Constitution Check

`.specify/memory/constitution.md` exists and binds this feature. Gates and how the plan satisfies them:

| Principle | Gate | Satisfied by |
| --- | --- | --- |
| I. The agent contract is the interface | new exit codes, JSON envelope and flags need a spec; stdout payload only, diagnostics on stderr | `contracts/recipe-cli.md` is that spec; every diagnostic goes to stderr; no existing code or output changes (`audit` frozen, FR-011) |
| II. Test-first (non-negotiable) | tests written and approved before implementation; no test touches a live server; live suites skip on an empty variable; ≥80% coverage for changed packages, `internal/cli` exempt as wiring | `tasks.md` orders every test task before its implementation task; the live catalog test is gated on `JMDB_TEST_PG_URL`; the only non-exempt changed package is `lib/config`, whose `UserDir` cases are unit-only |
| III. One module, one library boundary | a helper enters `lib/` only when two tools need the same logic byte for byte | `lib/config` already owns XDG/home resolution; `UserDir` exposes the rule it already implements instead of jmdb copying it. Recipe types stay in `jmdb/internal/cli` |
| IV. Security | no secrets; refuse rather than trust | recipes are read-only single statements, refused at load; no secret, keyring or network access in `list`/`show` |
| V. Docs follow behaviour | `skills/jmdb/SKILL.md` and the tool README track the contract | tasks T026-T027 |

No violations, so no complexity tracking table is needed.

## Project Structure

### Documentation (this feature)

```text
specs/jmdb-recipe-checks/
├── plan.md              # This file
├── research.md          # Decisions and rejected alternatives
├── data-model.md        # Recipe, catalog, problem, refusal
├── quickstart.md        # Try it by hand
├── contracts/
│   ├── recipe-cli.md    # Flags, exit codes, stdout/stderr, JSON shape
│   └── recipe-file.md   # Header grammar and body rules
└── tasks.md             # Written by /speckit-tasks
```

### Source Code (repository root)

```text
lib/config/
├── config.go            # + UserDir(t Tool) (string, error): XDG or ~/.config directory
└── config_test.go       # + UserDir cases (XDG set, XDG unset, HOME unset)

jmdb/internal/cli/
├── recipe.go            # newRecipeCmd, list/show/run, preflight, probes, runRecipe
├── recipe_catalog.go    # recipe/origin/problem/catalog types, loadCatalog, loadDir,
│                        # loadFile, parseRecipe, parseHeader, recipeDirs, //go:embed
├── recipe_guard.go      # checkBody, firstStatementWord, mutationKeyword
├── recipe_catalog_test.go
├── recipe_guard_test.go
├── recipe_test.go       # CLI-level: list/show/run, refusals, exit codes
├── recipes/             # 17 shipped *.sql files, flat
│   ├── pg_strange_fk.sql
│   ├── pg_statements.sql
│   └── ...              # one per recipe in research.md R8
├── recipes/NOTICE       # upstream MIT text, repo URL, pinned commit
└── root.go              # one line: newRecipeCmd() in root.AddCommand

skills/jmdb/SKILL.md     # document the command family, exit codes, JSON shape
jmdb/README.md           # one line in the command list
flake.nix                # jmdb entry gains postInstallExtra installing the MIT notice
```

**Structure Decision**: the catalog lives in the existing `cli` package next to the commands it serves, because the CLI harness (`cli_test.go`) can only exercise in-package commands; the embedded files sit beside their loader. `lib/config` gains exactly one exported helper, and only because the XDG rule must not be duplicated.

## Implementation Phases

### Phase A — Catalog loader and header grammar (test-first)

1. Write the failing unit tests first: `recipe_guard_test.go` (multi-statement, `WITH d AS (DELETE … RETURNING …) SELECT …`, semicolon in a literal, dollar-quoted body, `FOR UPDATE`, quoted identifier named `merge`, psql meta-command, empty body) and `recipe_catalog_test.go` header table cases.
2. `lib/config`: `UserDir` cases first in `config_test.go`, then the implementation.
3. `recipe_catalog.go`: types (`recipe`, `origin`, `problem`, `catalog`), `parseHeader`, `parseRecipe`, `loadFS`, `loadDir`, `loadCatalog`, `recipeDirs`, `//go:embed recipes` (the directory, so the package compiles while `recipes/` holds only `NOTICE`).
4. `recipe_guard.go`: `checkBody` (single statement, read-only first keyword, mutation keyword deny-list **at any depth**, string/dollar-quote/comment/identifier aware).

**Gate**: `make lint && make test`; loader tests green with no live database.

### Phase B — Command family (test-first)

5. Failing harness tests first in `recipe_test.go`: `run` with no connection (exit 3), unknown name (exit 4), engine mismatch (exit 2), server SQL failure mapped to exit 12 with the recipe name.
6. `recipe.go`: `newRecipeCmd`, `newRecipeListCmd`, `newRecipeShowCmd`, `newRecipeRunCmd`, `preflight`, `probeVersion`, `probeExtensions`, `runRecipe`.
7. Run path: `active(cmd)` → engine check on `driver.Detect(info.URL)` (offline) → `openActive(info)` → version/extension probes → execute → `renderResult`. No change to `activeDriver`/`openActiveDriver`.
8. Register in `root.go`; origin notice on stderr when the resolved recipe is not shipped.

**Gate**: `make lint && make test`.

### Phase C — Shipped catalog

9. Write the 17 files from research.md R8, each with the full header (`name`, `engines: postgres`, `description`, `min_version` / `requires` / `cost` / `source` where applicable) and agent-shaped output: ≤4 snake_case columns, `ORDER BY`, `LIMIT` on rankings. `pg_config_drift` is one of them.
10. `recipes/NOTICE` with upstream URL, pinned commit and MIT text, plus the `postInstallExtra` line in the jmdb entry of `flake.nix` that installs it to `$out/share/jmdb/recipes/NOTICE` (`nix/package.nix:46-48` shows where that hook lands).
11. Catalog self-test: every embedded file parses, passes `checkBody`, has `name` equal to its stem, declares engines, and uses only lowercase snake_case column aliases (assert every `AS <alias>` token matches `^[a-z][a-z0-9_]*$`).

**Gate**: catalog self-test green; `jmdb recipe list --json` parses and carries 17 entries; `nix build .#jmdb` and `ls result/share/jmdb/recipes/NOTICE` succeeds.

### Phase D — Live verification and docs

12. Live PostgreSQL tests gated on `JMDB_TEST_PG_URL`: run every recipe whose `min_version`/`requires` the test server satisfies, assert exit 0 and a well-formed result; seed a schema that trips `pg_strange_fk`, `pg_seq_scans`, `pg_blocking` and assert each returns the expected row.
13. Refusal tests: a recipe with `min_version: 120000` on a 9.x server, a `requires: pgstattuple` recipe without the extension, both asserting no SQL reached the server (assert on the error text and that the recipe name appears).
14. Overhead measurement: `BenchmarkRecipeOverhead` in `jmdb/internal/cli/recipe_bench_test.go` times catalog load plus preflight against a stub driver, `BenchmarkQueryEquivalent` times the same SQL through the existing query path, and the recorded delta must stay under 5 ms. `make test` does not run benchmarks (`Makefile:11`), so the gate runs `go test ./jmdb/internal/cli -run '^$' -bench 'Bench' -benchtime=20x` explicitly.
15. Document `skills/jmdb/SKILL.md` (commands, exit codes, JSON shape, the guard's known limits) and one line in `jmdb/README.md`.

**Gate**: `make lint && make test && make jmdb-integration` (integration needs docker compose; state clearly in the hand-off when it was not run).

## Verification

- `gofmt -l . | grep -v '^$'` empty, `go vet ./...`, `golangci-lint run` — per `AGENTS.md`.
- `make test` — unit, catalog self-tests and the overhead benchmark, live vars blanked.
- `make jmdb-integration` — the only place the shipped SQL is proven against a real PostgreSQL.
- `nix build .#jmdb` — confirms the embedded catalog and the installed `NOTICE`.

## Complexity Tracking

All constitution gates pass (see Constitution Check), so there is nothing to justify. The design adds one package-local subsystem in `cli` plus one helper in `lib/config`; no new dependency, no new binary, no config-schema migration.
