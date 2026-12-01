---
title: Response options never shape the archive
type: decision
sources: [S006, S007]
updated: 2026-11-17
---

# Response options never shape the archive

A per-call output option must not reach disk. `--max-tokens` used to be applied
before `store()`, so one capped read downgraded the archive permanently: every
later read of that URL returned the trimmed text, and `--refresh` did not repair
it because it re-rendered the same body while the stored version still won
(S006).

## What the archive stores

`store()` writes `res.Document.Markdown`, the full post-guard rendition
(`internal/fetch/fetch.go:175`, S007). `--max-tokens` runs later, in `result()`, and
touches the envelope only (`internal/fetch/fetch.go:444-473`). The stored record
follows the same text: `MarkdownBytes` and `Tokens` describe the full markdown,
and `Truncated` is `resp.Truncated` — the source body cap — never a caller's
option (`internal/fetch/fetch.go:177`, S007).

One consequence is easy to miss: `revalidateIdentical` must compare the *full*
markdown against the stored one (`internal/fetch/fetch.go:275`). Comparing the
capped text would never match, so a capped revalidation would append a redundant
version instead of bumping `validated_at`.

## Forward-only

Versions already written short stay short. An old `meta.json` cannot tell a
token cap from a body cap, so the read path does neither of the tempting things:
it never re-renders from the stored raw body, and it never refuses. It serves
the short text and adds one warning naming no cause (`internal/fetch/cache.go:93`).
A fetch that actually reaches the page — `--refresh`, or any version outside the
window — appends a full one, and `Newest()` then prefers it (S006).

## Rejected alternatives

- *Repair on read*: re-render from the stored raw body when `truncated` is set.
  Costs the extraction ladder on every hit and serves different bytes under the
  same version name — rewriting history without appending it.
- *Refuse to store a capped result*: the first call of an agent is usually the
  capped one, so the archive would be empty exactly where it is most used.
- *Keep the full text beside the capped one*: two copies per version, and the
  capped copy answers nothing the response path cannot recompute.
- *Guess the cause of an old `truncated` from `MarkdownBytes` against the raw
  file size*: misfires on pages whose HTML compresses hard, and the warning would
  then name the wrong setting.

## Related

- [File archive over SQLite](./file-archive-over-sqlite.md) — the store this rule protects.
- [Agent output contract](./agent-output-contract.md) — `tokens` and `truncated` as the caller sees them.
- [Credential-scoped cache](./credential-scoped-cache.md) — the other rule on what replaces what.
