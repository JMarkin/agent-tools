# Source Registry

Append-only IDs (S001, S002…). Dedup key: normalized path or URL.
Sources are immutable inputs — the wiki never edits them.

| ID | Source | Type | First ingested | Last ingested | Pages touched |
|----|--------|------|----------------|---------------|---------------|
| S001 | `~/projects/nix-templates` (`common/flake.nix`, `stacks/go/stack.nix`, `gen.nix`) | repo | 2025-11-13 | 2025-11-13 | nix-toolchain |
| S002 | `flake.nix`, `nix/package.nix`, `nix/home-manager.nix`, `nix/system.nix` | files | 2025-11-13 | 2025-11-13 | nix-toolchain |
| S003 | `.golangci.yml`, `.specify/memory/constitution.md` | files | 2025-11-13 | 2025-11-13 | lint-gate |
| S004 | `specs/jmdb-readonly-provider/` (spec, research, contracts), `jmdb/internal/driver`, `jmdb/internal/cli`, `jmdb/internal/store` | feature-artifact | 2026-12-03 | 2026-12-03 | read-only-guard |
| S005 | `specs/improvements/` (spec, research, plan, data-model, review, testing, scrubbing-decision, contracts) and jmdb commits `8667416`…`12c9a38` | feature-artifact | 2026-12-03 | 2026-12-03 | find-command, exec-input-sources, driver-and-pool, packaging-recipes, scrubbing-stays-local |
