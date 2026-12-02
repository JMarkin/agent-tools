# Feature Specification: Tag-triggered binary releases and Nix cache publishing

**Feature Branch**: `none (specs/github-ci-release-binaries)`

**Created**: 2026-04-19

**Status**: Draft

**Input**: User description: "давай добавим github ci/cd для сборки бинарников и nix cache при теге чтобы далее я дополнительно mirror ввел в гитхабе и в release вкладке была ссылка на скачку бинарей под macos linux windows для nix кэш настрою"

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Download a release binary for my platform (Priority: P1)

A person who does not have Nix and does not want to compile anything opens the release page of the repository on GitHub, sees one archive per tool for their operating system and architecture, downloads it, unpacks it, and runs the tool.

**Why this priority**: This is the whole reason the feature exists. Without downloadable binaries, nothing else in this spec has value.

**Independent Test**: Create a tag, wait for the automation to finish, download each archive from the release page on a matching machine, unpack it, run `<tool> version`, and confirm the reported version equals the tag.

**Acceptance Scenarios**:

1. **Given** a tag has been pushed and the automation finished, **When** the person opens the release page, **Then** every tool has an archive for macOS amd64/arm64, Linux amd64/arm64 and Windows amd64, and each archive is listed as a downloadable asset.
2. **Given** a downloaded archive, **When** the person unpacks and runs `<tool> version`, **Then** the printed version string equals the tag name.
3. **Given** a downloaded archive, **When** the person compares its digest with the published checksum file, **Then** the digests match.

---

### User Story 2 - Cut a release with one action (Priority: P1)

The maintainer decides a set of changes is ready, creates and pushes a tag, and walks away. Everything else — building all binaries, checking them, publishing the release with notes and checksums — happens without further manual steps.

**Why this priority**: A manual build-and-upload ritual is what this feature replaces; a half-automated release still costs the maintainer the same attention.

**Independent Test**: Push a tag on a clean tree, perform no other action, and confirm a published (non-draft) release exists with the complete asset set.

**Acceptance Scenarios**:

1. **Given** a clean tree on the default branch and a new tag, **When** the maintainer pushes the tag, **Then** a published release for that tag exists with the complete asset set and no manual step.
2. **Given** the unit test suite or the lint gate fails for the tagged commit, **When** the automation runs, **Then** no release is published and the run reports failure.
3. **Given** the automation is re-run for a tag that already has a release, **When** it succeeds, **Then** the release ends up with exactly one copy of each asset, not duplicates.

---

### User Story 3 - See pull requests fail before they break a release (Priority: P2)

A contributor opens a pull request on the GitHub mirror. The same build and test gates that guard a release run on the pull request, so a broken build is visible before a tag exists.

**Why this priority**: Turns the release job from a surprise into a known-good state. Valuable, but the release itself works without it.

**Independent Test**: Open a pull request that breaks a unit test or the build; confirm the check fails. Revert it; confirm the check passes.

**Acceptance Scenarios**:

1. **Given** a pull request with a failing unit test, **When** checks run, **Then** the check reports failure and names the failing package.
2. **Given** a pull request that passes tests and lint, **When** checks run, **Then** the check reports success.

---

### User Story 4 - Populate a Nix binary cache from the release run (Priority: P3)

The maintainer has provisioned a Nix binary cache. The release automation pushes the Nix builds of the tagged version into that cache, so people using the flake download prebuilt store paths instead of compiling.

**Why this priority**: A convenience for Nix users; the flake is already usable without it. It also depends on infrastructure the maintainer owns.

**Independent Test**: Configure the cache credentials as repository secrets, push a tag, then build the flake on a machine with a clean store pointed at the cache and confirm no compilation happens.

**Acceptance Scenarios**:

1. **Given** cache credentials are configured, **When** a tag is released, **Then** the tagged version's Nix outputs are present in the cache afterwards.
2. **Given** no cache credentials are configured, **When** a tag is released, **Then** the release still succeeds and the cache step is reported as skipped, not failed.

---

### Edge Cases

- Tag pushed for a commit that is not on the default branch: release still builds from the tag, never from the branch head.
- Re-running the automation for an existing tag (after a fix): the release must not collect duplicate assets, and a partially uploaded release must be repairable by re-running.
- Two tags pushed within minutes: each release is independent, no shared mutable state between them.
- A tool that cannot build for one of the requested platforms: the release as a whole fails loudly rather than silently shipping a smaller asset set.
- Tag name that is not a plain version (pre-release suffix, branch-like name): the version reported by the binary must still match the tag exactly.
- Windows asset unpacked by a user: the archive must not rely on POSIX-only tooling to unpack.
- Cache credentials present but the cache is unreachable: the release must not be lost because of the cache; the failure is reported as a warning at most.
- Workspace with no network access to the module proxy at build time: reported as a clear build failure, not a hang.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST build one executable per tool (jmdb, jget, jmmail, jconf) for every supported platform combination from a repository tag.
- **FR-002**: Supported platform combinations MUST be: Linux amd64, Linux arm64, macOS amd64, macOS arm64, Windows amd64.
- **FR-003**: Every built executable MUST report the tag name as its version through the tool's existing `version` output, and no executable may report an empty or placeholder version.
- **FR-004**: The system MUST publish a published (not draft) release for the tag, with one archive per tool and platform attached as a downloadable asset.
- **FR-005**: Archive names MUST encode tool, version, operating system and architecture, so two assets are never ambiguous.
- **FR-006**: The release MUST include a checksums file covering every attached archive, in a format a downloader can verify with standard tooling.
- **FR-007**: The release body MUST name what the release contains and how to run an unpacked binary on each operating system.
- **FR-008**: The system MUST run the repository's unit test gate and lint gate for the tagged commit before publishing, and MUST NOT publish when either fails.
- **FR-009**: The system MUST be idempotent per tag: re-running it for an existing tag leaves exactly one asset per name and completes the release if assets were missing.
- **FR-010**: The system MUST verify, before publishing, that each built executable runs and reports the expected version on a platform it can execute on.
- **FR-011**: The system MUST run the same build and test gates for pull requests targeting the default branch, without publishing anything.
- **FR-012**: The system MUST be defined entirely inside this repository and depend only on the public GitHub platform and public module sources; it MUST NOT require the primary self-hosted remote's CI.
- **FR-013**: The system MUST optionally push the tagged version's Nix build outputs to a Nix binary cache when cache credentials are available, and MUST skip that push without failing when they are not.
- **FR-014**: The system MUST NOT require any code-signing, notarization or store-account credential to produce the release.
- **FR-015**: Every jget asset MUST be built with the native YARA-X signature engine enabled, so no shipped binary falls back to the weaker literal-rule scanner.
- **FR-016**: On Windows, the jget archive MUST contain everything the executable needs at run time, so it starts on a machine without the engine installed.
- **FR-017**: The engine version bundled into a jget asset MUST be the version its build expects; a mismatch MUST fail the build rather than ship.
- **FR-018**: The agent-facing contract of every tool (exit codes, output formats, skill path) MUST be unchanged by the way a binary was built.

### Key Entities

- **Release tag**: the version label a human creates; carries the version string every binary must report and every asset name must embed.
- **Release asset**: one archive, identified by tool, version, operating system, architecture; carries a digest that the checksums file repeats.
- **Checksums file**: the digest list for one release tag.
- **Release body**: the human-readable notes attached to the tag, including per-operating-system run instructions.
- **Cache push**: the record of which Nix outputs for a tagged version were accepted by the binary cache.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A maintainer publishes a complete release — 20 executables across the four tools and five platform combinations — by pushing one tag, with zero manual upload or build steps.
- **SC-002**: A release finishes within 30 minutes of the tag push on the default branch.
- **SC-003**: 100% of shipped executables report the tag as their version; zero report an empty or `unstable` version.
- **SC-004**: A person on any of the five supported platform combinations can go from the release page to a running binary in under 5 minutes, with no compiler installed.
- **SC-005**: Zero releases exist that are missing a tool or a platform combination; a broken build produces no release at all.
- **SC-006**: A re-run of the release automation for an existing tag leaves the release with the same asset count, with no duplicates.
- **SC-007**: When cache credentials are absent, the release still completes, and the skipped cache step is visible in the run summary.

## Assumptions

- The maintainer mirrors this repository to GitHub as a **public** repository whose default branch is `master`, and enables the platform's automated runs there; the primary self-hosted remote stays the source of truth for authoring.
- Tags are repository-wide version labels (one tag covers every tool), not per-tool tags.
- Tags are pushed together with the mirror, so the mirrored repository receives them.
- Archive format: `.tar.gz` for Linux and macOS, `.zip` for Windows; no installers, no package-manager formulas.
- Binaries are unsigned; users on macOS will need the documented quarantine workaround, which the release body states.
- The four tools keep their current executable names and their current `version` output contract.
- The Nix binary cache itself (hosting, keys, retention) is provisioned by the maintainer outside this feature; only the publishing side is in scope.
- Cache credentials arrive as repository secrets; the spec does not prescribe the provider.
- jget's native signature engine needs a platform-specific build toolchain per operating system; the release pipeline provisions it per platform rather than cross-compiling it.
- Windows arm64 is out of scope: the engine binding the project pins publishes no prebuilt Windows arm64 C API, and the comparison project (nab) also ships Windows x64 only.
- The pinned engine binding version stays as it is; version-bumping the engine is a separate change.

## Out of Scope

- Homebrew / Scoop / apt / AUR packaging.
- Code signing, notarization, Windows installer.
- Self-hosted CI changes on the primary remote.
- Docker image publication for jget's engine.
- Automatic version bumping or changelog generation.
- Windows arm64 assets.
- Building the engine from source on Windows; only the published Windows C API packaging is used.
