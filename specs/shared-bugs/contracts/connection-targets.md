# Contract: Connection targets

**Requirements**: FR-010 | **Authorized change**: AC-03 | **Research**: R13

How `jmdb` decides what a connection string names. This is the table the implementation and its tests both follow.

## Accepted

| Input | Resolves to | Changed by this feature |
| --- | --- | --- |
| `sqlite:relative.db`, `relative.db`, `./x.db`, `/abs/x.db` | SQLite file | no |
| `file:x.db`, `file:/abs/x.db`, `file:///abs/x.db` | SQLite file | no |
| `C:\path\x.db`, `C:/path/x.db`, `c:x.db` | SQLite file, drive-letter path | no |
| `postgres://…`, `postgresql://…` | PostgreSQL | no |
| `clickhouse://…` | ClickHouse | no |
| `sqlite://absolute/path` and other known supported schemes | as today | no |

## Rejected

| Input | Today | After |
| --- | --- | --- |
| `mysql://host/db` (known, unsupported) | unsupported-scheme failure | unchanged |
| `anythingelse://host/db` (unknown, explicit) | treated as a SQLite path | unsupported-scheme failure (AC-03) |

## Disambiguation rule

An explicit `scheme://` prefix decides the outcome. A string with a colon but no `//` follows the existing path interpretation, because a Windows drive letter and a SQLite path may contain a colon.

## Invariants

1. The rejection uses the existing unsupported-scheme error and an existing exit code from the shared table; no new code is introduced.
2. No path form that resolves today resolves differently after the change — the accepted table above is a regression suite, not prose.
3. The rejection names the offending scheme, never a credential inside the connection string.

## Proving tests

One table-driven case per row above, run per platform for the drive-letter rows, with no live database: resolution is asserted before any connection attempt.
