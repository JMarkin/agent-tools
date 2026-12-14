# Wiki Schema

This schema governs the monorepo's shared knowledge. Tool-specific schemas remain
under `wiki/<tool>/` and govern their existing pages.

## Scope

1. Shared agent contracts, library boundaries and security rules across agent-tools.

## Page types

| Type | Holds |
| --- | --- |
| concept | Durable domain concepts |
| decision | Choices, rejected alternatives and reasons |
| component | Verified implementation behavior |
| reference | Distilled API and contract facts |
| howto | Reproducible operating procedures |

## Rules

- Shared pages live in `pages/`, one kebab-case topic per file.
- Every synthesized claim cites an ID from this directory's `sources.md`.
- Frontmatter includes `title`, `type`, `sources` and ISO `updated`.
- Cross-link related pages with relative links; link new pages from `INDEX.md`.
- Split pages exceeding 600 words and link both halves.
- Preserve conflicting cited claims under an explicit conflict marker until resolved.
- Treat feature artifacts as immutable source material during ingest.
- Never store credentials, tokens or their resolved values in the wiki.

## Maintenance

Use `/speckit.wiki.ingest` to add knowledge, `/speckit.wiki.query` to answer questions,
and `/speckit.wiki.lint` to check links, citations and drift.
