---
title: File archive over SQLite
type: decision
sources: [S001, S004, S006, S007]
updated: 2026-11-17
---

# File archive over SQLite

Every successful fetch is stored on disk. The first design used SQLite with
content-addressed blobs; the owner rejected it because the archive has to be
browsable and mirrorable with `rclone sync`.

## Layout

```text
<root>/<host>/<path…>/<slug>__<key16>/
  url
  v/20261114T213800.123Z.json
  v/20261114T213800.123Z.md
  v/20261114T213800.123Z.body.zst
```

`key16` is the first sixteen hex chars of the cache key hash (S004). The hash is
always in the directory name, not only on collision, which makes path
derivation a pure function with no collision handling.

## Decisions inside the decision

- **Plain files, no index.** A lookup is one `open()` on a computed path.
  `cache list`, `cache stats` and `cache show` walk the tree, which is fine
  because they are manual commands. No index means no index/content skew.
- **Timestamp version names.** No number allocation, so parallel batch fetches
  cannot race. Names sort chronologically. `--at <time>` is a prefix search.
- **`meta.json` is the commit record.** Written last, after content and body are
  flushed. A reader ignores a version without it. That replaces transactions.
- **The stored text is the full rendition.** `store()` writes the post-guard
  markdown, and `meta.json` records its size and token count
  (`internal/fetch/fetch.go:175`, S007). `--max-tokens` shapes the response only, and
  the stored `truncated` flag means the source capped the body — never a caller's
  option (S006). See
  [Response options never shape the archive](./response-shaping-vs-storage.md).
- **No deduplication.** Content addressing would store identical bodies once,
  but mirrored hardlinks expand to copies anyway, and a hash tree is unreadable
  for the human browsing it. Duplicate bodies are the accepted cost.
- **Never purged.** No TTL eviction, no LRU, no compaction, no automatic
  `VACUUM`. The only deletion path is an explicit `cache forget` (S002). A
  version written short is replaced by appending, never rewritten (S006).

## Why not SQLite

`modernc.org/sqlite` was the first choice. Rejected because:

- the owner wants to `grep` the corpus and mirror it with `rclone sync`; a BLOB
  table serves neither;
- an append-only tree needs no schema migration and no write lock;
- a computed path is faster than a query for the hot path.

The dependency still exists transitively: reading browser cookie databases is
SQLite, and that belongs to `sweetcookie`.

## rclone

`jget` does not call rclone. The archive root is configurable
(`--archive-dir`, `JGET_ARCHIVE_DIR`) and mirroring is a scheduled
`rclone sync`. Putting rclone in the fetch hot path would add network
latency and a failure mode to a local write. Do not point the archive root at
an rclone mount: write plus atomic rename over FUSE is slow and uneven across
backends.

## Related

- [Credential-scoped cache](./credential-scoped-cache.md) — what the key is made of.
- [Agent output contract](./agent-output-contract.md) — where cache state is reported.
- [Response options never shape the archive](./response-shaping-vs-storage.md) — what may not reach disk.
