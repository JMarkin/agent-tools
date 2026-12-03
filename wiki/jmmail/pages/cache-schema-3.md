---
title: Cache schema 3 and the in-place upgrade
type: component
sources: [S006]
updated: 2026-12-03
---

# Cache schema 3 and the in-place upgrade

The conversation view needs relationship data a version-2 cache never stored.
Bumping the version and dropping the file — the policy for older layouts — would
silently empty every offline cache, so schema 3 adds three nullable columns and
upgrades an existing file in place (S006 — `specs/improvements/data-model.md`,
commit `e8b2692`).

## Layout

`SchemaVersion = 3` (S006 — `jmmail/internal/cache/cache.go:24`). `messages`
gains `conversation_id`, `message_id` and `in_reply_to`, all nullable, so a
provider that returns nothing still caches the message (S006 —
`cache/cache.go:56-58`). No index is added: grouping reads a local cache of a few
thousand rows, and the large-fixture test is the trigger to revisit that (S006).

## Upgrade path

| step | what happens |
|---|---|
| 1 | `Open` stats the file; missing means `ErrNotSynced`, nothing is created (S006 — `cache/cache.go:115-127`) |
| 2 | `upgradeFile` reads the stamped version; 0 or current returns untouched, so a current file stays byte-identical (S006 — `cache/writer.go:129-144`) |
| 3 | a version newer than 3 is reported and the file is kept, never deleted (S006 — `cache/writer.go:291`) |
| 4 | the writer's exclusive lock is taken, then `upgradeHeld` re-reads the version under it, so a process that lost the race finds the work done (S006 — `cache/writer.go:146-166`) |
| 5 | `applyMigrations` does everything in one transaction: three `ALTER TABLE messages ADD COLUMN`, the version stamp, `meta.schema_upgraded = "<from>->3"`, commit (S006 — `cache/writer.go:168-260`) |

The upgrade runs on open, for **every** command, before the first query: the cache
file is local state and the read-only rule binds server traffic, not the local
file. Lock contention is an error, never a rebuild, and no query runs on a
half-upgraded schema (S006).

Versions 1 and 2 both reach 3 through that same add-column transaction, because a
version-1 file shares the version-2 `messages` layout. Before adding anything, the
upgrade checks the 14 base columns through `pragma_table_info('messages')`: a file
without them is reported with the missing names and left on disk instead of being
rebuilt away (S006 — `cache/writer.go:108-127,199-238`, commit `3373e76`).

## Ids survive a partial sync

The upsert binds the three ids with
`COALESCE(NULLIF(excluded.<col>, ''), messages.<col>)`, so an incremental sync
that omits a field it sent before keeps the cached link instead of splitting the
conversation (S006 — `cache/writer.go:416-418`). This is the "provider changes the
conversation id after a re-sync" edge case (S006 —
`specs/improvements/spec.md`).

## Reading the links

`Thread` is the conversation projection — short id, folder, subject, sender, date
and the three ids, no body and no MIME, because grouping needs every row (S006 —
`cache/messages.go:39-49`). `Threads()` returns every cached row in output order
`date, folder, short_id` (S006 — `cache/messages.go:157`). The FTS read path
returns the ids too (S006 — `cache/search.go:25`).

## Tests

`migration_test.go` pins: every row kept in place, a version-1 file upgraded, a
version-1 file with an incompatible layout reported, a failed step rolled back to
version 2, a newer version reported and kept, and lock contention as an error
(S006 — `cache/migration_test.go:135-330`).

## Related

- [Conversation grouping](./conversation-grouping.md)
- [Cache read and write handles](./cache-handles.md)
- [One writer per cache](./single-writer-cache.md)
