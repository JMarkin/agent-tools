---
title: Escalation ladder
type: concept
sources: [S001, S002, S005]
updated: 2026-11-14
---

# Escalation ladder

`jget fetch` tries three rungs in order and stops at the first that produces
acceptable content. The caller always learns which rung won.

| Rung | What it does | `resolved_mode` |
|---|---|---|
| 1 | Sends `Accept: text/markdown`; if the server answers with markdown, return it unchanged | `markdown` |
| 2 | Fetches HTML, extracts the article body, converts to markdown | `static` |
| 2b | Mines inline structured data (`__NEXT_DATA__`, JSON payloads, script blobs) before paying for a render | `embedded` |
| 3 | Renders in a real browser over CDP, then extracts | `browser` |

Two extra modes exist outside the ladder: `provider` (a site adapter answered)
and `raw` (an unsupported content type delivered verbatim).

As built, the provider rung runs before static extraction: a site adapter that
matches the URL is tried first, and a provider failure becomes a warning before
the generic path runs (S005).

## Escalation is a decision, not a fallback

Escalation happens only when the quality classifier rejects the previous rung's
output. The classifier labels a response as `content`, `thin`, `login_wall`,
`error_page` or `challenge` (S002). `content` stops the ladder. Anything else
continues, unless the caller forbade the next rung.

`--no-browser` is absolute: no browser process is created, and a challenge ends
the fetch with exit 4 and a hint instead of a silent empty result.

## Why the caller must see the mode

A two-line body means very different things depending on how it arrived:

- `resolved_mode: "static"` with `classification: "thin"` — the page needs
  JavaScript, and rendering was unavailable.
- `resolved_mode: "browser"` with `classification: "thin"` — the render worked
  and the page really is two lines.

Without the field, an agent cannot tell a failed render from a thin page, and
retries the wrong thing. The envelope carries both fields for this reason.

## Where the idea came from

The three-stage `auto` pipeline with a quality gate comes from
[`agent-fetch`](https://github.com/firede/agent-fetch), an MIT Go tool (S001).
Its `markdownQuality` check is a 44-line heuristic; here the classifier is
richer and owns the decision. See [Go library choices](./go-library-choices.md).

## Consequences

- The cheapest rung is the default, so most fetches cost one request.
- A browser is optional infrastructure, never a requirement.
- `--readability` and `--render`-style flags survive as overrides, not as the
  primary interface.
