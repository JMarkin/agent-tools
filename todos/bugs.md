# Bug candidates

Static review only. Reproduce each issue with synthetic data before fixing it. Priorities reflect potential impact, not confirmed exploitability. Preserve existing CLI contracts unless a specification authorizes changes.

## Security and data integrity

- [ ] **jconf: secrets in errors.** Audit `jconf/internal/cli/root.go`, `jconf/internal/config/config.go`, and HTTP error paths for URLs containing credentials and configured tokens. Errors appear to reach output without centralized scrubbing. Reproduce with fake secrets; cover text and JSON output. Compare the existing scrubber in `jmmail/internal/errs/errs.go`.
- [ ] **jget: SSRF address coverage.** Review `jget/internal/client/ssrf.go` for IPv6 transition addresses, including NAT64 and 6to4 embeddings of private addresses. Confirm actual network reachability and policy before changing validation; add targeted tests.
- [ ] **jmmail: IMAP UIDVALIDITY changes.** Investigate whether a full resync removes obsolete cached messages after UIDVALIDITY changes and whether the full-sync completion path runs. Test against a simulated mailbox reset and verify cache consistency.
- [ ] **jmmail: malformed cache size.** Investigate whether an invalid `max_cached_mime` becomes an unlimited cache instead of a configuration error. Add validation and regression tests if confirmed.
- [ ] **jmdb: SQLite identifier escaping.** Inspect `RowCount` in `jmdb/internal/driver/sqlite.go` for unescaped table names. Test quoted identifiers and adversarial names; reuse the existing identifier quoting approach.

## Incorrect results and failures

- [ ] **jconf: truncated JSON.** `jconf/internal/output/output.go` can append a truncation marker to structured output. Reproduce `-f json --max-bytes` with an oversized payload. Keep machine-readable output valid and define behavior when the byte budget cannot contain a complete result; do not silently discard the limit.
- [ ] **jget: compressed body limit.** Check whether `--max-body-bytes` on oversized compressed responses returns a network error instead of the intended truncation. Test compressed and uncompressed responses and preserve bounded resource use.
- [ ] **jget: concurrent session fallback.** Inspect concurrent `context` workers and the HTTP/3 fallback for shared mutable impersonated session state. Reproduce under the race detector and synchronize or isolate state if necessary.
- [ ] **jmdb: LIMIT with OFFSET or comments.** `jmdb/internal/cli/query.go` detects only a trailing `LIMIT n`; `LIMIT 10 OFFSET 5` or trailing comments may receive an extra LIMIT. Add cases for supported SQL dialects and existing limit behavior.
- [ ] **jmdb: unknown URL schemes.** `jmdb/internal/driver/driver.go` may treat unknown schemes as SQLite paths. Reject unsupported URL schemes without breaking valid SQLite paths, including platform-specific paths.
- [ ] **jmdb: PostgreSQL dollar-quoted SQL.** Check whether `exec-file` splits semicolons inside dollar-quoted statements. Add tests for tagged and untagged strings before changing the splitter.
- [ ] **jmmail: quoted-printable content.** `jmmail/internal/mime/mime.go` appears to decode base64 but not quoted-printable. Test encoded bodies, soft line breaks, and malformed payloads.
- [ ] **jmmail: text attachments.** Check `jmmail/internal/mime/mime.go` for text parts with `Content-Disposition: attachment` being treated as message bodies. Test listing and retrieving text, CSV, and calendar attachments.
- [ ] **jmmail: invalid enum flags.** Identify enum flags that silently fall back on invalid input. Confirm current behavior and reject invalid values without changing valid values or output contracts.
- [ ] **jconf: redirect host comparison.** `jconf/internal/confluence/client.go` compares redirect hosts as raw strings. Check case-only changes and port changes against intended credential-forwarding security policy; never forward credentials to an untrusted origin.
- [ ] **jget: DNS address fallback.** `jget/internal/client/ssrf.go` appears to dial only the first validated DNS address. Test unreachable first addresses and safe fallback across validated addresses without DNS rebinding exposure.
- [ ] **jconf: truncation accounting.** Verify that truncation notices report the actual retained byte count, including UTF-8 boundaries and marker overhead.
- [ ] **Windows: interactive prompts.** Investigate the reported inability to use interactive prompts on Windows. Identify affected tools and terminal detection paths; reproduce on Windows before changing behavior.

## Verification

- [ ] Run focused regression tests for each confirmed issue and the project's matching Go checks. Review security-sensitive fixes separately. No tests were run for this list.
