# Acceptance record: source references, Vault and safe logging

**Date**: 2026-12-14
**Scope**: T032 / TD014; TD001–TD021 implementation, logging, custom CA and version stamping.
**Status**: US6 / T034–T045 implemented and verified at code checkpoint `1ae6fbf`; final read-only review: ship. Owner option B and the llms.txt contract index are implemented. The records below remain historical; the following section is the current evidence. Live Vault and native Windows remain unverified.

## US6 current evidence — publication safeguards

**Approved design**: `1fe1072`; source baseline `a0c3e79`; final code checkpoint `1ae6fbf`.
No external service, real credential, browser profile or production config was used.

| Regression | Before fix | After fix |
|------------|------------|-----------|
| Vault default/named report tokens, immutable snapshot and both wrappers | Three approved cases fail, exit 1 | Targeted tests and CLI suite exit 0 |
| Vault private URL components on transport/read/HTTP/malformed failure | Privacy assertions fail, exit 1; 404 remains Config 3 | Reference suite exit 0; origin/context/code preserved |
| Forced browser selected credential failures | Four cases render instead of returning Config 3 / Upstream 13, exit 1 | Zero factory/render calls on error; no-cookie success passes |
| B source/status and preselected metadata | Shared metadata and CLI source-selection assertions fail, exit 1 | Shared status/configcmd and CLI suites exit 0 |
| Scoped implicit GitHub ambiguity, found by review | Two additional cases fail, exit 1 | Full declarations feed selection; only report rows are filtered; tests exit 0 |
| Version versus verbosity | Existing flag behavior already correct | Four-tool tests plus new jmmail regression exit 0 |

Tests were written and reviewed before defect fixes; failures print no canary values.
The implicit-host review finding was fixed through its own RED/GREEN sequence. Final
review of `1ae6fbf` returned **ship**, with no remaining findings.

| Final gate, rerun after the review fix | Result |
|--------------------------------------|--------|
| `nix develop -c make lint` | 0, zero issues |
| `nix develop -c make test` | 0, full offline unit suite |
| `go test -race` for ref/secret/configcmd/jget CLI/jmmail CLI in dev shell | 0, five packages |
| `go test ./lib/ref ./lib/secret ./lib/configcmd -cover -count=1` | 0; 92.4%, 90.5%, 91.6% |
| `nix build --no-link .#jmdb .#jget .#jmmail .#jconf` | 0, all four binaries version-checked by package recipe |
| Seven-package Windows `GOOS=windows CGO_ENABLED=0 go test -exec=true ...` | 0, compilation only |
| Gitleaks 8.30.1, default rules, full redaction, outgoing source/docs/config history | 0 findings; repeated at documentation checkpoint `24ae07c` over 39 outgoing commits |

No dependency/vendor hash, TLS/CA security policy or source order for other tools changed.
Nix emitted an ignored SQLite evaluation-cache contention warning; all recorded gates
returned 0. No claim is made for native Windows, live Vault or protected credential-file
categories omitted from the history scan. Remote refs were not fetched and no push ran.

The cleanup wrapper path is absent (exit 127); the main prerequisite script, manual
skill workflow and fresh independent review supplied the cleanup checks. No outstanding
cleanup debt remains for US6. Artifact prose follows the project's English technical-doc
rule; feature flag remains none, not a new unimplemented flag requirement.

## Historical observed command results

A disposable jconf binary, temporary owner-only synthetic configs and an empty keyring
executable directory produced these results after the final code changes. Assertions
checked both streams for synthetic resolved credentials and the Vault token.

| Scenario | Expected | Observed | Additional assertion |
| --- | --- | --- | --- |
| Trusted config show | 0 | 0 | Credential is `<masked>` |
| Required env reference present | 0 | 0 | Source is `selected`, value absent |
| Required env reference missing | 3 | 3 | Source is `unavailable` |
| Malformed credential reference | 3 | 3 | Config key named; no fallback or raw value |
| Required untrusted auth report | 3 | 3 | `not applicable (untrusted config)` |
| Untrusted credential-needing command | 3 | 3 | Refusal on stderr before source I/O |
| Vault connection refused | 13 | 13 | Empty stdout, backend/path diagnostic, bounded return |

## Final gates

Commands ran inside `nix develop` unless stated otherwise.

| Gate | Observed result |
| --- | --- |
| `make lint` | Exit 0; `gofmt`, `go vet`, golangci-lint; 0 issues |
| `make test` | Exit 0; complete default suite, live DB variables blanked |
| Scoped `go test -race ... -count=1` | Exit 0; all 13 packages below |
| Changed non-wiring package coverage | Exit 0; every package at least 80% |
| `nix build .#jmdb` | Exit 0; no dependency or vendor hash change |
| Reviewer | Ship; no remaining security/correctness blocker in reviewed changes |

Race packages: `lib/log`, `lib/ref`, `lib/configcmd`, jget `cli/client/fetch`, jconf
`cli/confluence`, jmdb `cli/driver`, jmmail `cli/mailbox/ews/mailbox/imap`.
The jget concurrent-context regressions also passed ten race-detector repetitions.

Nix emitted this non-fatal evaluation-cache warning during the parallel build; the
build still returned 0:

```text
error (ignored): SQLite database '/home/kron/.cache/nix/eval-cache-v6/3d63cb15c65431b61ea62cb6bbf596b39f53ef76b6309836dfc4e982b5f47ee7.sqlite' is busy
```

## Offline regression coverage

| Changed non-wiring package | Final coverage |
| --- | --- |
| `lib/log` | 82.4% |
| `lib/ref` | 92.0% |
| `lib/secret` | 89.9% |
| `lib/configcmd` | 91.6% |
| `jmdb/internal/store` | 82.5% |
| `jmdb/internal/driver` | 92.4% |
| `jget/internal/client` | 88.1% |
| `jget/internal/fetch` | 89.4% |
| `jconf/internal/config` | 86.3% |
| `jconf/internal/confluence` | 83.4% |
| `jmmail/internal/config` | 89.4% |
| `jmmail/internal/mailbox/ews` | 88.5% |
| `jmmail/internal/mailbox/imap` | 85.8% |

The scripted SQL connector proves PG/CH row mapping, statement/argument selection and
error handling offline. It does not replace live-server SQL/read-only compatibility tests.

Matching grammar and client filters executed and returned 0:

```sh
go test ./lib/ref ./lib/configcmd -run 'Test(Reference|Validate|Parse|Show)' -v -count=1
go test ./lib/ref -run 'Test(ReadVault|NamedBackend)' -v -count=1
go test ./jmdb/internal/cli ./jget/internal/cli ./jmmail/internal/cli ./jconf/internal/cli ./lib/configcmd ./lib/ref -run 'Test(ReferenceCommands|NamedBackends|NamedBackendUnknown|LiteralWithUnreachable)' -count=1
```

Counters prove no-I/O claims. Regressions cover origin-trusted env selection, Confluence
inventory, per-host cached success/failure, immutable concurrent snapshots, public escape
handling, safe malformed-value diagnostics and non-empty Vault-token config fallback.

Logging tests use unregistered canaries in URLs, SQL, errors and private bodies. Events
and levels remain, while origins/byte counts/statuses replace private content. Logger
copies serialize writes; scrubbing precedes truncation. Default color does not depend on
a terminal; explicit jget color remains available. Legacy EWS debug uses safe stderr
trace metadata, not SDK stdout wire dumps. Default stdout and env/flag verbosity parity
remain covered.

## TD019 / TD020 follow-up verification

Current `make lint` and `make test` returned 0; lint reported 0 issues. Race tests passed
for `lib/ref` and all four affected adapters. Current coverage is 92.0% for `lib/ref`,
82.5% for store, 86.3% for jconf config, 89.4% for jmmail config and 85.1% for jget CLI
(wiring exempt). Other table entries retain their earlier verified measurements.

Local TLS fixtures exercise private-CA success, system distrust, wrong roots/hostname,
missing/invalid/oversize/unsafe files, default/named selection, no-read guards, deadlines,
redirect refusal and global transport isolation. Both inherited TLS dialers reproduced
token transfer before the fix; afterward hook calls, requests and token transfers stay
zero with Upstream 13. Synthetic metadata tests reject a foreign UID without root/skip.

`nix build --no-link --print-out-paths .#jmdb .#jmmail .#jconf .#jget` returned 0. Every
post-install assertion compared exact version output with package metadata. Runtime smoke
checks used an empty working directory and clean environment so no user config was read:

```text
jmdb version a1cd521-dirty
jmmail version a1cd521-dirty
jconf version a1cd521-dirty
jget version a1cd521-dirty
```

These record the tested build's revision; later commits naturally produce another stamp.
Windows cross-compilation of the five affected packages passed using `-exec=true`; that
is compile evidence only, not execution of Windows tests. The final reviewer approved
both fixes after TLS-hook, ownership-test and documentation corrections.

## Manual and platform limits

The earlier integration smoke with both live variables empty returned 0 and explicitly
**SKIPPED** `TestVaultLive`. This follow-up did not run a real Vault or the live suite;
the owner will verify it manually. See [vault-live.md](vault-live.md) for secure opt-in.

Unix CA files must be current-owner, owner-only regular non-symlink bundles up to 1 MiB;
relative paths use cwd. Owner-approved TD021 allows Windows explicit CA files without
UID/ACL checks, retaining regular-file, PEM, size and TLS validation. The operator must
prevent replacement; a substituted CA can enable Vault token interception. System roots
remain unchanged. No Windows runtime or live-server compatibility is claimed.
There are no open TD019/TD020 decisions; [tech-debt-report.md](tech-debt-report.md) records
the resolutions without treating manual checks as passing evidence.

## TD021: owner-approved Windows explicit-file trust

Windows now opens the explicitly configured CA without UID/ACL verification, validates a
regular readable file and retains the shared 1 MiB/PEM checks. Unix ownership/mode checks
and trusted selected-backend guards remain unchanged. The generic invalid-file diagnostic
no longer claims that Windows verifies ownership. Common private-CA/hostname/dialer/global
isolation tests now compile on both platforms; Windows-specific tests cover public PEM
loading and missing/directory/device rejection.

Current `make lint` and `make test` returned 0; lint reported 0 issues. `go test -race -cover
./lib/ref -count=1` returned 0 with 92.0%. Windows vet and five-package cross-compilation
using `-exec=true` passed. The implementation worker also ran Windows-targeted lint.
The final reviewer approved the policy amendment. These are native and compile checks,
not Windows runtime results. No real Vault, Windows runtime or new Nix-build result is
claimed for TD021; the earlier four-package Nix record remains the TD020 checkpoint.
