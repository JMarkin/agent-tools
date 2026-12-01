---
title: Read-only by construction
type: decision
sources: [S004]
updated: 2026-11-14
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

## What the guard cannot see

The wire test catches the IMAP client's commands, not a future vendor helper
that issues `STORE` internally. A new dependency that touches the server needs
its own guard.

## Related

- [Short id handles](./short-id-handles.md)
- [Sync marker](./sync-marker.md)
