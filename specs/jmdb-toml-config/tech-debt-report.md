# Tech Debt Report: jmdb Connection Store in TOML

**Generated**: 2026-12-03 by the cleanup gate
**Scope**: commits `1180a6c`, `4ee896a`, `721b2c7` (files the implementation touched)
**Verdict**: the change ships; two large issues found, both older than this feature.

## Fixed in the cleanup round

| Severity | Finding | Fix |
| --- | --- | --- |
| MEDIUM | `jmdb/internal/cli/root.go` called `store.Locate()` before the `JMDB_URL` shortcut, so a leftover `connections.json` blocked commands even when the URL came from the environment (FR-008). Verified: exit 3 instead of 0. | `active()` returns early when `JMDB_URL` is set; `TestJMDBURLBeatsLegacyRefusal` pins exit 0 and empty stderr. |
| MEDIUM | `jmdb/internal/store/write.go` used `libconfig.EnsureIgnoreFile`, which never appends, so the interactive bootstrap left a converted checkout with an unignored `config.toml` (FR-020 unmet on that path). | Both write paths call `ensureIgnoreEntry`, which now reports whether it created the file so `cleanup` keeps its semantics; `TestCreateNewAddsStaleProjectIgnoreEntry` covers the stale-line case. |
| SMALL | `jmdb/internal/cli/meta_test.go` duplicated `storeBody` byte for byte as `configBytes`. | `configBytes` deleted, call sites use `storeBody`. |

## Large issue 1 — error lines bypass secret scrubbing

- **Where**: `jmdb/internal/cli/root.go` `report()` (the `fmt.Fprintln(stderr, line)` call in `ExecuteArgs`).
- **What**: the constitution (IV) requires every error message to pass secret scrubbing. `lib/errs` exposes `Scrub`, and `jconf`/`jmmail` use it; jmdb writes the classified line raw.
- **Why it matters today**: nothing leaks through this feature — the refusal is path-only, and `store/legacy_test.go` pins that its body carries a password the message must not repeat. Any future jmdb error that echoes a DSN (a dial error, a bad `--config` value, a driver message) reaches stderr unmasked.
- **Options**:
  1. Scrub in `report()` — one call, every command covered (recommended; ~3 lines plus a test that a URL password never reaches stderr).
  2. Scrub per error constructor in `dberr` — finer control, more places to forget.
- **Cost**: option 1 is a small change but touches the rendered text of every error, so it needs its own spec entry under the agent contract.

## Large issue 2 — CLI test setup does not isolate the developer's home

- **Where**: `jmdb/internal/cli/cli_test.go` `setup()`.
- **What**: it isolates the working directory but not `HOME` or `XDG_CONFIG_HOME`. A developer with `~/.jmdb/connections.json` present gets red tests (`TestStatusWithoutConnection`, `TestFindWithoutConnection`, and now the legacy tests if the refusal fires).
- **Why it matters**: the suite is dev-machine dependent; a green local run does not prove a green CI run.
- **Options**:
  1. `t.Setenv("HOME", t.TempDir())` plus `XDG_CONFIG_HOME` in `setup()` — one place, every cli test inherits it.
  2. Per-test isolation only where the store is read — smaller blast radius, easy to forget in new tests.
- **Cost**: option 1 changes every cli test's environment; run the suite once with a fake `$HOME` store to confirm.

## Tracked, not actioned

- `Path()` still swallows a `Locate` error and falls back to the project path (`jmdb/internal/store/store.go`). No production write reaches it, because `load()` refuses first; it remains a trap for the next caller.
- A Home Manager store is a read-only symlink outside the project directory, so the ignore-entry step never runs there — correct, but untested.
- The comment `connections.json` survives only in the sentinel constant, the legacy tests and the conversion recipes, as SC-004 allows.
