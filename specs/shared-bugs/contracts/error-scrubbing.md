# Contract: Error scrubbing

**Requirements**: FR-001, FR-020 | **Research**: R1, R2 | **Data model**: Diagnostic, Secret registry

## Scope

Applies to every diagnostic `jconf` emits, in every format, on every exit code. Also to `jmmail`, which already scrubs, now through the shared implementation with no behavior change.

## Redaction rules

The rules are the ones `jmmail/internal/errs` implements today, moved unchanged. They are restated here because they are a security contract, not an implementation detail.

| Input shape | Result |
| --- | --- |
| a registered value appearing anywhere in a message | replaced by eight asterisks, the existing mask |
| a URL user-info section, `scheme://user[:pass]@host/...` | user-info replaced by `***`, host and path kept |
| a registered value that is a substring of a host name or path | the substring is replaced, the rest of the diagnostic is unchanged |
| a registered value shorter than 3 characters | **not** registered: masking it would mangle ordinary text |
| a configured token shorter than the redaction floor | rejected at configuration time with a configuration failure (AC-08), so it never becomes a credential the scrubber cannot mask |
| a registered empty value | ignored |

The mask and the user-info replacement are not renamed. An agent matching them today keeps working.

## Formats

Text, JSON and JSONL are covered by scrubbing at the single render path. A structured payload carries no field whose value is an unscrubbed secret, and no field is added, removed or renamed by this feature (FR-020).

## Invariants

1. Scrubbing happens after the message is fully assembled, including the wrapped cause and the hint.
2. The registry is cleared per run and per test case; a previous run's secret never scrubs a later unrelated message.
3. Absent a registered secret, URL user-info sections are still redacted.
4. No credential below the redaction floor can exist in a `jconf` configuration, because it is rejected at load (AC-08). `jmmail`'s existing floor is outside this feature's scope and keeps its current behaviour.

## Proving tests

| Case | Expected |
| --- | --- |
| synthetic token in a failing HTTP call, all three formats | token absent from stdout and stderr |
| URL with password in user-info, connection failure | password absent, host present |
| error raised before config load, URL on the command line | user-info redacted |
| two-character configured token | configuration failure naming the shortest accepted token, no request attempted |
| `jmmail` two-character registered secret | unchanged behaviour, covered by the ratifying test |
| secret that is a substring of the instance host name | rest of the host text intact |
| registry reset between cases | a stale secret does not scrub a later message |
