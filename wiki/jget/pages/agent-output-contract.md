---
title: Agent output contract
type: component
sources: [S003, S006, S007]
updated: 2026-11-17
---

# Agent output contract

`jget` is called by programs. The contract is what an agent codes against.

## Streams

- stdout: the payload only.
- stderr: one line per diagnostic, `jget: <level>: <message>`.
- No progress output. No colour when stdout is not a TTY.
- No interactive prompt outside `login` and `otp`.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | generic failure, or any task failed in a batch |
| 2 | usage error |
| 3 | network failure or non-2xx status |
| 4 | blocked: SSRF, challenge, guard refuse |
| 5 | unreadable: below threshold, unsupported type, render disabled |
| 6 | cache miss while `--offline` |

A batch returns 0 only if every task succeeded. Individual codes ride in the
JSONL lines.

## Envelope

`schema` is an integer and bumps on any field change. The four fields an agent
must read before trusting the body:

| Field | Values | Meaning |
|---|---|---|
| `resolved_mode` | `markdown`, `static`, `embedded`, `provider`, `browser`, `raw` | which rung produced it |
| `classification` | `content`, `thin`, `login_wall`, `error_page`, `challenge` | what the page is |
| `tokens` | integer estimate | cost of *this* payload, recomputed from the served markdown on every path |
| `truncated` | bool | this payload is short: the source body cap, or a cap applied to this response |

Both describe this envelope's `markdown`, on the network path and on archive hits
(`internal/fetch/fetch.go:473`, `internal/fetch/cache.go:82`). The archive's own
marker is narrower: source truncation only, never a caller's cap (S006, S007).

`cache` reports `miss`, `fresh`, `stale`, `revalidated`, `bypass` or `offline`.
`guard.ingest` and `guard.yara` list what the page tried to tell the agent.

## Warnings

Two archive lines exist:

- `stored version is shorter than the page; --refresh re-renders it` — a version
  written short, served to an uncapped call (`internal/fetch/cache.go:93`).
- `kept the stored <mode> version: the new <mode> result is empty` — an empty or
  weaker rerender was refused (`internal/fetch/fetch.go:247`).

Warnings go on the envelope's live slice: a branch that rebuilds it from the
stored meta drops earlier appends — how `--at` with `--json-path` lost the
truncation notice (`internal/fetch/cache.go:96`, S007).

## The two offline refusals

Both exit 6, stderr only, no usage text (`internal/fetch/fetch.go:106-112`):

| Situation | Remedy the message names |
|---|---|
| nothing usable: no entry, `no-store`, another identity's `private`, future-dated or unreadable | reach the network once: drop `--offline` |
| entry exists, genuinely older than the window | the effective window and `--max-stale` / `JGET_MAX_STALE`, never the network |

A refusal names only a setting that can fix it; a future-dated version keeps the
miss refusal — widening the window cannot repair clock skew (S006).

## Formats

`--format md` is the default and emits the body with no front matter, because
front matter costs tokens on every call. `--meta` adds it. `--format json`
emits the envelope; `--format jsonl` emits one envelope per line for batches, in
input order, with no wrapper.

## Token budget

`--max-tokens N` truncates and always marks the truncation in the body. It
shapes the response only, so a capped read cannot shorten a later one (S006).
The count is an estimate at `ceil(bytes / 4)`, a deliberate
shortcut: a real tokenizer costs 1.6 MB of model-specific tables.

## Related

- [Escalation ladder](./escalation-ladder.md) — where `resolved_mode` comes from.
- [Credential-scoped cache](./credential-scoped-cache.md) — where `cache` comes from.
- [Response options never shape the archive](./response-shaping-vs-storage.md) — why `truncated` means what it means.
