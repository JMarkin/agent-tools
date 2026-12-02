---
description: "Task list for tag-triggered binary releases and Nix cache publishing"
---

# Tasks: Tag-triggered binary releases and Nix cache publishing

**Feature**: `specs/github-ci-release-binaries` | **Spec**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md)

**Artifacts**: [research.md](./research.md) · [data-model.md](./data-model.md) · [contracts/workflow-jobs.md](./contracts/workflow-jobs.md) · [contracts/release-assets.md](./contracts/release-assets.md) · [contracts/version-cli.md](./contracts/version-cli.md) · [quickstart.md](./quickstart.md)

## Phase 1: Setup

- [ ] T001 Create `scripts/release/yara-x.lock` with `YARA_TAG=v1.16.0`, the source tarball digest `28c60e1e7f4e60d2fca648c92da3a617ae2da7841165c309d111ac7230bd823f` and the Windows C API zip digest `d9fff45807f752333138b8959f16c0e68d6603f08e161f254cf1e95cf725ecc4`, in `scripts/release/yara-x.lock` (FR-017, R9)
- [ ] T002 Create the pipeline directory skeleton with a `.gitkeep`-free layout for `scripts/release/` and `.github/workflows/` so the first script commits into an existing tree (FR-012)

## Phase 2: Foundational (blocks every user story)

- [ ] T003 [P] Write `scripts/release/main_test.go` first: table tests for tag→asset-version projection, the 20 expected asset names, the exact-set comparison, checksum-file formatting and the kitesurf parse failure modes, in `scripts/release/main_test.go` (FR-003, FR-005, FR-006, FR-017; Constitution II)
- [ ] T004 Implement the helper to satisfy T003: `kitesurf`, `asset-version`, `names` and `verify-checksums` subcommands with no third-party imports, in `scripts/release/main.go` (FR-003, FR-005, FR-006, FR-017)
- [ ] T005 [P] Write `scripts/release/yara-unix.sh`: download the pinned source, verify it against the lock, `cargo cinstall` the C API into a prefix and export `PKG_CONFIG_LIBDIR`, so `#cgo pkg-config: yara_x_capi` resolves, in `scripts/release/yara-unix.sh` (FR-015, FR-017, R2)
- [ ] T006 [P] Write `scripts/release/yara-windows.sh`: verify and unpack the upstream zip, place exactly one `yara_x.h`/`yara_x_capi.def`/`yara_x_capi.dll`, build the import library with `dlltool -m i386:x86-64 -D … -d … -l libyara_x_capi.dll.a` and emit `yara_x_capi.pc`, in `scripts/release/yara-windows.sh` (FR-015, FR-017, R3)
- [ ] T007 Write `scripts/release/build.sh`: accept `GOOS`/`GOARCH`/version/kitesurf values, assemble one `-ldflags` argument per tool, build all four with `-trimpath -s -w` and `CGO_ENABLED=1`, then package archives in the layout of `contracts/release-assets.md`, in `scripts/release/build.sh` (FR-001, FR-002, FR-003, FR-005, FR-016, FR-018)
- [ ] T008 Write `scripts/release/smoke.sh`: unpack each archive into a fresh directory, run it from a different cwd, compare the whole version line per tool and assert the native dependency allow-list (`readelf`/`otool -L`/`objdump -p`, `go version -m`), in `scripts/release/smoke.sh` (FR-003, FR-010, FR-015, FR-016)
- [ ] T009 Add `var Version = "dev"` and cobra's `Version: Version` to the jmdb root command, in `jmdb/internal/cli/root.go` (FR-003, R6)
- [ ] T010 Write the `jmdb --version` test asserting exit 0, the exact line `jmdb version <Version>` and that no config or store file is created, in `jmdb/internal/cli/bootstrap_test.go` (FR-003, R6; Constitution II)
- [ ] T011 Write the `meta` job of `.github/workflows/ci-release.yml`: resolve `commit`, `version`, `asset_version`, `yara_tag`, the kitesurf triple and the five-row matrix JSON, failing on any unknown value, in `.github/workflows/ci-release.yml` (FR-001, FR-003, FR-012, R5)
- [ ] T012 Wire the `build` job to the matrix JSON with `checkout ref: meta.commit` and `actions/setup-go@v7` on `go-version-file: go.mod`, in `.github/workflows/ci-release.yml` (FR-001, FR-002, R1, R5)

## Phase 3: US1 — Download a release binary for my platform (P1)

Goal: twenty runnable archives with a tag-matching version, built on the platform they target.
Independent test: unpack each artifact produced by a tag run on a machine of that OS/arch and run its version probe — detail in [quickstart.md](./quickstart.md) §3.

- [ ] T013 [US1] Add the five matrix rows (`linux/amd64` on `ubuntu-latest`, `linux/arm64` on `ubuntu-24.04-arm`, `darwin/arm64` on `macos-15`, `darwin/amd64` on `macos-15-intel`, `windows/amd64` on `windows-latest`) with `fail-fast: false` in `.github/workflows/ci-release.yml` (FR-001, FR-002, R1)
- [ ] T014 [US1] Call the engine provisioning scripts from the `build` job per platform family, with a cache keyed by `yara_tag` + runner OS/arch so a warm row skips the Rust build, in `.github/workflows/ci-release.yml` (FR-015, FR-017, R2, R3)
- [ ] T015 [US1] Upload one `dist-<goos>-<goarch>` Actions artifact per row with `if-no-files-found: error` and `overwrite: true`, containing exactly four archives, in `.github/workflows/ci-release.yml` (FR-004, FR-009)
- [ ] T016 [US1] Ship `yara_x_capi.dll` beside `jget.exe` inside the Windows archive and prove it loads after removing the provisioning directories from `PATH`, in `scripts/release/build.sh` and `scripts/release/smoke.sh` (FR-016, R3)
- [ ] T017 [US1] Assert the archive file set exactly — one binary, `skills/<tool>/SKILL.md`, the Windows `jget` DLL, the executable bit on Unix, the `<tool>/` top-level directory, and no extra file — failing the build on any deviation, in `scripts/release/smoke.sh` (FR-018, contracts/release-assets.md)

## Phase 4: US2 — Cut a release with one action (P1)

Goal: one tag push produces a published release with all assets and checksums, repairable on re-run.
Independent test: tag a clean tree, touch nothing else, then verify 20 archives plus `checksums-sha256.txt` and that a re-run changes no asset — [quickstart.md](./quickstart.md) §2 and §4.

- [ ] T018 [US2] Write `scripts/release/publish.sh`: expected-name set check before merging directories, `checksums-sha256.txt` generation and self-verification, in `scripts/release/publish.sh` (FR-005, FR-006, SC-005)
- [ ] T019 [US2] Extend `scripts/release/publish.sh` with the release lifecycle: find-or-create draft, upload only missing assets, then re-read the release from the server and require 20 archives plus the checksum file in state `uploaded` with remote digests equal to local ones (downloading and hashing when the API omits a digest), and only then one `PATCH draft:false` — never `gh release upload --clobber` and never `softprops/action-gh-release`, in `scripts/release/publish.sh` (FR-004, FR-006, FR-009, SC-006, R4)
- [ ] T020 [US2] Add the release body template (summary, engine version and linkage, per-OS install lines, macOS quarantine note, verification command, asset table) filled from the resolved values, in `scripts/release/publish.sh` (FR-007, FR-013, R4)
- [ ] T021 [US2] Add the `publish` job: `needs: [meta, build]`, tag-only condition, `permissions: contents: write` scoped to that job alone, five `actions/download-artifact` steps, in `.github/workflows/ci-release.yml` (FR-004, FR-012, FR-014)
- [ ] T022 [US2] Make the tag trigger fire on any tag (`push.tags: ['**']`) without a tag-deletion handler, and pass the raw tag through to both the asset names and the binaries, in `.github/workflows/ci-release.yml` (FR-003, FR-005, R5)

## Phase 5: US3 — See pull requests fail before they break a release (P2)

Goal: the release gate also runs on pull requests, publishing nothing.
Independent test: a failing unit test on a pull request turns the run red and names the package; a clean one passes — [quickstart.md](./quickstart.md) §1.

- [ ] T023 [US3] Add the `pull_request` trigger on `master` and make `meta` emit a single `linux/amd64` row for pull requests, in `.github/workflows/ci-release.yml` (FR-011, R5)
- [ ] T024 [US3] On that row only: install Nix with `cachix/install-nix-action@v32` for `golangci-lint` from pinned nixpkgs (single binary on `PATH`, no `nix develop`), provision the pinned engine with the same script every row uses, then run `make test`, `make lint`, `build.sh` and `smoke.sh`, in `.github/workflows/ci-release.yml` (FR-008, FR-011, R5)
- [ ] T025 [US3] Guard every publishing step behind the tag condition so a pull request cannot create a release, an artifact or a cache push, in `.github/workflows/ci-release.yml` (FR-011, R5)

## Phase 6: US4 — Populate a Nix binary cache from the release run (P3)

Goal: the tagged Nix outputs reach the cache when credentials exist, and the release survives their absence.
Independent test: run without the token (job reports `skipped`, release unaffected), then with it and confirm a clean store downloads the four packages — [quickstart.md](./quickstart.md) §5.

- [ ] T026 [US4] Add the `nix-cache` job over the three flake systems (`x86_64-linux`, `aarch64-linux`, `aarch64-darwin`) with `cachix/install-nix-action@v32` and `cachix/cachix-action@v17` (`skipPush: true`), in `.github/workflows/ci-release.yml` (FR-013, R7)
- [ ] T027 [US4] Compute secret presence inside a step and expose only a boolean; record `skipped` in the summary when `vars.CACHIX_CACHE_NAME` or `secrets.CACHIX_AUTH_TOKEN` is missing, in `.github/workflows/ci-release.yml` (FR-013, SC-007, R7)
- [ ] T028 [US4] Build the four packages with `nix build --no-link --print-out-paths` and push exactly those paths with an explicit `cachix push`; report transport failures as a warning naming the system, never as a failed release, in `.github/workflows/ci-release.yml` (FR-013, R7)

## Phase 7: Polish and cross-cutting concerns

- [ ] T029 [P] Add the release-download section to the README (where the archives are, how to verify, macOS quarantine note), in `README.md` (FR-007)
- [ ] T030 Run the full local gate (`make lint`, `make test`, `go test ./scripts/release/...`, `nix build .#jmdb .#jget .#jmmail .#jconf`) and fix what it reports, before the first tag (SC-003; Constitution VI)
- [ ] T031 Walk [quickstart.md](./quickstart.md) §2, §4 and §5 on a scratch tag in the mirror and record the measured tag→`published_at` time against SC-002, including the cold first run (SC-001, SC-002, SC-004, SC-005, SC-006, SC-007)

## Dependencies

```text
T001, T002
   └─► T003 ─► T004            (helper decides names, versions, checksums)
   └─► T005, T006              (engine provisioning, independent of each other)
   └─► T009 ─► T010            (jmdb version output)
   └─► T007 (needs T004, T005, T006) ─► T008 (needs T007)
   └─► T011 ─► T012            (workflow skeleton)
            T012 + T007 + T008 ─► T013..T017   (US1)
            T013..T017 ─► T018..T022           (US2 publishes what US1 builds)
            T012 ─► T023..T025                  (US3 reuses the same rows)
            T011 ─► T026..T028                  (US4 independent of US1/US2)
            T013..T028 ─► T029..T031            (polish last)
```

Story order: US1 and US2 are both P1 and ship together (a release nobody can download satisfies neither); US3 has no dependency on the publish path; US4 can land any time after `meta`.

## Parallel opportunities

- T003/T005/T006: helper tests, Unix engine recipe and Windows engine recipe touch different files.
- T013–T017 could be split across rows, but they edit one workflow file — serialise them.
- T023–T025 and T026–T028 touch the same workflow file as T011–T022: do not run them in parallel with those edits.
- T029 (README) is safe alongside any workflow work.

## Implementation strategy

MVP: Setup → Foundational → US1 → US2, which delivers the whole point of the feature: one tag, twenty runnable archives, a verified published release. US3 is then a four-line trigger plus the shared gate; US4 is an optional convenience job that must never be able to fail a release.

Cut order if time runs out: US4 first, then US3 — but never publish before US1's smoke checks exist, because a release without them is a release nobody can trust.

## Format validation

Every task carries a checkbox, a sequential ID, a `[P]` marker where parallel, a `[USx]` label inside story phases, one requirement ID, and at least one file path. Setup, Foundational and Polish phases correctly carry no story label.
