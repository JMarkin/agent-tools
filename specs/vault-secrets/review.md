# Review: source references, Vault and safe operation logs

**Branch**: `master`
**Date**: 2026-12-14
**Feature flag**: none (configuration-driven)
**Source baseline**: `fb950ab`; follow-ups include safe logging, TD019 custom CA and TD020 version stamping.

Sources: [spec](spec.md), [plan](plan.md), [tasks](tasks.md), [acceptance](acceptance.md),
[testing](testing.md), [remaining debt](tech-debt-report.md).

## US6 final review — T034–T045

**Code checkpoint**: `1ae6fbf` | **Final verdict**: ship | **Feature flag**: none.
The owner approved B and the root contract-index interpretation before implementation.
The earlier review below remains historical.

### Problem and solution

Five pre-publication findings exposed report tokens, raw failure URLs, forced-browser
fallback and status/runtime drift; the root guide also mislabeled verbosity as version.
The changes fix shared causes without new dependencies, source-order changes elsewhere
or relaxed TLS/CA checks.

### Changed code ranges

- `jget/internal/cli/config.go:363-389`: central default/named Vault-token redaction;
  clone the backend map so both report wrappers leave the original config intact.
- `lib/ref/vault.go:210-213`: format only the displayed address through `URLTarget`;
  preserve request URL, failure context and classification.
- `jget/internal/cli/fingerprint.go:74-98`: private forced-render factory seam and
  credentials before browser construction; return errors unchanged, without fallback.
- `jget/internal/cli/credentials.go:174-205`: reuse declaration selection independently
  of lazy runtime caching.
- `jget/internal/cli/codehost_inventory.go:13-95`: preserve the full declaration set for
  ambiguity/trust/selection while limiting report rows to the selected document. Explicit
  scope switches cannot borrow the already loaded document's authority. Losing kinds and
  overridden malformed tokens are not parsed or resolved.
- `lib/secret/status.go:35-76`: optional value-free preselection metadata; bypass probes,
  clear private input, and keep ordinary/ref behavior unchanged without preselection.
- `jmmail/internal/cli/version_test.go:9-31`: version/verbosity distinction without config.
- `llms.txt`, `jget/README.md`, `skills/jget/SKILL.md`: corrected flag and B contracts.

### Tests and review correction

Approved RED/GREEN regressions cover token masking/map immutability, safe errors,
source-failure codes with zero browser construction/rendering, exact source names,
legacy/vendor/ambiguous/untrusted selection and private metadata removal. Review found
an implicit-GitHub ambiguity error in the first inventory implementation; two added
regressions failed before the correction and pass afterward. Final independent review
at `1ae6fbf` found no remaining defect.

Full lint/unit, five-package race, four Nix packages and seven-package Windows compilation
returned 0 after that correction. Coverage: ref 92.4%, secret 90.5%, configcmd 91.6%.
See [acceptance](acceptance.md) for precise scope and historical separation. Native Windows,
live Vault and protected secret-file categories are not passing claims. No push ran.

## Problem and approach

The original feature already resolved references and read Vault. Follow-up review found
masking, trust, eager lookup, source reporting and concurrency gaps. The user also asked
to preserve the parallel logger work and complete operation logging across all four CLIs.
The fixes retain existing payloads and exit codes, share grammar/status/logging rules,
and add offline command-boundary and concurrency tests. No external dependency changed.

## Implementation map

| Area / tasks | Current code | Verified behavior |
| --- | --- | --- |
| Masking and grammar, TD001 | [lib/ref/parse.go:131-137](../../lib/ref/parse.go#L131-L137); [lib/configcmd/show.go:72-84](../../lib/configcmd/show.go#L72-L84) | Only valid whole references become metadata. Credential fields remain masked before metadata rendering. |
| Safe diagnostics and escapes, TD001/TD016 | [lib/ref/ref.go:41-56](../../lib/ref/ref.go#L41-L56) | Malformed raw credentials never enter public errors. De-escape literals once and preserve ordinary credential precedence through callers. |
| Vault defaults/fallback, TD004/TD017 | [lib/ref/vault.go:49-79](../../lib/ref/vault.go#L49-L79) | Normalize KV v2 before request/response; reject invalid versions before token lookup; retain a non-empty config token after keyring failure. |
| Offline source status, TD005/TD009 | [lib/ref/status.go:14-36](../../lib/ref/status.go#L14-L36); [lib/configcmd/auth.go:39-80](../../lib/configcmd/auth.go#L39-L80) | Inspect selected-document backend addresses. Preserve locked/unavailable/untrusted states without Vault token or HTTP calls. |
| Origin trust, TD002 | [credentials.go:355-392](../../jget/internal/cli/credentials.go#L355-L392) | A project host/name cannot acquire env tokens. Trusted authorization must match the same origin; compatibility-host selection preserves origin trust. |
| Lazy concurrent credentials, TD003 | [jget/internal/cli/credentials.go:439-473](../../jget/internal/cli/credentials.go#L439-L473) | Synchronize lookup/resolve/publication, cache both outcomes and return independent entry snapshots to workers. |
| Complete inventory, TD005 | [jget/internal/cli/config_commands.go:68-107](../../jget/internal/cli/config_commands.go#L68-L107) | Include Confluence instance tokens, validate raw values and preserve selected-document trust. |
| Shared safe logs, TD015 | [lib/log/log.go:112-130](../../lib/log/log.go#L112-L130); [lib/log/url.go:6-13](../../lib/log/url.go#L6-L13) | Serialize logger copies, scrub before truncation, log origins instead of private URL components. Preserve events and levels. |
| Legacy EWS debug, TD015 | [jmmail/internal/mailbox/ews/transport.go:32-44](../../jmmail/internal/mailbox/ews/transport.go#L32-L44) | Use sanitized stderr trace metadata instead of SDK stdout wire dumps. Keep private bodies and auth headers out. |

Other logging call sites cover jmdb execution, jget fetch/cache/browser/client decisions,
jconf requests and mail connection/sync paths. Transport and SQL events retain status,
size/count/timing metadata rather than bodies, queries or raw error text. Default logger
color is terminal-independent; jget's explicit color contract remains available.

## Test evidence

- Four CLI command-boundary suites guard masking, trust, literal behavior, local states
  and zero lookup/request counts. Named backend tests verify distinct/default answers.
- `review_regressions_test.go` proves env-origin trust, concurrent context, cached failure
  and instance inventory. Scoped race tests passed across 13 packages.
- Logger/transport/CLI tests use unregistered canaries in URL components, private bodies,
  SQL and errors. They require useful events while rejecting canaries in both streams.
- Offline scripted SQL tests validate expected statements/arguments, mapping and errors;
  they raised driver coverage from 53.1% to 92.4%. They do not prove live-server SQL behavior.
- Final `make lint`, `make test` and `nix build .#jmdb` returned 0. Every touched
  non-wiring package exceeds 80% coverage; exact results live in [acceptance.md](acceptance.md).
- Seven actual jconf cases returned **0, 0, 3, 3, 3, 3, 13** with no synthetic secrets
  in either stream. The optional Vault integration test explicitly **SKIPPED**.
- The reviewer approved the corrected causes and final URL/privacy changes. No live
  service or real credential was used for the offline acceptance run.

## Contracts and remaining work

`config show` masks credential references; non-secret fields retain reference text.
`auth status` names references. Vault `selected` means locally configured, not reachable
or authorized. Missing required sources return 3; optional missing sources may return 0.

T001–T033 and TD001–TD021 are complete. TD019 adds backend-local CA bundles through
all four adapters. Unix uses no-follow/nonblocking descriptor opens, fstat metadata checks
and a 1 MiB read cap. By owner-approved TD021, Windows accepts explicit regular PEM files
without owner/ACL verification. The operator must prevent trust-bundle replacement.
TLS transports are private clones with fresh root pools, hostname verification and both
inherited TLS dial hooks cleared. Default transports and no-credential/report paths stay
unchanged. Regression tests prove zero bypass-hook calls/requests and unprivileged UID checks.

TD020 fixes missing jmdb/jmmail linker stamps. `nix/package.nix` now compares the complete
version line, including newline, with package metadata during every build. All four actual
Git-flake binaries reported `a1cd521-dirty` in the verification run; CLI flags, jget engine
identity, dependencies and vendor hash did not change. See [acceptance.md](acceptance.md).
No live Vault or Windows runtime verification is claimed.

The final CA/version review approved the implementation after the TLS-hook and UID-test
corrections. `lib/ref/vault_ca.go`, `vault_ca_unix.go`, `vault_ca_windows.go` and the adjacent
tests hold the shared policy; the four adapters only carry `CAFile` without opening it.
`flake.nix` and `nix/package.nix` hold the version policy.

TD021 replaces Windows rejection with descriptor-validated regular-file loading, as the
owner requested. ACL/UID enforcement stays Unix-only. The shared invalid-file diagnostic
is platform-neutral; common TLS tests now cover the Windows build instead of excluding
it. Windows-specific loader tests compile but were not executed here. The final reviewer
approved the amendment; native full lint/tests and reference race/92.0% coverage pass.

Parallel logging stays in the source. Unrelated user-owned README, constitution and
`llms.txt` edits remain separate working-tree changes; no reset, push or deployment ran.
