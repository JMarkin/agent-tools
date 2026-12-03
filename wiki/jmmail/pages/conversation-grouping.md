---
title: Conversation grouping
type: component
sources: [S006]
updated: 2026-12-03
---

# Conversation grouping

`jmmail conversation <id|prefix>` returns every cached member of a conversation,
oldest first, from the cache alone — no provider call, no read-state change (S006
— commit `e8b2692`, `jmmail/internal/cli/conversation.go`).

## Capture at sync time

`mailbox.Summary` carries `ConversationID`, `MessageID` and `InReplyTo`; a
provider with none of them leaves them empty (S006 —
`jmmail/internal/mailbox/mailbox.go:25-39`).

- EWS: the item shape requests `message:ConversationId`, `rawItem` parses it plus
  `InternetMessageId`, and the find step maps both into the summary (S006 —
  `mailbox/ews/soap.go:110-114`, `ews/parse.go:64-65`, `ews/find.go:128-129`).
- IMAP: `Envelope.MessageID` and the first `Envelope.InReplyTo` entry come from
  the envelope the sync already fetches (S006 — `mailbox/imap/sync.go:179-183`).
- `internal/sync` carries the three into the cache upsert (S006 —
  `sync/sync.go:128-130`).

## Grouping

1. A non-empty `conversation_id` is the key: members are the rows carrying the
   same id (S006 — `cli/conversation.go:89-101`).
2. Otherwise a walk: `in_reply_to` → the cached row whose `message_id` equals it,
   repeated until a row has no parent (anchor `self:`), a parent is not cached
   (anchor `reply:<id>`), or the walk revisits a row (anchor
   `cycle:<lowest key>`). Members are every row whose walk reaches the same anchor
   (S006 — `cli/conversation.go:133-174`).
3. `anchorKey` is the `message_id`, the short id only when the provider gave none,
   so copies of one message in two folders meet at the same anchor;
   `indexByMessageID` takes the first row, so a copy resolves identically every
   run (S006 — `cli/conversation.go:116-162`).
4. A row with neither `conversation_id` nor `in_reply_to` is its own group and the
   answer says `fallback:true` (S006 — `cli/conversation.go:66-70`).

Grouping is connectivity, not a per-message key: a chain A ← B ← C answers the
same from every member, including the deepest one (S006 —
`cli/conversation.go:87-88`, `conversation_test.go:93`).

## Bounds and honest counts

- Default 20 members, hard cap 100, `0` means the default; `omitted` is the exact
  number the cap cut (S006 — `cli/conversation.go:14,76-85`).
- Text output is one summary line carrying `omitted`, `fallback` and
  `resync_required`, then one line per member; a byte-budget cut also lands in
  `omitted`, so members and count agree (S006 — `cli/conversation.go:198-283`,
  commit `3373e76`).
- `resync_required` is derived, never stored: the upgrade marker exists and at
  least one member has none of the three ids (S006 —
  `cli/conversation.go:47-75,176-183`).

## Limits

- IMAP grouping is one hop. The client library exposes no `References` list, so a
  References-only thread degrades to the reported fallbacks instead of pretending
  full RFC threading (S006 — `specs/improvements/research.md` R3).
- The same place records an extra header fetch for `References` as deliberately
  skipped and says it is "recorded as `shortcut` in the code"; no such comment was
  shipped — the only `shortcut:` markers in the mailbox packages are
  `has_attachments` and the stalled-send timeout (S006 — R3 versus
  `mailbox/imap/sync.go:190`, `mailbox/ews/transport.go:55`).
- The walk is not depth-bounded: it stops on a visited cached id, so a very long
  chain stays whole and one answer can scan every cached row (S006 —
  `cli/conversation.go:133`; the artifacts called this a 16-hop bound before
  `3373e76`).

## Related

- [Cache schema 3 and the in-place upgrade](./cache-schema-3.md)
- [Read-only by construction](./read-only-guard.md)
- [Short id handles](./short-id-handles.md)
