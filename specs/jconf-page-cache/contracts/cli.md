# jconf, jget and jmmail CLI contracts

[Shared selection semantics](selection.md) apply to supported flags on each command.

## jget fetch <source>

Allow one of --lines, --toc or --section for successful non-raw rendered results: web, Git/Gist, stdin, local files and archived reads (including offline, --at and 304). Select from the rendered body, not original file line numbers. Reject --route-only, --raw-html, --diff, effective --focus or --json-path with a selector before fetching. If the result resolves to raw, return usage after normal acquisition and checks, without output or destination mutation. Do not bind these flags to context or submit.

Keep the existing schema, cache keys, archive contents, guard evidence, headers, warnings and credential scope. Selection alone is not truncation. For stdout, apply the user's positive --max-tokens budget to the selected body via output.Truncate. Recalculate Tokens for emitted Markdown; Truncated is incoming truncation OR budget cut. For -o use the entire selection in the requested format without applying the presentation budget. Serialize as usual for md, --meta, JSON and JSONL. Do not add jconf tags or path fields. No selectors: unchanged behavior including existing -o budget rules.

With selectors, active guard bypass is incompatible (2). For any findings report counts to stderr without content, even with -o or --meta. A failed or incomplete guard run on the actual source returns 9 for selectors, without writing payload or archiving a selected result. Do not treat legacy, bypassed, projected, mismatched-policy or damaged archive entries as verified. Fetch anew online without validators; if offline or --at cannot confirm the selected candidate, refuse (9). Missing or credential-ineligible archive entries retain miss semantics (11); do not reveal another identity's entries. For selected -o require a new regular file outside the archive, mode 0600. Reject unsafe or existing paths without overwriting (2); I/O failures remain failures.

## jmmail read ID [--lines RANGE | --toc | --section NAME]

Apply [range semantics](selection.md) to decoded plain BodyText only, including text from HTML. Keep existing short ID and prefix lookup, --folder, --no-attachments, conversion notes, text, JSON and JSONL. Choose one selector. Use shared Markdown navigation on decoded text. For HTML, render h1 through h6 as Markdown headings from the body MIME part without changing ordinary reads or cached plain text. If raw HTML MIME is missing, fetch it only when sync permits; offline return 4. Never infer headings from prose. An absent outline yields an empty body; a missing or ambiguous section returns 2. Validate range syntax and duplicates before sync. Bad ranges return 2. With --sync never and a selector, use only cached content; missing or empty BodyText returns 4 without connecting. Other modes may obtain the full MIME read-only. Propagate actual backend or parsing errors on that path; an empty decoded body returns 4.

Select first, then --body-bytes (default 4000, nonpositive unlimited), then JMMMAIL_BUDGET on the complete encoded response including newline (empty, 0 or -1 unlimited). Invalid budget or one too small for mandatory metadata returns 3 without payload. Never reduce headers or attachment metadata to fit. Actual shortening emits a body truncation note on stderr and sets message.truncated in structured output. Selection alone is not shortening. Keep message.body_text limited to the view. After successful output, save complete newly fetched body and MIME as one atomic update or warn without changing success. A short or failed selected stdout write returns 1 without saving a lazy load. Ordinary read without a selector keeps existing behavior, including the headers-only fallback. No new mail cache, write operation or credentials.

## page get <ref> or --space SPACE --title TITLE

Existing ID, URL and tiny-link forms remain. Use one configured server per target. Local lookup never follows a foreign URL. Exact unique space/title match required for offline and fallback. Default output retains the two metadata lines followed by extra metadata lines and then body. JSON and JSONL preserve existing fields and add structured metadata.

| Flag | Contract |
|---|---|
| --offline | Only valid local snapshot. No upgrade check, token, Vault or HTTP. Missing: NotFound. |
| --no-cache | Direct current request, allow explicit -o outside cache with alias checks, no snapshot lookup, publication or fallback. Conflicts with --offline and --path. |
| --path | Metadata with absolute Markdown path only, JSON body empty. May combine with --offline. Reject -o, selectors or storage. |
| --lines N, A:B, :B, A: | Single one-based inclusive selector. Reject zero, overflow, inverted, empty and out-of-file bounds. Count blank lines, not a phantom line after final LF. Preserve original line endings in selection. |
| --toc | Document-order rows: start:end, space, heading level in hashes, space, plain title. Empty if no headings. |
| --section NAME | Exact case-sensitive plain heading, unique. Include heading and descendants up to next heading of equal or lesser level. |
| -o FILE | Existing output behavior, saving complete selection or body without tags. Never overwrite managed cache files. |

Only one selector. All three are Markdown-only. Raw storage still reads original XHTML. Invalid inputs: usage (2). Keep existing metadata and JSON body behavior for -o. No selection on --path. Use --max-bytes 0 for unlimited stdout.

## Status payload

Text: tags=:hit :partial, then path=<absolute path> when available, then lines=2:6 total_lines=120 for a bounded selection. TOC reports total_lines only. JSON/JSONL: tags array of colon-prefixed strings, path string when available, integer line_start, line_end and total_lines as applicable. Path always references the complete Markdown, never the fragment. Preserve existing version and updated fields. Replay the original dropped-element name list on cached Markdown reads, not just its count. A reload below a successful probe is an upstream failure, not a refresh.

Exactly one primary tag: :miss (first load), :hit (confirmed), :refreshed (replacement), :offline (explicit local), :no-cache (bypass), :stale (remote failure). Append :error:<HTTP status> or :error:timeout, :error:network, :error:upstream for stale. Then :partial for any selector, :truncated for stdout reduction. A lower version for the same ID returns :stale :error:upstream, exit 0, without replacement. No raw error strings. Remote failure during probe or download with a usable matching snapshot returns exit 0, even for 401/403/404. Without one keep the original error. Config, credentials resolution, filesystem and usage failures are not remote page failures. A cache failure on explicit cached get fails the command; incidental saves only warn.

Reserve tags and truncation indication before shortening body, then optional metadata. Preserve --path result or fail. If the minimum safe response will not fit, exit 2 without payload or -o. Preserve UTF-8, structured syntax and existing truncation diagnostics. Never change unrelated command envelopes.

## page update <ref>

Keep current --section and whole-page forms. Add either:

- --lines SELECTOR with existing nonempty Markdown body source (including --body-file). Same range syntax; replace only verified whole plain paragraphs.
- --old-text TEXT --new-text TEXT, no other body. Both flags required. Old nonempty, new may be empty. Match once literally in Markdown within one lossless plain source text span. Escape replacement as text.

New forms require an ID or ID-bearing URL (no title lookup). For preview and publish reject foreign origins or paths outside the configured context before extracting the ID (exit 2, no page requests). New forms require --version N > 0 and exclude each other, --section, raw storage and title/parent changes. Respect minor/comment options. Missing, multiple or unsafe spans: usage (2), no PUT. Stale pin or update conflict: 7. --dry-run performs live validation and emits existing preview without publication or cache changes. Pass --max-bytes 0 for complete preview. A refresh below the confirmed version is a refresh failure. Success preserves existing output; refresh failure invalidates only revisions below the confirmed version and warns on scrubbed stderr including any removal failure, still exit 0. A failed copy attachment transfer preserves its original error and skips snapshot updates even if the destination exists. Never retry a publish or follow page update redirects, including same-origin 307/308. No stale/offline write mode.
