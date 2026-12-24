# Shared selection contract

Consumers: jconf page get and jget fetch use both packages. jmmail read uses lib/textselect only. Pass rendered UTF-8 Markdown or decoded plain message text, not transport bytes, metadata, notices or formatted stdout. Shared packages are pure: no tool imports, file I/O, auth, cache, CLI flags, limits or logging.

## lib/textselect

- Parse decimal N, A:B, A: or :B, positive and one-based. Reject signs, whitespace, zero, overflow, reversed ranges, empty endpoints on both sides, multiple colons and explicit empty input. Validate syntax before source acquisition, bounds after indexing.
- Count LF boundaries. Preserve CRLF bytes. An empty string has zero lines; a final LF terminates the current line without adding another. Include blank lines and the ending delimiter of the last selected line if present. Out-of-file requests never clamp.
- Return total line count, inclusive first and last lines and half-open byte offsets into the original input. Use the same boundaries for jconf update --lines before independent storage safety checks.

## lib/mdselect (jconf and jget only)

Use the existing Goldmark parser. Count top-level ATX and Setext headings, not nested list/quote headings or code. Heading starts at its first source line. Match case-sensitive trimmed visible inline text, including code text and link labels, excluding formatting and destinations. Reject empty section names. Each subtree ends immediately before the next heading of equal or lower numeric level or at EOF. Use textselect boundaries.

TOC rows are start:end, one space, level-count hashes, one space, plain single-line title, LF. Collapse line breaks in titles to spaces. Include duplicate headings in document order. No headings yields an empty outline. A section includes its heading and descendants, with original bytes. Missing or duplicate name returns an error.

## Adapter rules

At most one selector. Reject duplicate selector flags rather than silently accepting the last value. Report invalid input, missing, ambiguous or out-of-range selections as usage (2) without payload or destination changes. Source and guard failures retain their own classification. A source may already be transport-limited; select only available bytes and preserve truncation signals. Presentation may add an ending LF per existing renderer. No flags means no new selection behavior.
