# Contract: workflow jobs and their boundaries

File: `.github/workflows/ci-release.yml`. This is the only workflow.

## Triggers

```yaml
on:
  pull_request:
    branches: [master]
  push:
    tags: ['**']
```

No tag deletion handler, no `pull_request_target`, no schedule. `master` tracks the mirror's default branch; if the mirror picks another name, the filter changes and nothing else.

## Permissions

Top level: `permissions: contents: read`. Only `publish` restates `contents: write`. The `nix-cache` job adds nothing.

## Job graph

```text
meta (ubuntu-latest, no needs)
  ├─► build (5 rows, needs: meta) ─► publish (needs: [meta, build], tag only)
  └─► nix-cache (3 systems, needs: meta, tag only, cache credential optional)
```

## Job `meta` — resolve once

| Output | Type | Example | Rule |
| --- | --- | --- | --- |
| `commit` | string | `2b1f6b4…` | `git rev-parse HEAD^{commit}` of the event |
| `version` | string | `v0.12.0` | tag name verbatim; `pr-42-2b1f6b4` on pull requests |
| `asset_version` | string | `v0.12.0`, `test-release-1` | filesystem-safe projection of `version` |
| `yara_tag` | string | `v1.16.0` | from `scripts/release/yara-x.lock` |
| `kitesurf_ref` / `kitesurf_version` / `kitesurf_digest` | string | `ghcr.io/cloudflare/kitesurf@sha256:…` | parsed from `jget/nix/kitesurf-image.nix`, never `unknown` |
| `matrix` | JSON string | `{"include":[{…}, …]}` | five `PlatformRow` objects |

Failure: any missing or malformed field fails the job. `meta` uploads no artifact.

## Job `build` — one row per platform

`strategy.matrix: ${{ fromJSON(needs.meta.outputs.matrix) }}`, `fail-fast: false`.

| Input | Source |
| --- | --- |
| commit | checkout `ref: meta.commit` (exactly the tagged commit) |
| version, asset_version, yara_tag, kitesurf triple | `meta` outputs |
| runner, goos, goarch, tag_only | matrix row |

Steps, in order:

1. Checkout `meta.commit`, `actions/setup-go@v7` with `go-version-file: go.mod`.
2. Provision the engine — `scripts/release/yara-unix.sh` on Unix rows, `scripts/release/yara-windows.sh` on the Windows row (see [research.md](../research.md) R2, R3).
3. On `tag_only: false` rows only (i.e. `linux/amd64`): install Nix with `cachix/install-nix-action@v32`, then provision the pinned engine like every other row (the same script, so `PKG_CONFIG_LIBDIR` and `CGO_LDFLAGS` come from one place), and run `make test`, `make lint`, `build.sh` and `smoke.sh`. `golangci-lint` is taken from the pinned nixpkgs as a single binary on `PATH` rather than through `nix develop`, so the devShell's own `yara_x_capi.pc` never competes with the provisioned one. Packaging and the smoke allow-list are therefore exercised on every pull request, not only on a tag. No live suites.
4. `scripts/release/build.sh`: stamp ldflags, build the four tools, package the archives.
5. `scripts/release/smoke.sh`: unpack each archive into a fresh directory, run it from a different cwd, assert the whole version line, assert no unexpected native dependency.
6. Tag runs only: `actions/upload-artifact` named `dist-<goos>-<goarch>` (`if-no-files-found: error`, `overwrite: true`), containing exactly four archives.

Failure at any step fails the row and, through `needs`, blocks `publish`. There is no `continue-on-error` and no `CGO_ENABLED=0` fallback anywhere on this path.

## Job `publish` — single publisher, tag only

`needs: [meta, build]`, `runs-on: ubuntu-latest`, `permissions: contents: write`. Downloads all five `dist-*` artifacts into separate directories, runs `scripts/release/publish.sh`, which:

1. Builds the expected 20 names and compares sets and counts **before** merging directories.
2. Writes `checksums-sha256.txt` from the merged archive-only directory and self-verifies it.
3. Finds or creates a **draft** release for `meta.version`; uploads only missing assets; replaces an asset only while the release is still a draft.
4. Re-reads the release from the server: 20 archives plus the checksum file, every asset `uploaded`, remote digests equal to local ones (falls back to downloading and hashing when the API omits a digest).
5. Sends one `PATCH …/releases/{id}` with `draft: false` and the release body.

Never `gh release upload --clobber`, never `softprops/action-gh-release`. If the API answer is lost, re-read the release before retrying.

## Job `nix-cache` — optional, tag only

`needs: meta`, `runs-on` matrix over the three `nix_system` values that are not null.

| Input | Source | Absence behaviour |
| --- | --- | --- |
| cache name | `vars.CACHIX_CACHE_NAME` | job records `skipped`, run stays green |
| auth token | `secrets.CACHIX_AUTH_TOKEN` | job records `skipped`, token never printed |
| commit | `meta.commit` | — |

Steps: `cachix/install-nix-action@v32`, `cachix/cachix-action@v17` with `skipPush: true`, `nix build --no-link --print-out-paths .#jmdb .#jget .#jmmail .#jconf`, then an explicit `cachix push "$CACHE_NAME"` for those four paths. Secret presence is computed inside a step and exposed outward only as a boolean.

Failure policy: a Nix **build** failure fails this job and is reported; a cache **transport** failure is a `::warning::` naming the system, never a failed release, and never touches `publish`.

## Pull-request behaviour

Identical `meta` and `build` jobs with one row (`linux/amd64`) and no `dist` artifact, no `publish`, no `nix-cache`. The gate that guards a release is the gate a pull request passes.
