# Contract: Budgeted structured output

**Requirements**: FR-006, FR-017 | **Authorized changes**: AC-01, AC-02 | **Research**: R8, R9 | **Data model**: Byte budget and truncation record

Applies to `jconf` output in `json` and `jsonl`. `text` output is unchanged except for the accounting in FR-017.

## Untruncated output

Byte-identical to today: one marshaled top-level object followed by one newline. No new key, no reordering, no reformatting.

## Truncated output (AC-01)

When the marshaled payload exceeds the budget, the document is trimmed structurally until it fits with the truncation key present.

Rules, applied in order, stopping as soon as the document fits:

1. Drop array elements from the tail of the longest array value.
2. Replace the largest remaining string value with a marker object carrying that value's original byte count.
3. Drop the last remaining top-level key in sorted order. The payload is a map, so there is no declaration order to honour; sorted order keeps the choice deterministic and reviewable.

The document then always carries:

```json
{"truncated": {"kept_bytes": 123, "original_bytes": 4567}, ...}
```

Constraints:

- The document parses as JSON at every budget that yields output.
- Existing keys and values the caller can already read are not renamed.
- `kept_bytes` is the byte count of the emitted document, excluding the trailing newline. It therefore includes the truncation key itself, because that key is part of what the caller received.
- `original_bytes` is the untrimmed marshaling's byte count, on the same basis: no trailing newline, no notice.
- The budget covers everything written to stdout, so a document of `kept_bytes` needs `kept_bytes + 1` bytes of budget: the newline is part of the payload. `kept_bytes + 1 <= budget` always.

## Budget too small (AC-02)

When no valid document fits — the minimal document is `{"truncated":{…}}` — nothing is written to stdout, and the command exits with the usage code and a hint naming the smallest workable budget in bytes. An empty or invalid document is never emitted, and the budget is never ignored.

## Text format

Unchanged rendering: bytes are cut at a rune boundary and the existing notice is appended. The reported retained count becomes the number of payload bytes before the notice, which is the FR-017 fix: the notice's own bytes are never counted, because text output has no document for the count to describe.

## Proving tests

| Case | Expected |
| --- | --- |
| JSON payload over budget | parses, carries `truncated`, respects the budget |
| budget landing inside a multi-byte character | parses, boundary respected |
| budget exactly equal to the untrimmed payload | no truncation key |
| budget smaller than the minimal document | usage exit code, hint names the minimum, stdout empty |
| JSONL output over budget | each emitted line parses |
| text output over budget | notice's retained count equals bytes before the notice |
