# Data model

Feature: `specs/improvements/spec.md`. Only two stories move data: schema search (read-only projection) and the mail conversation view (one cache change). The rest are code and test moves.

## jmdb — schema catalog projection

`driver.Object` (new value type in `jmdb/internal/driver/driver.go`), returned by the new `Catalog()` driver method:

| field | meaning | example |
| --- | --- | --- |
| `Schema` | owning schema/database; empty when the engine has none (sqlite) | `public`, `default`, `` |
| `Object` | table or view name | `orders` |
| `Kind` | `table` or `view` | `table` |
| `Column` | column name; empty for a kind-only row | `total` |
| `Type` | column type as the engine reports it; empty for a kind-only row | `numeric` |

Rules:

- One row per column, plus one row for an object with no columns: a zero-column table or view appears with empty `Column` and `Type`, so it is still findable by name. Every engine that allows an object without columns reports it this way.
- `Kind` comes from the catalog (table vs view), never from a name heuristic.
- No persistence, no cache: `find` reads the live catalog on every call.
- Ordering is applied by the presenter: tables before columns, then schema, object, column — so the same catalog yields the same output.

## jmmail — cache schema version 3

Existing table `messages` (14 columns, key `(id, folder)`) gains three nullable text columns:

| column | source (EWS) | source (IMAP) | purpose |
| --- | --- | --- | --- |
| `conversation_id` | `t:ConversationId` from the item shape | never set (no equivalent) | primary grouping key |
| `message_id` | `InternetMessageId` when the shape carries it, else empty | `Envelope.MessageId` | own identity; fallback key and thread anchor |
| `in_reply_to` | not captured | first `Envelope.InReplyTo` entry | parent anchor for IMAP grouping |

Derived conversation key: members are grouped by connectivity, not by a per-message key, because a reply chain A ← B ← C would otherwise split C into its own group (`in_reply_to=B` while A and B share A).

Resolution for the requested message:

1. If `conversation_id` is set, that id is the key — members are every cached message with the same `conversation_id`.
2. Otherwise follow `in_reply_to` backwards: `in_reply_to` → the cached message whose `message_id` equals it, and repeat. The first `in_reply_to` that resolves to no cached message is the root anchor; members are every message whose walk reaches the same anchor, plus the anchor itself.
3. The walk is bounded by a visited set of cached ids, not by a fixed hop count: a chain of any length is followed whole, and a malformed pair pointing at each other terminates.
4. A message with neither `conversation_id` nor `in_reply_to` is its own group, reported as `fallback:true`.
5. A message with a `message_id` but no link to anything else still groups any cached replies addressed to it.

Notes and limits:

- All columns nullable: a provider that returns nothing still caches the message.
- No index is added. Grouping reads by key over a local cache of a few thousand rows; the plan revisits this only if the large-fixture test shows a problem.
- Grouping is connectivity-based, so asking from the middle or the deepest message of a chain returns the same conversation; the tests must request all three messages of an A ← B ← C fixture and expect identical member sets.
- `resync_required` is derived, not stored: it is reported when the cache was upgraded and at least one member has no relationship identity.
- Global uniqueness is not assumed: the same conversation key intentionally appears in several folders, and members are returned once per stored message.

Migration 2 → 3:

| step | operation |
| --- | --- |
| 1 | open the cache file with the cache's exclusive lock |
| 2 | read the stored version: `0`/missing → today's rebuild policy, `3` → nothing, `>3` → error, file left intact, `1` or `2` → continue |
| 3 | check the 14 base columns through `pragma_table_info('messages')`; a file without them is reported with the missing names and left untouched, never deleted |
| 4 | begin one transaction: three `ALTER TABLE messages ADD COLUMN` statements |
| 5 | stamp `schema_version=3` and `schema_upgraded=<from>->3` in `meta` |
| 6 | commit |

- `meta.schema_upgraded` records `1->3` or `2->3` on success. It is the only new persisted value: `resync_required` is still derived per answer (marker present and a member has none of the three ids), not stored.

- Any failure rolls back and leaves the previous version intact; the next start retries.
- A version *newer* than 3 is never deleted — the tool reports an error and leaves the file untouched.
- Migration runs on open, for every command, before the first query: the cache file is local state, so a read command may migrate it (the read-only rule in `jmmail/CONSTITUTION.md` binds server traffic, not the local file). If the exclusive lock cannot be taken, the command reports an error and leaves version 2 intact — it never queries a half-upgraded schema. A command that runs after a successful upgrade reports `resync_required` until the next sync fills the new columns.

## Not modelled

- No new persisted state for `find`, `exec --file`, jconf scenarios, driver dedup, nix recipes or htmlmd tests.
- The scrubbing decision is a document (`specs/improvements/scrubbing-decision.md`), not data.
