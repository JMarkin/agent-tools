# Implementation Plan: Tag-triggered binary releases and Nix cache publishing

**Branch**: `master` (spec directory `specs/github-ci-release-binaries`) | **Date**: 2026-04-19 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/github-ci-release-binaries/spec.md`

## Summary

One GitHub Actions workflow (`.github/workflows/ci-release.yml`) owns the whole delivery path: a `meta` job resolves the commit, the version string, the engine tag, the kitesurf triple and the matrix; a five-row `build` matrix compiles the four tools on matching native runners (the only way to build `jget`'s cgo signature engine per platform); a single `publish` job assembles the twenty archives plus `checksums-sha256.txt` and flips a verified draft release public; an optional `nix-cache` job pushes the four tagged Nix outputs into a binary cache. The same rows run on pull requests, minus publishing.

Three supporting pieces make that work: the signature engine C API is built from pinned source on Unix and taken from upstream's prebuilt Windows archive; each tool gains a `-X` stamped version string (`jmdb` also needs a `Version` variable, since it has no version output today); and the small amount of real logic (kitesurf parsing, asset naming, set verification) lives in a Go helper with tests so `make test` covers it.

## Technical Context

**Language/Version**: Go 1.26.10 (`go.mod`), cgo for `jget` only

**Primary Dependencies**: `actions/setup-go@v7` (`go-version-file: go.mod`), `actions/upload-artifact`, `actions/download-artifact`, `cachix/install-nix-action@v32` (the `linux/amd64` gate row only, for the pinned devShell and `golangci-lint`), `cachix/cachix-action@v17`, `cargo-c` 0.10.19 plus a Rust toolchain for the Unix engine builds, mingw-w64 `dlltool`/`gcc` on Windows, `gh` CLI (preinstalled) for the release API

**Storage**: none — release assets live on GitHub, cache paths live in the binary cache

**Testing**: `make test` (hermetic unit suite) and `make lint` (gofmt, `go vet`, golangci-lint) both run through the flake devShell on the `linux/amd64` row, plus a per-row native smoke run of every shipped binary; `go test ./scripts/release/...` covers the release helper

**Target Platform**: five runner/OS combinations — `ubuntu-latest` (linux/amd64), `ubuntu-24.04-arm` (linux/arm64), `macos-15` (darwin/arm64), `macos-15-intel` (darwin/amd64), `windows-latest` (windows/amd64)

**Project Type**: CLI monorepo tooling — CI/CD pipeline plus a small Go helper

**Performance Goals**: a warm release finishes inside 30 minutes (SC-002); a cold run is expected to exceed it while the engine build is uncached

**Constraints**: no signing/notarization credentials; the release path needs zero secrets; only the optional cache push needs `CACHIX_CACHE_NAME` (vars) and `CACHIX_AUTH_TOKEN` (secret); all pinned inputs carry SHA-256 in one lock file

**Scale/Scope**: 4 tools × 5 platforms = 20 archives + 1 checksum file per tag; 1 workflow file, ~6 release scripts, 1 Go helper package, one tool (`jmdb`) gaining version output

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
| --- | --- | --- |
| I. Agent contract is the interface | The only CLI change is `jmdb` gaining `--version` (cobra `Version` field + variable). No existing exit code, JSON envelope, text format, flag or skill path changes. `jget version`, `jmmail --version`, `jconf --version` keep their exact stdout and exit code. | PASS |
| II. Test-first | `scripts/release` parser/naming logic lands with a `_test.go` before the workflow uses it; `jmdb --version` gets a test next to the existing bootstrap tests; no test touches the internet (the release scripts are exercised by `quickstart.md` on a throwaway tag). | PASS |
| III. One module, one library boundary | The helper is a standalone `package main` under `scripts/release`; nothing imports another tool's `internal/`. No new `lib/` code. | PASS |
| IV. Security | No secrets in the release path. The cache token reaches only the cache job's steps. Engine artifacts are pinned by SHA-256 in `scripts/release/yara-x.lock`. No credential is echoed; cache failures log the system name at most. | PASS |
| V. Commit convention | One commit per task, English subjects, `Co-authored-by` trailer. Nothing is pushed by the agent. | PASS |
| VI. Quality gates | `make lint` and `make test` run inside the pipeline through the flake devShell, so the pins match the local gate, and the pipeline refuses to publish on failure. `scripts/release` carries tests that `make test` picks up; the gate row enforces the constitution's 80% coverage floor on it. Nix builds are still verified by `nix build .#<tool>` locally. | PASS |

No violations, so the Complexity Tracking table stays empty.

## Project Structure

### Documentation (this feature)

```text
specs/github-ci-release-binaries/
├── spec.md
├── plan.md              # this file
├── research.md          # Phase 0 output
├── data-model.md        # Phase 1 output
├── quickstart.md        # Phase 1 output
├── contracts/
│   ├── workflow-jobs.md # job graph, artifact and output contracts
│   ├── release-assets.md# archive layout, naming, checksums, release body
│   └── version-cli.md   # per-tool version stamping and the jmdb addition
├── checklists/
│   └── requirements.md
└── tasks.md             # Phase 2 output
```

### Source Code (repository root)

```text
.github/
└── workflows/
    └── ci-release.yml            # meta → build (5 rows) → publish; nix-cache

scripts/
└── release/
    ├── main.go                   # kitesurf parse, asset naming, set verify, checksums
    ├── main_test.go
    ├── yara-x.lock               # YARA_TAG + SHA-256 of source tarball and Windows zip
    ├── yara-unix.sh              # build pinned C API from source, emit pkg-config prefix
    ├── yara-windows.sh           # unpack upstream zip, dlltool import lib, write .pc
    ├── build.sh                  # one row: stamp, build 4 tools, package archives
    ├── smoke.sh                  # run each unpacked binary, assert the version line
    └── publish.sh                # draft → upload missing → verify → publish

jmdb/internal/cli/
├── root.go                       # + Version variable and cobra Version field
└── bootstrap_test.go             # + --version test

README.md                         # + install-from-release section
```

**Structure Decision**: The pipeline is a single workflow because the PR gate and the release gate must share one build definition. Shell scripts stay thin (only orchestration and platform-specific tool hunting) while the format decisions a reviewer can get wrong — version parsing, asset naming, expected-set comparison, checksum generation — live in `scripts/release/main.go`, which `go test ./...` picks up for free. No new `lib/` package: nothing outside the pipeline needs this code.

## Phase progress

| Phase | Output | Status |
| --- | --- | --- |
| 0 Research | [research.md](./research.md) — R1–R10, all unknowns resolved | complete |
| 1 Design | [data-model.md](./data-model.md), [contracts/](./contracts/), [quickstart.md](./quickstart.md) | complete |
| 2 Tasks | [tasks.md](./tasks.md) | next |

## Open questions carried to the gate

1. ~~Is the GitHub mirror public, and does its default branch stay `master`?~~ **Resolved**: the mirror is public and the default branch stays `master`. That satisfies the precondition for arm64 hosted runners (GA for public repositories) and leaves the `pull_request.branches: [master]` filter as written.
2. Should the engine binding stay at `v1.16.0` for this feature? Recommended default: yes — the plan pins to it; bumping it is a separate change with its own vendorHash churn.
3. Is 30 minutes a hard limit for the *first, cold* release, or an SLO for a warm one? Recommended default: SLO for a warm build; the cold run is measured in the gate walkthrough and reported, not treated as a defect.
