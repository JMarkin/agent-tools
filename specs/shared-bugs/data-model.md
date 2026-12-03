# Data Model: Cross-Tool Bug Batch

**Feature**: [spec.md](./spec.md) | **Research**: [research.md](./research.md)

This feature adds no new persistent storage. It changes how existing values are interpreted, so the model below names the five values whose meaning this feature fixes, plus the one record the feature itself produces.

## Diagnostic

Everything a tool writes to stderr, or embeds in a structured error payload.

| Field | Meaning | Constraint |
| --- | --- | --- |
| `code` | exit code from the shared table (`lib/errs`) | unchanged by this feature |
| `msg` | agent-facing message | MUST be scrubbed |
| `hint` | optional remediation line | MUST be scrubbed |
| `cause` | wrapped error text | MUST be scrubbed |
| `format` | `text`, `json`, `jsonl` | the scrub applies to all three |

Invariant: a registered secret value and any URL user-info section are absent from every rendered form. Scrubbing is a property of the render path, not of individual messages.

## Secret registry

The process-wide set of values that must be scrubbed (`lib/errs`, moved from `jmmail/internal/errs`).

| Operation | Meaning |
| --- | --- |
| register value | add one secret to the set |
| reset | clear the set; tests use it per case |
| scrub text | replace each registered value and each URL user-info section |

Invariant: an empty registry still scrubs URL user-info sections. A one-character secret is not treated as a no-op.

## Origin

A request target's identity for credential-forwarding decisions.

| Component | Comparison |
| --- | --- |
| scheme | exact |
| host | case-folded |
| port | effective port, with the scheme's default substituted when absent |

Invariant: a redirect that keeps the origin keeps the credential; any component differing drops it. Two origins are equal when all three components match under those rules.

## Resolved address

One address returned for a host name, paired with its admission verdict.

| Field | Meaning |
| --- | --- |
| `address` | the address after unwrapping any IPv6 transition form |
| `embedded` | the IPv4 address a transition form carries, if any |
| `verdict` | allowed or refused under the existing policy |

Invariants: the verdict is computed on the unwrapped address. A fetch over a resolved set is blocked when every member is refused, and it dials only members whose verdict is allowed. The set is resolved once per fetch attempt.

## Byte budget and truncation record

What a caller's cap produced.

| Field | Meaning | Constraint |
| --- | --- | --- |
| `budget` | the caller's cap in bytes | `<= 0` means no cap |
| `original_bytes` | size of the untrimmed rendering | excludes the trailing newline and any notice |
| `kept_bytes` | size of what was written | equals the bytes on stdout minus the trailing newline; includes the truncation key for structured output, excludes the notice for text |
| `truncated` | whether trimming happened | structured output carries this inside the document |
| `format` | `text` trims by bytes, `json`/`jsonl` trim structurally | structural trimming never yields invalid output |

Invariants: for structured output `kept_bytes` describes the document the caller received, so the truncation key counts and the notice does not exist. For text output `kept_bytes` is the payload before the notice, so the notice never counts. `kept_bytes <= budget` whenever a document is emitted. When no valid document fits, nothing is emitted and the command fails naming the smallest workable budget.

## Cache epoch

The state of the local mail cache for one mailbox and one folder.

| Field | Meaning |
| --- | --- |
| `uid_validity` | the server's epoch identifier |
| `full_sync_done` | whether a complete pass finished for this epoch |
| messages | rows keyed by epoch and unique identifier |

Invariants: rows from two epochs never coexist as a valid cache state. The epoch identifier is written only after the stale rows are removed, inside one transaction. A message present only in the previous epoch is gone from the cache after the resync.

## Candidate defect (the record this feature produces)

One entry from `todos/bugs.md`, tracked to a status.

| Field | Meaning | Constraint |
| --- | --- | --- |
| `id` | requirement id, `FR-001`…`FR-018` | one per candidate, stable |
| `status` | `confirmed`, `refuted`, or `unverified` | every candidate has exactly one |
| `evidence` | test name that fails before the fix, or the reproduction attempt that refuted it | required for all three statuses |
| `files` | changed production files, empty when refuted or unverified | empty for `refuted`/`unverified` |
| `authorized_change` | `AC-0n` when the fix changes the agent contract | required whenever a contract changes |

Invariants: a `refuted` or `unverified` entry carries no production change. Every `confirmed` entry names a test that exists in the delivered suite. The table is published as `contracts/triage-table.md` filled in, and it is what SC-003 counts.
