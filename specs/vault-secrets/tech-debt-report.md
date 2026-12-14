# Tech Debt Resolution: source references and Vault

**Updated**: 2026-12-14
**Feature**: `specs/vault-secrets`
**Status**: TD019–TD021 and US6 / T034–T045 resolved after owner approval, implementation and review. Earlier validation below remains historical; current evidence uses code checkpoint `1ae6fbf`.

## US6 cleanup outcome

Final independent code review returned ship after correcting implicit GitHub ambiguity in
inventory. The complete declaration set feeds selection; report-only filtering cannot
change runtime priority. No new debt, debug artifacts, disabled tests or secret-bearing
output was found. Approved RED/GREEN cases and full post-correction gates are recorded
in [acceptance](acceptance.md). The extension cleanup wrapper was missing (exit 127);
the main prerequisite script plus manual skill checks and independent review completed
the gate. Native Windows, real Vault and protected credential-file scans remain explicit
limits, not unresolved code findings. No source was changed by cleanup.

## TD019 / ISSUE-001: custom CA contract

The owner chose implementation, not removal of the contract. All four adapters now
carry backend-local `ca_file` into `lib/ref`; named backends do not inherit another
backend's file. Relative literal paths use the process working directory.

Unix opens the final component with no-follow/nonblocking flags, checks descriptor
metadata for a regular current-owner/owner-only file, and reads at most 1 MiB. Symlinks,
FIFOs, unsafe permissions, foreign ownership and invalid PEM fail with Config 3.
Diagnostics do not disclose the file contents or sensitive path strings.

The selected trusted credential lookup adds public PEM certificates to system roots
in a private HTTP transport. Global transports/root pools stay unchanged. Hostname
verification remains enabled and both inherited TLS dialers are cleared, closing a
bypass found by review. Deadlines, redirect refusal and idle cleanup remain intact.
Reports, literals, untrusted references and unselected backends do not read the file.

Local TLS and adapter regressions pass. Both TLS-dialer bypasses failed before the fix;
afterward they transfer no token and receive no HTTP request. Synthetic `Stat_t` tests
exercise current/foreign UID checks without root or skipped tests.

**TD021 policy amendment**: The owner explicitly approved trusting Windows `ca_file`
without UID/ACL verification. It still requires a readable regular file, valid PEM and
at most 1 MiB. Unix checks remain unchanged. The operator must prevent file replacement:
a substituted CA can enable Vault token interception. Cross-compilation is not Windows
runtime evidence; no Windows execution or real Vault validation is claimed.

## TD020: packaged version stamp

The previous `jmdb version dev` result came from missing linker flags. jmdb and jmmail
now stamp their existing `cli.Version`; jconf/jget wiring and jget engine identity remain
unchanged. The shared recipe compares the exact `--version` line with package metadata
during installation and fails on a wrong stamp or command failure.

All four integrated Git-flake builds returned 0. Clean-environment runtime checks all
reported `a1cd521-dirty`, the tested build's revision; neither `dev` nor `unstable` appeared.
CLI flags, dependencies and the vendor hash did not change. Later revisions naturally
stamp their own metadata rather than this historical verification hash.

## Validation and operator handoff

- Final review: ship; prior TLS-hook, ownership-test and documentation findings closed.
- `make lint` / `make test`: exit 0; lint 0 issues.
- Changed reference/adapter race tests: exit 0.
- `lib/ref` coverage: 92.0%; all changed non-wiring packages remain above 80%.
- All four Nix builds and exact runtime version checks: exit 0.
- Live Vault: left for the owner's manual verification, as requested.

## Cross-references

- [Specification](spec.md), [plan](plan.md), [config contract](contracts/config-surface.md).
- [Tasks](tasks.md), [acceptance evidence](acceptance.md), [review](review.md).
- [Offline/manual QA](testing.md), [live fixture guide](vault-live.md).
