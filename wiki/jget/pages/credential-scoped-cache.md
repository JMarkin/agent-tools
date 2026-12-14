---
title: Credential-scoped cache
type: component
sources: [S002, S004, S006, S007, S008]
updated: 2026-12-14
---

# Credential-scoped cache

A cache keyed by URL alone leaks private pages into anonymous requests. The key
carries an identity fingerprint.

```text
credFP  = "anon"                          when no credentials were sent
        = sha256(joined sorted cookie names + auth scheme token)
key16   = sha256(normalised_url + "\n" + credFP)[:16]
```

## Why names, not values

- Values are secrets. A fingerprint over names cannot leak one.
- A rotated session cookie keeps the key stable, so the cache survives a login
  refresh — which is the common case behind a dashboard.

The trade-off is real: two accounts on one host that set identical cookie names
collide. The documented answer is `--no-cache`. The fingerprint never falls back
to values to disambiguate.

## Serving rules

| Stored condition | Behaviour |
|---|---|
| `no_store` | never stored, never served |
| `private` and a different `credFP` | not served |
| fresh (`max-age`/`Expires` in the future) | served, no request |
| stale with validators | conditional request; `304` → serve stored, bump `validated_at` |
| stale without validators | full request; identical `body_sha256` → bump, else append |
| `--offline` and the network would be needed | exit 6, no socket, and the message separates "no entry" from "entry too old" (S006) |

Scoping governs serving only, never reporting: `cache show` walks the archive
and lists the versions of every entry whose URL matches, whatever fingerprint
stored them, while `fetch` still refuses to serve across fingerprints (S006,
`internal/cli/cache.go:128`). One URL legitimately owns several entry
directories, so `list`, `stats`, `show` and `forget` must all resolve by walking
and agree on "stored or not".

## Quality rank

Each version carries a rank: `raw` 1, `markdown`/`static`/`embedded` 2,
`provider` 3, `browser` 4 (`internal/archive/freshness.go:159`, S007). A weaker result
never replaces a stronger one for the same entry.

The rank answers "how hard did we work", not "did we get anything". That is why
it needed a second, size-independent rule: an empty or whitespace-only rendition
never supersedes a stored version that recorded content — `keepStronger` checks
`MarkdownBytes > 0` beside the rank (`internal/fetch/fetch.go:231`, S007). A shorter
but real rendition still replaces. No byte or token threshold applies: any such
number would silently discard genuinely terse pages (S006). With nothing stored,
an empty result is stored as the honest record of what the page returned.

## Where the fingerprint comes from

Precedence: explicit `--header`/`--cookie`, then named session, then browser
profile, then anonymous. Whichever source won is reported in the envelope, so a
caller can see why it got what it got.

## Related

- [File archive over SQLite](./file-archive-over-sqlite.md) — where entries live.
- [Response options never shape the archive](./response-shaping-vs-storage.md) — the rule above size and rank.
- [Agent output contract](./agent-output-contract.md) — the `cache` field.
- [Shared source references](../../pages/source-references.md) — credential origin and report trust boundaries (S008).
