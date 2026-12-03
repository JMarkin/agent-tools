# Source Registry

Append-only IDs (S001, S002…). Dedup key: normalized path or URL.
Sources are immutable inputs — the wiki never edits them.

| ID | Source | Type | First ingested | Last ingested | Pages touched |
|----|--------|------|----------------|---------------|---------------|
| S001 | `~/projects/nix-templates` (`common/flake.nix`, `stacks/go/stack.nix`, `gen.nix`) | repo | 2025-11-13 | 2025-11-13 | nix-toolchain |
| S002 | `flake.nix`, `nix/package.nix`, `nix/home-manager.nix`, `nix/system.nix` | files | 2025-11-13 | 2025-11-13 | nix-toolchain |
| S003 | `.golangci.yml`, `.specify/memory/constitution.md` | files | 2025-11-13 | 2025-11-13 | lint-gate |
| S004 | `internal/`, `specs/001-mail-readonly-cli/` (implementation and tasks) | files | 2026-11-14 | 2026-11-14 | read-only-guard, short-id-handles, sync-marker, single-writer-cache |
| S005 | `specs/002-cache-read-availability/` (spec, plan, research, data-model, contracts/cache-api, tasks) and commits `e9ef258`, `e4fced5` | feature-artifact | 2026-11-16 | 2026-11-16 | cache-handles, sqlite-wal-and-dsn, single-writer-cache |
| S006 | `specs/improvements/` (spec, research, plan, data-model, review, testing, contracts/jmmail-conversation) and jmmail commits `e8b2692`, `3373e76`, `12c9a38` | feature-artifact | 2026-12-03 | 2026-12-03 | cache-schema-3, conversation-grouping, read-only-guard |
