# Phase 1 Data Model: Tag-triggered binary releases and Nix cache publishing

The feature has no database. The entities below are the values the pipeline computes, validates and publishes; each validation rule traces to a functional requirement.

## ReleaseTag

The version label a human creates.

| Field | Type | Rules |
| --- | --- | --- |
| `raw` | string | The git tag as pushed, e.g. `v0.12.0` or `test/release-1`. Any string the platform accepts (FR-001). |
| `version` | string | Equals `raw` verbatim. Stamped into every binary (FR-003, SC-003). |
| `asset_version` | string | Filesystem-safe projection of `version`: `/` → `-`, everything outside `[A-Za-z0-9._-]` → `-`, no leading dot, never empty (FR-005). |
| `commit` | string | `git rev-parse HEAD^{commit}` of the triggering event; never the branch head (US1 edge case, R1). |

Validation: `version` must be non-empty and must not equal `unstable` or `dev` (SC-003). For pull requests there is no tag, so `version` is `pr-<number>-<short-commit>` and nothing is published.

## PlatformRow

One matrix row, materialised as JSON by the `meta` job.

| Field | Type | Rules |
| --- | --- | --- |
| `goos` | enum | `linux`, `darwin`, `windows`. |
| `goarch` | enum | `amd64`, `arm64`. |
| `runner` | string | `ubuntu-latest`, `ubuntu-24.04-arm`, `macos-15`, `macos-15-intel`, `windows-latest`. |
| `nix_system` | string or null | `x86_64-linux`, `aarch64-linux`, `aarch64-darwin`, or `null` for the two systems the flake does not declare. |
| `tag_only` | bool | `false` only for `linux/amd64`, the row that also runs `make test` and `make lint` (FR-011, R5). |

Validation: exactly five rows; `(goos, goarch)` unique; every row carries a runner label that exists (R1). The set is fixed, so a missing row is a `meta` failure, not a silently smaller release (SC-005).

## Tool

The four executables. Static data, embedded in the helper.

| Field | Type | Rules |
| --- | --- | --- |
| `name` | string | `jmdb`, `jget`, `jmmail`, `jconf`. |
| `cmd_path` | string | `./<name>/cmd/<name>`. |
| `ldflags` | string | See [contracts/version-cli.md](./contracts/version-cli.md). |
| `version_probe` | []string | Arguments that make the built binary print its version: `--version` for `jmdb`, `jmmail`, `jconf`; `version` for `jget`. |
| `needs_engine` | bool | `true` for `jget` only. |
| `runtime_files` | []string | Empty except `jget` on Windows, which also ships `yara_x_capi.dll` (FR-016). |

## ReleaseAsset

One archive attached to a release.

| Field | Type | Rules |
| --- | --- | --- |
| `tool` | string | From `Tool.name`. |
| `version` | string | `ReleaseTag.asset_version`. |
| `goos` | string | From `PlatformRow`. |
| `goarch` | string | From `PlatformRow`. |
| `name` | string | `<tool>-<version>-<goos>-<goarch>.tar.gz` for `linux`/`darwin`, `.zip` for `windows` (FR-005, R4). |
| `sha256` | string | 64 lowercase hex characters, computed locally before upload (FR-006). |
| `state` | enum | `absent` → `uploaded` as reported by the API. |

Relationships: one `ReleaseAsset` per (tool, platform row) — exactly 20 per tag. The name set is compared as a set before upload: a duplicate, an extra or a missing name is a failure (SC-005).

Uniqueness: `name` is unique within a `ReleaseTag`, which is what makes re-runs idempotent (FR-009).

## EnginePin

The signature engine build input, one per platform family.

| Field | Type | Rules |
| --- | --- | --- |
| `yara_tag` | string | `v<module version>` of `github.com/VirusTotal/yara-x/go`; `v1.16.0` today (FR-017). |
| `source_sha256` | string | `28c60e1e...bd823f` — upstream source tarball, used on the four Unix rows (R2, R9). |
| `windows_sha256` | string | `d9fff458...25ecc4` — upstream Windows C API zip (R3, R9). |
| `linkage` | enum | `static` on Unix (prefix keeps only `libyara_x_capi.a`, `CGO_LDFLAGS` carries the system libraries), `dynamic` on Windows (import library plus shipped DLL). |

Validation: both digests live in `scripts/release/yara-x.lock`; the workflow verifies the downloaded bytes against the lock before use, and the lock is updated in the commit that bumps the Go binding.

## ChecksumFile

| Field | Type | Rules |
| --- | --- | --- |
| `name` | string | `checksums-sha256.txt`. |
| `lines` | ordered list | `<sha256><two spaces><asset name>`, sorted with `LC_ALL=C sort -k2` (FR-006, R4). |
| `coverage` | invariant | Exactly the 20 archive names of the tag, no more, no fewer. |

## ReleaseRecord

The release object and its lifecycle.

| State | Meaning | Allowed transitions |
| --- | --- | --- |
| `absent` | no release for the tag | → `draft` |
| `draft` | created, invisible to anonymous users, assets being uploaded and repaired | → `draft` (re-run, repair), → `verified` |
| `verified` | server reports 20 archives plus the checksum file, all `uploaded`, digests match | → `published` |
| `published` | `draft: false` with the body attached | terminal for this tag; a re-run re-enters `verified` and skips the flip |

Rules: `published` is only reachable from `verified` (FR-004, FR-009, SC-006). A failure at any earlier state leaves `draft`, never a public partial release (SC-005).

## ReleaseBody

| Field | Rules |
| --- | --- |
| `title` | The tag name. |
| `summary` | What shipped: four tools, five platforms, engine version and linkage (FR-007, FR-013 note). |
| `install` | Per-OS run instructions, including the macOS quarantine command and the reminder that the Windows `jget` archive carries the engine DLL beside the executable. |
| `verification` | `sha256sum -c checksums-sha256.txt` (or `shasum -a 256 -c` on macOS). |
| `assets` | Generated table of the 20 file names. |

## CachePush

| Field | Rules |
| --- | --- |
| `nix_system` | One of the three systems in `PlatformRow.nix_system`; the two Nix-less rows are skipped. |
| `paths` | Exactly the four `nix build --no-link --print-out-paths` results for `.#jmdb .#jget .#jmmail .#jconf`. |
| `credential` | `vars.CACHIX_CACHE_NAME` + `secrets.CACHIX_AUTH_TOKEN`; absence yields `skipped`, not failure (FR-014, R7). |
| `status` | `pushed`, `skipped`, or `warning` with the failing system named and no credential echoed. |
