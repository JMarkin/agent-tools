---
title: Short id handles
type: decision
sources: [S004]
updated: 2026-11-14
---

# Short id handles

Agents quote message ids in later commands, and EWS item ids run to ~150
characters while IMAP UIDs exist only per folder. Both would waste context and
break when a folder is resynced, so every message gets a 7-hex handle (S004).

## Formula and storage

`short_id = first 7 hex of sha256(folder + "\x00" + serverID)` (S004). The folder
is inside the hash because IMAP reuses UIDs across folders: the same UID in
`Inbox` and `Sent` must not produce one handle.

- Written once, on insert. A resync `UPSERT` on `(id, folder)` keeps the stored
  value, so a quoted handle survives incremental syncs (S004).
- A hash collision (rare) rehashes with a salt counter until the value is free;
  the plan called this out because 7 hex characters is only 28 bits.
- `UNIQUE(short_id)` in SQLite is the arbiter, not the application.
- The whole handle disappears only on a cache drop or an IMAP `UIDVALIDITY`
  change, both of which invalidate every cached id anyway.

## Lookup

`jmmail read abc1234` takes any prefix. An exact match wins over prefix
neighbours; several matches exit 5 and list up to five candidates; nothing
matched exits 5 with the queried id (S004).

## Related

- [Read-only by construction](./read-only-guard.md)
- [Sync marker](./sync-marker.md)
