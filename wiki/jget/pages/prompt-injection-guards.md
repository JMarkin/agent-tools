---
title: Prompt-injection guards
type: component
sources: [S002, S005]
updated: 2026-11-14
---

# Prompt-injection guards

Every fetched body passes two local guards before the caller sees it. They need
no flag and no setup, because a guard that must be enabled is off in practice.

## Ingest guard

Finds markup addressed to a machine rather than a human and strips it:

| Pattern | Example |
|---|---|
| hidden text | `display:none`, `visibility:hidden`, zero-size containers, text-coloured-on-text |
| accessibility hiding | `aria-hidden="true"` on non-decorative content |
| agent-only payloads | `data-ai`, `data-mcp`, `data-agent` attributes |
| instruction-shaped comments | HTML comments that read like commands to an assistant |
| WebMCP advertisements | manifests that offer tools to an agent |

Each finding carries a severity — `info`, `warn`, `block` — a rule name and an
excerpt. Hidden instructions become visible to the caller instead of silently
obeyed.

## Signature guard

A YARA engine (`yara-x/go`) over the body, with rules written from scratch for
this project: prompt injection, exfiltration instructions, secret-leak
patterns, obfuscation. Default action is redact; the matched span is replaced
and reported with its byte range.

`JGET_GUARD_ACTION=refuse` turns a `block` finding into exit 4.
`JGET_GUARD_BYPASS=1` skips both guards and prints an audit line to stderr.

## Engine as built

The shipped engine is `guard.Signatures`, a built-in rule set behind
`guard.Engine`: eight rules covering instruction override, system-prompt
requests, exfiltration, secret requests, user-hiding, role override and encoded
payloads (S005). yara-x is not linked because its native library is absent from
the devShell; the interface is the seam where it returns. Redaction replaces a
matched span with `[redacted]` only when the evidence is at least twelve
characters, so short prose is never gutted.

## Storage interaction

The report is stored with the archived version and reused on a cache hit. A
cached body is never rescanned, so a rule update does not retroactively change
what a cache hit returns — re-fetch with `--refresh` for that.

## False positives are the real risk

A guard that blocks ordinary articles is worse than no guard, because the caller
learns to bypass it. The test suite holds a corpus of ordinary articles that
must produce zero findings and byte-identical output, alongside payloads that
must be caught.

## Related

- [Agent output contract](./agent-output-contract.md) — where the report appears.
- [Credential-scoped cache](./credential-scoped-cache.md) — why a cache hit does not rescan.
