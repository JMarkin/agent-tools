# Improvement candidates

Ideas from a static review, not approved designs. Validate demand and existing behavior before implementation. CLI formats, exit codes, flags, and environment variables are agent contracts; changes require a specification.

## Agent capabilities

- [ ] **jmdb: search schema names.** Consider a compact `find` operation for matching table and column names without emitting the full schema. Reuse existing driver metadata and support all existing database engines; define matching and output contracts.
- [ ] **jmdb: file or stdin input for writes.** Investigate extending `exec` with SQL input from a file or stdin, consistent with existing query input. Distinguish it from the existing `exec-file` command and preserve explicit write safeguards.
- [ ] **jmmail: conversation view.** Explore a read-only thread view using available message relationship headers or provider conversation IDs. Check provider support, cache migration, offline behavior, and fallback for incomplete headers before committing to a design.

## Reliability and maintainability

- [ ] **jconf: integration coverage.** Add targeted integration scenarios for authentication, pagination, redirects, failures, and output limits using a controlled test server. Keep live-service tests optional.
- [ ] **jmdb: reduce driver duplication.** Review duplicate active-driver and connection-pool limit logic in `jmdb/internal/cli/root.go` and `jmdb/internal/driver/`. Consolidate only where behavior and error handling remain identical.
- [ ] **Nix: audit old package recipes.** Compare per-tool package files with the shared `nix/package.nix` and actual flake references. Remove only demonstrably unused recipes; preserve supported external entry points.
- [ ] **Shared secret handling.** After fixing any confirmed leak, evaluate whether existing scrubbers can move into a shared library without weakening tool-specific coverage or changing error contracts. Avoid a broad refactor unless reuse pays for itself.
- [ ] **Shared HTML conversion tests.** Review whether common `lib/htmlmd` behavior has tests in the shared package, including cases consumed by both jget and jconf.

## Scope

Documentation improvements are intentionally excluded. Rank each candidate against real agent workflows and maintenance cost before implementation.
