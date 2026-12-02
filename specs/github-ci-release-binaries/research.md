# Phase 0 Research: Tag-triggered binary releases and Nix cache publishing

Each decision below answers one unknown from the plan's Technical Context. Verified facts carry the source that produced them.

## R1 — Build on native runners, never cross-compile cgo

**Decision**: One matrix row per target, each on a runner of that exact OS/arch:

| GOOS/GOARCH | Runner | When | Nix system |
| --- | --- | --- | --- |
| linux/amd64 | `ubuntu-latest` | PR and tag | `x86_64-linux` |
| linux/arm64 | `ubuntu-24.04-arm` | tag | `aarch64-linux` |

Arm64 hosted runners are generally available for **public** repositories (the mirror is public), so this row needs no paid tier.
| darwin/arm64 | `macos-15` | tag | `aarch64-darwin` |
| darwin/amd64 | `macos-15-intel` | tag | none (flake has no `x86_64-darwin`) |
| windows/amd64 | `windows-latest` | tag | none |

**Rationale**: cgo needs target headers, a target linker and a target runtime for the signature engine. Cross-compiling three pure-Go tools is trivial, but `jget` would need a target C toolchain plus a per-target Rust build of the engine. A native runner also lets every row run its own smoke test, which is the only way to prove the shipped bytes work.

**Alternatives rejected**: cross-compiling `jget` from Linux (needs yara-x cross builds for darwin and mingw, and no native smoke); building only on Linux and shipping a "best effort" set (violates FR-001/FR-002).

Sources: `https://github.com/actions/runner-images#available-images`, `https://docs.github.com/en/actions/reference/runners/github-hosted-runners`, `https://github.blog/changelog/2025-08-07-arm64-hosted-runners-for-public-repositories-are-now-generally-available/`.

## R2 — Signature engine: build the pinned C API from source on Unix

**Decision**: On the four Unix rows, build only the engine C API from the pinned upstream source, then link `jget` statically against it.

```
YARA_TAG=v1.16.0   # equals the version of github.com/VirusTotal/yara-x/go in go.mod
curl -fLSs https://github.com/VirusTotal/yara-x/archive/refs/tags/$YARA_TAG.tar.gz
sha256 check against scripts/release/yara-x.lock, then extract
cargo install cargo-c --version 0.10.19 --locked      # only if absent
cargo cinstall --locked --release -p yara-x-capi --prefix <prefix> --libdir <prefix>/lib
```

`<prefix>` then supplies `include/yara_x.h`, `lib/libyara_x_capi.a` and `lib/pkgconfig/yara_x_capi.pc`, so the existing `#cgo pkg-config: yara_x_capi` line works unchanged. The recipe must then (a) delete the shared engine from the prefix, otherwise `-lyara_x_capi` links the `.so` and the archive has to ship it, and (b) export `CGO_LDFLAGS` with the system libraries the archive needs after it on the link line (`-lm -ldl -lpthread -lrt -lutil` on Linux, `-lm` on macOS). Every consumer — tests, lint, build — inherits that one list, so nothing else hardcodes it. Verified locally: with the `.so` removed the resulting binary has no `libyara_x_capi` entry in `readelf -d`.

**Rationale**: The engine version must match the Go binding the module pins (FR-017). Homebrew's `yara-x` is 1.25.0 while the module pins `v1.16.0`, and Homebrew publishes no Intel macOS bottle at all (`https://formulae.brew.sh/api/formula/yara-x.json`). Upstream ships C API archives only for Windows, so Unix must build it. One recipe for four rows beats four different sources.

**Alternatives rejected**: `brew install yara-x` (version mismatch on every row, source build on Intel macOS anyway); `nix build nixpkgs#yara-x` (nixpkgs ships 1.24.0; the flake has no `x86_64-darwin` system; and a `result/bin/jget` would keep a store interpreter and closure); committing prebuilt C API binaries per platform (supply-chain surface, needs its own update ritual).

**Cost**: cold Rust build (~5–10 min per row). Mitigated by caching `<prefix>` under a key of `YARA_TAG` + runner OS + arch.

## R3 — Windows: upstream prebuilt C API zip, import library from the shipped `.def`

**Decision**: On `windows-latest`, download `yara-x-capi-v1.16.0-x86_64-pc-windows-msvc.zip` from the upstream release, verify its SHA-256 from the lock file, and lay out exactly one each of `yara_x.h`, `yara_x_capi.dll`, `yara_x_capi.def` under `C:/ci/yara/{include,lib,bin}`. Then:

```
/c/mingw64/bin/dlltool.exe -m i386:x86-64 -D yara_x_capi.dll \
  -d C:/ci/yara/lib/yara_x_capi.def -l C:/ci/yara/lib/libyara_x_capi.dll.a
```

plus a hand-written `C:/ci/yara/lib/pkgconfig/yara_x_capi.pc` (`Version: 1.16.0`, `Cflags: -IC:/ci/yara/include`, `Libs: -LC:/ci/yara/lib -lyara_x_capi`), with `PKG_CONFIG_LIBDIR` pointing at it and `CC=C:/mingw64/bin/gcc.exe`. The archive ships `yara_x_capi.dll` next to `jget.exe`.

**Rationale**: The zip ships an MSVC import library, which GNU `ld` does not consume reliably; `dlltool` plus the shipped `.def` builds a MinGW import library from declared exports without guessing. mingw-w64 gcc is preinstalled at `C:\mingw64`; `gendef` availability on that image is unverified, `dlltool` is part of the same binutils. Windows links the engine dynamically, so it never uses the Unix link recipe.

**Alternatives rejected**: building the engine from source with Rust MSVC on Windows (the resulting MSVC static/import libs do not link with Go's mingw gcc); `CGO_ENABLED=0` for Windows (violates FR-015: the weaker literal scanner would ship); `gendef` (unverified on the image, and unnecessary when a `.def` is published).

Sources: `https://github.com/VirusTotal/yara-x/blob/main/.github/workflows/release.yaml`, `https://github.com/actions/runner-images/blob/main/images/windows/scripts/build/Install-Mingw64.ps1`.

## R4 — Publish through the API in draft → verify → publish order

**Decision**: A single `publish` job uses `gh api`. It resolves the expected set of 20 archive names, unions the per-row artifacts, writes `checksums-sha256.txt`, creates (or resumes) a **draft** release, uploads only missing assets, re-reads the release from the server to confirm 20 archives plus the checksum file are `uploaded` with matching digests, and only then flips `draft: false` with the prepared body.

**Rationale**: The release is either invisible or complete. `softprops/action-gh-release` defaults to `overwrite_files: true`, and `gh release upload --clobber` deletes the existing asset before the new one lands — both can destroy a working asset on a failed re-run (SC-006). Draft-first also makes "re-run the failed jobs" safe.

**Alternatives rejected**: per-matrix-row uploads (parallel publishers race on the same release); `gh release upload --clobber` (documented data loss on failure); publish-then-repair (users can see a partial release).

Sources: `https://github.com/softprops/action-gh-release/blob/master/README.md`, `https://cli.github.com/manual/gh_release_upload`.

## R5 — One workflow file, matrix produced by a `meta` job

**Decision**: Everything lives in `.github/workflows/ci-release.yml`: triggers `pull_request` (branches: `master`) and `push` (tags: `**`). `meta` resolves the commit, the version string, the engine tag, the kitesurf triple and the matrix JSON; `build` consumes it with `fromJSON`; `publish` runs only for tags; `nix-cache` runs for tags on the three flake systems.

**Rationale**: The PR gate and the release gate share one build definition, so a PR cannot pass with a build the release would reject. A reusable workflow or composite action would add an interface with exactly one caller.

**Alternatives rejected**: separate `ci.yml` + `release.yml` (two copies of the same steps drift); `pull_request_target` (runs untrusted code with a write token).

## R6 — Version stamping per tool, plus the minimum CLI gap

**Decision**: Stamp one `-ldflags` argument per tool, module path `M = git.jmarkin.ru/jmarkin/agent-tools`:

| Tool | ldflags | Verified with |
| --- | --- | --- |
| `jmdb` | `-X $M/jmdb/internal/cli.Version=$VERSION` (variable added) | `jmdb --version` |
| `jmmail` | `-X $M/jmmail/internal/cli.Version=$VERSION` | `jmmail --version` |
| `jconf` | `-X $M/jconf/internal/cli.version=$VERSION` | `jconf --version` |
| `jget` | `-X $M/jget/internal/cli.version=$VERSION` + `kitesurfDigest`, `kitesurfVersion`, `kitesurfRef` | `jget version` |

Measured today: `jmmail --version` → `jmmail version dev`, `jconf --version` → `jconf version dev`, `jget version` → `jget dev`, `jmdb version` → `unknown command "version" for "jmdb"`. Only `jmdb` lacks version reporting entirely; it gains a `Version` variable and cobra's `Version` field, which yields `jmdb --version` without a new subcommand. No existing flag, output or exit code changes.

The kitesurf triple comes from `jget/nix/kitesurf-image.nix` without Nix: match one `^imageName|imageDigest|version = "…";$` line per key, require `imageDigest` to be `sha256:[0-9a-f]{64}`, require the literal `ref = "${imageName}@${imageDigest}";` expression and compute the ref. A missing key, a duplicate or a rewritten `ref` fails `meta` instead of stamping `unknown`.

**Rationale**: FR-003 and SC-003 need a uniform, checkable version string; the parsing is the only part with logic worth a Go test, so it lives in `scripts/release` as a small `main` package with a test file (`go test ./scripts/release/...` joins `make test` automatically).

**Alternatives rejected**: adding a `version` subcommand to all four tools (touches three agent contracts for no new capability); `nix eval` to read the kitesurf values (needs Nix on every row, including Windows).

## R7 — Nix cache publishing is optional and never blocks the release

**Decision**: A `nix-cache` job on the three flake systems installs Nix with `cachix/install-nix-action@v32` and Cachix with `cachix/cachix-action@v17` (`skipPush: true`), then runs `nix build --no-link --print-out-paths .#jmdb .#jget .#jmmail .#jconf` and pushes exactly those four paths with an explicit `cachix push`. Secret presence is computed in a step and exposed as a boolean; without it the job records `skipped` in the summary.

**Rationale**: An explicit push gives a known result for these four derivations, unlike a post-job background upload. The flake version stays whatever `self.shortRev` resolves to — overriding it to the tag would produce different derivations than a user gets from `nix build` on the same commit.

**Alternatives rejected**: attic (hosted server configuration the maintainer has not chosen); `DeterminateSystems/nix-installer-action` (macOS aarch64 only); failing the release when the cache is down (a convenience must not cost the deliverable).

Sources: `https://nix.dev/guides/recipes/continuous-integration-github-actions.html`, `https://github.com/cachix/cachix-action#readme`, `https://github.com/cachix/install-nix-action#readme`.

## R8 — Windows arm64 is not shipped

**Decision**: Windows assets are amd64 only.

**Rationale**: The pinned engine version publishes a Windows arm64 C API only from v1.24 onward, while the Go binding pins `v1.16.0`; an arm64 Windows row would force an engine bump plus an llvm-mingw arm64 toolchain that upstream's own Go binding never tests (its CI covers ubuntu and macos only, `https://github.com/VirusTotal/yara-x/blob/main/.github/workflows/golang.yaml`). The comparison project ships Windows x64 only.

**Alternatives rejected**: bumping the engine binding inside this feature (obvious follow-up, separate change with its own vendorHash churn); shipping an arm64 Windows `jget` without cgo (violates FR-015 for one asset).

## R9 — Pinned inputs live in one lock file

**Decision**: `scripts/release/yara-x.lock` holds `YARA_TAG`, the SHA-256 of the upstream source tarball and the SHA-256 of the Windows C API zip, pinned to the version the Go binding requires. Verified now:

```
v1.16.0 source tarball      28c60e1e7f4e60d2fca648c92da3a617ae2da7841165c309d111ac7230bd823f
yara-x-capi Windows x86_64  d9fff45807f752333138b8959f16c0e68d6603f08e161f254cf1e95cf725ecc4
```

**Rationale**: A checksum taken from the artifact just downloaded proves nothing. Update the lock in the same commit that bumps `github.com/VirusTotal/yara-x/go`.

## R10 — Failure policy

**Decision**: Test failure, lint failure, wrong version string, wrong architecture, a native dependency outside the allow-list, or a checksum mismatch stops the run: no retry, no publish. Limited retries exist only for downloads and for idempotent API reads after a state re-check. A broken row leaves a repairable draft, never a public partial release.

**Rationale**: SC-005. A silent fallback (for example rebuilding `jget` with `CGO_ENABLED=0`) is the failure mode this feature must make impossible.
