# jmmail Constitution: domain principles

Shared process rules (test-first, quality gates, commits, security) live in the root
`.specify/memory/constitution.md`. The invariants below are jmmail's product contract.

### I. Read-Only by Construction (NON-NEGOTIABLE)

jmmail reads mail and never writes to the server:

- IMAP uses `EXAMINE` and `BODY.PEEK[]`; `SELECT` and `BODY[]` are forbidden
  because they can flip `\Seen`.
- EWS uses `FindItem`/`GetItem` only; `CreateItem`, `UpdateItem`, `MoveItem`,
  `DeleteItem` are out of scope.
- No send, reply, forward, draft, move, delete, flag or read-status write.
- A feature that needs a server write is rejected, not negotiated.

### II. Configuration Owns Endpoints

- No server URL, host, port, domain prefix, login name or mailbox path is
  hardcoded, defaulted or guessed in the code.
- Missing endpoint configuration is a `2` error with instructions, never a
  silent fallback.
- Every example, test fixture and doc uses `example.com`.


### IV. Token Discipline

Agent output is the product:

- Default output is compact plain text; JSON only on `-f json`/`-f jsonl`.
- Stable 7-hex short ids instead of server item ids.
- Every listing is limited (`--limit`, default 20) and every render honours
  `JMMMAIL_BUDGET`.
- Truncation is reported on stderr as `note: <what> truncated`, never silently.
- No banners, no progress chatter, no ANSI colour on stdout.

