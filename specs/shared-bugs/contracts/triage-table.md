# Contract: Triage table

**Requirements**: FR-019, SC-003 | **Data model**: Candidate defect

The feature's primary deliverable is this table, filled in. It is what proves that nothing from `todos/bugs.md` was silently dropped and that no fix lacks a failing test.

## Shape

| ID | Candidate (from `todos/bugs.md`) | Status | Evidence | Production files | Contract change |
| --- | --- | --- | --- | --- | --- |
| FR-001 | jconf: secrets in errors | | | | AC-08 |
| FR-002 | jget: SSRF address coverage | | | | — |
| FR-003 | jmmail: IMAP UIDVALIDITY changes | | | | — |
| FR-004 | jmmail: malformed cache size | | | | AC-05 |
| FR-005 | jmdb: SQLite identifier escaping | | | | AC-07 |
| FR-006 | jconf: truncated JSON | | | | AC-01, AC-02 |
| FR-007 | jget: compressed body limit | | | | — |
| FR-008 | jget: concurrent session fallback | | | | — |
| FR-009 | jmdb: LIMIT with OFFSET or comments | | | | — |
| FR-010 | jmdb: unknown URL schemes | | | | AC-03 |
| FR-011 | jmdb: PostgreSQL dollar-quoted SQL | | | | — |
| FR-012 | jmmail: quoted-printable content | | | | — |
| FR-013 | jmmail: text attachments | | | | — |
| FR-014 | jmmail: invalid enum flags | | | | AC-04 |
| FR-015 | jconf: redirect host comparison | | | | AC-06 |
| FR-016 | jget: DNS address fallback | | | | — |
| FR-017 | jconf: truncation accounting | | | | — |
| FR-018 | Windows: interactive prompts | | | | — |

## Status values

| Status | Meaning | Required evidence |
| --- | --- | --- |
| `confirmed` | the defect reproduces on today's code | name of the test that fails before the fix and passes after |
| `refuted` | the claimed behavior does not exist today | name of the test that ratifies the current, correct behavior |
| `unverified` | no way to reproduce in this environment | the reproduction attempt and what is missing |

## Invariants

- 18 rows, no more and no fewer; one per candidate, in the backlog's order.
- A `confirmed` row names a test that exists in the delivered suite.
- A `refuted` or `unverified` row lists no production files.
- A row whose fix changes the agent contract names its `AC-0n`; a row without one changes nothing a caller can observe.
- The table lives at `specs/shared-bugs/contracts/triage-table.md` in filled form, and the same 18 rows are reflected as tasks in `tasks.md`.
