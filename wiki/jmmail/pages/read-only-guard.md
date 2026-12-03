---
title: Read-only by construction
type: decision
sources: [S004, S005, S006]
updated: 2026-12-03
---

# Read-only by construction

The mail client must never flip `\Seen`, move, delete or send. Restricting the
code by discipline loses the argument at the first refactor, so the guarantee is
structural and tested twice (S004).

## How it is enforced

- `mailbox.Backend` exposes only `Folders`, `Sync`, `FetchMIME` (S004). A test in
  `internal/mailbox/guard_test.go` reflects over the interface and fails on any
  method whose name contains `Store|Move|Delete|Write|Save|Append|Flag|Mark|Create|Update`.
- IMAP commands go out as `EXAMINE` (`SelectOptions{ReadOnly: true}`) and bodies
  are fetched with `BODY.PEEK[]` (S004). A test proxies a real in-process server
  and asserts on the recorded wire: `EXAMINE` present, `SELECT`/`STORE`/`APPEND`/
  `EXPUNGE` and `BODY[]` absent.
- EWS builds only `FindItem`, `GetItem`, `FindFolder`, `CalendarView` and
  `FindPeople` envelopes (S004).

## The conversation view keeps it

`jmmail conversation` reads the cache only: it resolves the id, reads the stored
links, groups and renders, with no provider call and no flag change (S006 —
`jmmail/internal/cli/conversation.go:47-75`). `mailbox.Backend` gained no method
— still `Folders`, `Sync`, `FetchMIME` — so the interface reflection test keeps
holding (S006 — `jmmail/internal/mailbox/mailbox.go:43-50`,
`mailbox/guard_test.go`). `TestConversationIsReadOnlyAndOffline` asserts the cache
bytes are unchanged and the backend is never called, in every output format
(S006 — `cli/conversation_test.go:337`).

Reading a message still writes locally: `read` and `attachment` store the body or
payload best-effort through the cache's write handle, which is local state, not
server state (S005).

## What the guard cannot see

The wire test catches the IMAP client's commands, not a future vendor helper
that issues `STORE` internally. A new dependency that touches the server needs
its own guard.

## Related

- [Short id handles](./short-id-handles.md)
- [Sync marker](./sync-marker.md)
- [Conversation grouping](./conversation-grouping.md)
