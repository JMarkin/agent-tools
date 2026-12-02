# Quickstart: validate the release pipeline end to end

Prerequisites: a **public** GitHub mirror of this repository with Actions enabled and default branch `master`, push rights to it, `gh` authenticated against it (`gh auth status`), and a throwaway tag you are willing to publish. Local checks also need the dev shell (`nix develop`).

Scenario 1 is the only one that touches the internet; run it on a scratch tag (`v0.0.0-rc.1`) first.

## 0. Local gate before pushing anything

```bash
nix develop -c make lint
nix develop -c make test
nix develop -c go test ./scripts/release/... -count=1 -v
```

Expected: all green. `make test` stays hermetic (live suites skip on their empty variables) and now also runs the release helper's tests.

Validate the local pieces of the pipeline without GitHub:

```bash
# kitesurf triple parsed from the nix file, never "unknown"
go run ./scripts/release kitesurf --file jget/nix/kitesurf-image.nix
# → imageDigest sha256:…, version …, ref ghcr.io/cloudflare/kitesurf@sha256:…

# version → filesystem-safe asset version
go run ./scripts/release asset-version --version 'test/release-1'   # → test-release-1

# the expected 20 asset names
go run ./scripts/release names --version v0.0.0-rc.1 | wc -l         # → 20
```

## 1. Pull-request gate (no publishing)

Open a pull request against `master` with a harmless commit.

Expected:

- one `build` row runs (`linux/amd64`) entirely inside the flake devShell: `make test`, `make lint`, then the four archives built and smoke-tested;
- no engine provisioning step on that row (the devShell supplies the engine), no `dist-*` artifact, no `publish`, no `nix-cache` job;
- breaking a unit test turns the run red and names the failing package; breaking the archive layout or the version stamping turns it red in the smoke step.

## 2. Release a scratch tag

```bash
git tag v0.0.0-rc.1
git push origin v0.0.0-rc.1          # mirror carries the tag
gh run watch
```

Expected, in order:

1. `meta` prints `version=v0.0.0-rc.1`, `yara_tag=v1.16.0`, a kitesurf ref and a five-row matrix.
2. Five `build` rows succeed; each uploads `dist-<goos>-<goarch>` with four archives. Cold run pays the uncached Rust engine build on four rows.
3. `publish` creates a **draft**, uploads, verifies, then flips it public.

Then:

```bash
gh release view v0.0.0-rc.1 --json assets --jq '.assets[].name' | wc -l   # → 21
gh release download v0.0.0-rc.1 -p checksums-sha256.txt
gh release download v0.0.0-rc.1
sha256sum -c checksums-sha256.txt --ignore-missing                        # all OK
```

## 3. Prove the shipped bytes work

On each machine you have (or the same runner image):

```bash
tar xzf jget-v0.0.0-rc.1-darwin-arm64.tar.gz
cd /tmp && /path/to/jget/bin/jget version          # → jget v0.0.0-rc.1
```

Windows:

```powershell
Expand-Archive jget-v0.0.0-rc.1-windows-amd64.zip -DestinationPath .
.\jget\bin\jget.exe --version                      # other tools
.\jget\bin\jget.exe version                        # jget, DLL must sit beside it
```

Check the whole line, not a substring — `dev`, `unstable` or an appended suffix is a failure. For `jget`, the engine must be present: `jget doctor` names the YARA-X version rather than reporting a degraded guard. `go version -m <binary>` shows the pinned binding and `CGO_ENABLED=1`.

## 4. Idempotency and partial failure

1. Delete one asset in the still-draft state, or fail one matrix row: rerun failed jobs. Expected: the draft completes, then publishes, still with exactly 21 assets.
2. Rerun the whole workflow for the published tag. Expected: no duplicate assets, no asset lost, same asset IDs, release body unchanged.
3. Fail one row deliberately (for example a bad `yara_tag` in the lock). Expected: no public release; a repairable draft at most; the failing row names the reason; no `CGO_ENABLED=0` fallback anywhere in the logs.

## 5. Nix cache job

```bash
gh secret list | grep CACHIX          # is a token configured?
```

- Without `CACHIX_AUTH_TOKEN`: the `nix-cache` job records `skipped`, the run stays green, and the release is unaffected.
- With a token: the job builds the four packages on the three flake systems and pushes exactly those four paths. Verify from a clean store:

```bash
nix build --no-link .#jget .#jmdb .#jmmail .#jconf   # no compilation, downloads only
```

- Cache server unreachable: a `::warning::` naming the system, release still published.

## 6. Regressions this feature must not introduce

```bash
nix develop -c make lint && nix develop -c make test
nix build .#jmdb .#jget .#jmmail .#jconf
nix develop -c jget version          # unchanged output shape, stamped by nix ldflags
```

The Nix builds keep their own version stamping (`self.shortRev`); the workflow does not override it, so a flake user and a release downloader get different strings on purpose.
