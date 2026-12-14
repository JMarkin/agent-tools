# Implementation Plan: Source references and Vault publication safeguards

**Branch**: `master` | **Feature resolver key**: `vault-secrets` | **Date**: 2026-12-14
**Spec**: [spec.md](spec.md) | **Research**: [research.md](research.md), D13–D18

## Summary

The existing four-tool reference/Vault implementation remains in place. This amendment
plans five final-review fixes at baseline `a0c3e79`: immutable masking of default/named
Vault tokens, safe Vault error origins, forced-browser credential error propagation,
jget runtime/status parity under owner-selected environment priority B, and accurate
version/verbosity documentation. Historical completed tasks retain their IDs and evidence.
The owner approved and implemented this amendment. Code checkpoint `1ae6fbf` passed
fresh review and recorded gates; see acceptance for bounded evidence, not an automatic
publication action.

## Technical Context

**Language/Version**: Go 1.26.10, one module (`go.mod`).
**Primary Dependencies**: existing Cobra, go-toml and standard library only; no dependency,
SDK, vendor-hash, new service or configuration knob.
**Storage**: no new persistence or cache. Trusted configuration may contain a literal or
referenced `vault.token`; reports must mask it. Runtime backend transport metadata holds
no token. Resolved credentials never enter artifacts, caches or the Nix store.
**Testing**: synthetic fixtures, local `httptest`, fake keyring/transport/renderers,
test-first regressions and existing full-tree gates. No live service required.
**Target Platform**: Linux, macOS, Windows. Native Windows execution remains unverified;
cross-compilation is compilation evidence only.
**Project Type**: shared libraries plus existing CLI wiring; no new subsystem.
**Performance Goals**: preserve lazy per-origin resolution, existing 5s Vault default,
per-backend deadlines, demand-driven caching and credential-free zero-Vault-I/O behavior.
**Constraints**: `gocyclo` 10, `gocognit` 15, `funlen` 100; changed non-wiring packages need
>=80% coverage. Preserve exit codes, output shapes, trust boundaries and sanitized logging.
**Scale/Scope**: one CLI's render/browser/inventory paths, shared Vault-error/status code,
existing tests, jget contract docs and `llms.txt`. No migrations or new dependencies.
**Clarifications**: none unresolved. B preserves source selection before syntax checking
for overridden code-host tokens; FR-004/SC-005 explicitly scope errors to selected values.

## Constitution Check

Evaluated before and after the amendment design. PASS means the design satisfies the rule;
it does not claim that pending tests or fixes have executed.

| Principle | Design result | Evidence / implementation gate |
|-----------|---------------|--------------------------------|
| I. Agent contract | PASS | FR-004–FR-006 and FR-024–FR-027 specify the change; no new flags/codes/envelopes. Rendered status uses existing source/state vocabulary. |
| II. Test-first | PASS | Approve regression cases, establish behavioral RED, then fix. Use fakes/local fixtures; >=80% for changed non-wiring packages. |
| III. Library boundary | PASS | jget alone chooses its source policy. `lib/secret` receives neutral source/name/state metadata, never jget origins or imports from tool internals. |
| IV. Security | PASS | Mask immutable snapshots; safe URL origins; no browser fallback after credential error; no secret values in status metadata or test output. No real secret files or live credentials. |
| V. Commits | PASS | Planning changes stay uncommitted at this gate. After approval, implementation task commits follow the existing English/co-author/`--no-verify` convention. Push remains human-only. |
| VI. Quality | PASS | Pending lint/unit/race/coverage and four Nix builds; no thresholds lowered or skipped assertions presented as passes. |
| VII. Logging | PASS | Keep `lib/log`, stderr, repeatable verbosity and all existing operation events; use `URLTarget`, not a second formatter or raw URLs. |

No constitution exception or complexity waiver is needed. Preserve TD021: Windows trusts
explicit `ca_file` without owner/ACL checks; Unix ownership checks, trusted selected-backend
access, regular PEM validation, 1 MiB cap, verified TLS/hostname and redirect/deadline rules
remain unchanged. The operator still protects Windows CA files against replacement.

## Project Structure

### Documentation

- `specs/vault-secrets/spec.md`: US6, FR-024–FR-027, selected-value rules and B clarification.
- `research.md`: D13–D18 decisions, facts and rejected alternatives.
- `data-model.md`: immutable report snapshot, source choice and neutral status metadata.
- `contracts/config-surface.md`, `contracts/reference-syntax.md`: B and report/error rules.
- `quickstart.md`: offline amendment checks with expected, not fabricated observed, outcomes.
- `tasks.md`: preserve T001–T033/TD001–TD021; T034–T045 are now completed.
- `acceptance.md`, `review.md`, `testing.md`: label existing results historical; new evidence
  is written only after implementation. No additional report subsystem or feature directory.

### Source and tests

- `jget/internal/cli/config.go`: mask a copied Vault backend map in `Config.Render`.
  Existing wrappers: `settings.go:printableConfig`, `diagnostics.go:redactedConfig`.
- `lib/ref/vault.go`: safe origin in `failed`; reuse `lib/log/url.go:URLTarget`.
- `jget/internal/cli/fingerprint.go`: credentials before browser construction/rendering.
- `jget/internal/cli/credentials.go`, `config_commands.go`, `codehost_inventory.go`: shared declaration
  selection for runtime and inventory; preserve identity and trust of the selected document.
- `lib/secret/status.go`: optional preselected `SourceStatus` metadata; existing
  `lib/configcmd/auth.go` renders it without a separate jget formatter.
- Tests: jget `redaction_test.go`, `config_test.go`, `diagnostics_test.go`,
  `browser_reference_test.go` (new), `codehost_status_test.go` (new),
  `config_commands_test.go`; shared `lib/ref/vault_test.go`, `lib/secret/status_test.go`,
  `lib/configcmd/auth_test.go`. Use only approved synthetic fixtures.

**Structure decision**: fix shared causes once. Reuse existing selectors and formatter;
add only value-free status metadata and, if existing warm fixtures cannot inject the
forced path, one private forced-browser testing seam. Do not reuse ordinary fetch's
`browserFactory` as if it covered `doBrowser`.

## Phase 0 — Research

D13 records per-peer named/kind/vendor order, duplicate origin and compatibility trust.
A losing token is not parsed, including malformed text. D17 resolves the fixed shared
status walk: clearing `Ref` alone would let automatic keyring lookup beat runtime env.
Use optional preselected metadata for environment and literal/empty-file results; when
absent, leave ordinary and selected-reference status behavior unchanged. Clear secret
`ConfigValue` in returned metadata and omit ignored malformed reference text.

For inventory, construct the effective declaration peers permitted by the same invocation's
config-origin rules; report only records in the selected document. Do not load unrelated
configs or borrow unrelated backends. Preserve selected-document backend checks and raw
`config show` metadata. Test explicit/global/local selection and distinguish document
provenance from the token-supplying peer's trust. A selected keyring reference may perform
its existing bounded availability probe; an overridden reference never does. Vault status
checks only local backend metadata, never HTTP or token resolution.

## Phase 1 — Design and data flow

1. Copy render input; mask every non-empty default/named Vault token in the copy; marshal
   using the existing wrappers. Repeated calls leave original values and map unchanged.
2. Vault failures retain reason/backend/requested mount/path/code; only address display
   passes through `URLTarget`. Do not modify request URLs, transport or response parsing.
3. Forced browser resolves credentials first; return any error unchanged. Only successful
   credential resolution, including ordinary no-cookie success, proceeds to construction.
4. jget selection determines the winning source before parsing. Environment winners and
   literal/empty-file results provide metadata-only status; selected references use the
   existing local checker. No duplicate environment precedence implementation or env mutation.
5. Update agent docs: `--version` is version; `-v/-vv/-vvv` is logging. Explain B's narrow
   exception and selected-reference no-fallback behavior.

## Execution and validation

- Phase 9 (US6): T034–T041, four regression/fix pairs; review each test before its fix.
  Only minimal additive type/injection declarations needed to compile tests may accompany
  test setup; prove a behavioral failure before changing the defective behavior.
- Phase 10 (polish): T042 flag regressions, T043 docs, T044 gates, T045 fresh evidence.
  Flag behavior is already correct: do not manufacture a runtime failure for a docs-only fix.
- Independent parallel work: T036/T037 (`lib/ref`) can run beside T034/T035 (jget render).
  Browser, inventory and version tests sharing CLI fixtures remain serial unless file
  ownership and global-factory isolation are established.
- T044 runs native lint/full unit, scoped race, changed non-wiring coverage and four Nix
  builds. Windows compilation and live-test skips never count as runtime/live passes.
- T045 records actual RED/GREEN/check output, updates historical report notices and requests
  a final security review. No push or live secret-service access belongs to these tasks.

## Implement gate

The owner approved implementation after this gate. T034–T045 are complete; the five
findings and implicit-host review correction pass at code checkpoint `1ae6fbf`. No open
design question remains under B; `llms.txt` is the approved contract index. Optional
`after_plan` wiki ingest is intentionally skipped. Severe artifact analysis findings get
at most two correction rounds; medium/low items are reported at the gate.
