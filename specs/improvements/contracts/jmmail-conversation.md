# Contract: `jmmail conversation`

Status: NEW command. Existing commands unchanged.

## Usage

```
jmmail conversation <id|prefix> [-f text|json|jsonl] [--limit N]
```

- `<id|prefix>` — same short-id resolution as `read`: a full short id, or an unambiguous prefix. The message must exist in the cache.
- `-f` — `text` (default), `json`, `jsonl`.
- `--limit` — maximum members, default 20 as every jmmail listing, hard maximum 100, `0` = default 20. Every member beyond the cap is counted, never silently dropped.

## Output

Members are ordered by date, then folder, then short id, and include every folder.

**text**

```
conversation 3 members, omitted:0, fallback:false, resync_required:false
a1b2c3d inbox   Re: invoice 2026-01  alice@example.com  2026-01-12T09:14
e4f5a6b sent    Re: invoice 2026-01  me@example.com     2026-01-12T09:14
...
```

Dates use the same layout every other jmmail command prints. The summary line is always printed, including for a one-member answer. `omitted>0` means the cap cut members; `fallback:true` means no relationship identity existed and only the requested message is shown; `resync_required:true` means the cache was upgraded and older messages are not yet grouped.

**json**

```json
{"members":3,"omitted":0,"fallback":false,"resync_required":false,
 "messages":[{"id":"a1b2c3d","folder":"inbox","subject":"Re: invoice 2026-01",
              "sender":"alice@example.com","date":"2026-01-12"}]}
```

**jsonl** — one summary record with the same keys minus `messages`, then one record per message.

## Exit codes

| situation | code | error tag |
| --- | --- | --- |
| success, including a single-member fallback | 0 | — |
| missing or ambiguous id, no cached message | not found | — |
| cache upgrade failed | config | — |
| another process holds the cache lock | busy | — |
| format outside `text`, `json`, `jsonl` | accepted, rendered as `text` (every jmmail command does this) | — |

## Invariants

- Read-only by construction: no provider call, no flag change, no `\Seen` side effect. Members come from the local cache only.
- Works with no network.
- Output honours the byte budget; a budget cut is reported as a truncation note on stderr, never on stdout.
- Text output has no colour, no banner, no progress.
