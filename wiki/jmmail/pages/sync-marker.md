---
title: Sync marker
type: component
sources: [S004]
updated: 2026-11-14
---

# Sync marker

Each folder stores an opaque JSON marker per account. It is what makes an
incremental sync possible and what stops a resync from merging stale ids into
fresh ones (S004).

## Encoding

| Protocol | Marker |
|----------|--------|
| EWS | `{"last_sync":"2026-11-13T09:00:00Z"}` — the newest `DateTimeReceived` seen |
| IMAP | `{"uid_validity":123,"uid_next":456,"modseq":789}` |

The marker lives in the `folders.marker_json` column, never in code (S004). A
marker that fails to parse reads as absent: one full sync instead of a failed
command.

## How a pass is chosen

`internal/sync/sync.go` decides between incremental and full per folder:
`--resync`, a missing folder row, `full_sync_done = 0`, or `--since` force a
full pass; otherwise the stored marker is reused (S004).

On the IMAP side the backend chooses the cheapest complete read (S004):

1. first pass or `UIDVALIDITY` change → `1:*`;
2. `CONDSTORE` available with a stored `MODSEQ` → `CHANGEDSINCE`;
3. a stored last-sync time → `SINCE` window (also catches flag changes);
4. otherwise `UIDNEXT:*`.

## Full passes delete

A full pass removes cached messages the server no longer lists. An incremental
pass never deletes, because it does not know what it did not ask for.

## Why not `SyncFolderItems` / `QRESYNC`

The v1 scope is headers plus a body window; EWS `IndexedPageItemView` plus a
`DateTimeReceived` restriction matched the proven Python implementation, and IMAP
`CONDSTORE` covered flags. Vanished-message tracking would add state without a
requirement behind it.

## Related

- [Short id handles](./short-id-handles.md)
- [Read-only by construction](./read-only-guard.md)
