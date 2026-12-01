# Wiki Schema

This file defines how this wiki is structured and maintained. Edit it to
change the rules; `/speckit.wiki.*` commands read it before writing anything.

## Scope
1. Everything we learn about shipping `jget`: the fetch ladder, the browser
   cookie and fingerprint stack, the append-only file archive, the two guards,
   and the Go libraries that make each piece work.

## Page types
| Type | Holds | Example title |
|------|-------|---------------|
| concept | domain ideas and definitions that outlive any feature | "Escalation ladder" |
| decision | choices made, alternatives rejected, and why | "Why a file tree over SQLite" |
| component | how a part of the system actually works | "Credential fingerprint" |
| reference | distilled external facts (APIs, papers, vendor limits) | "Chrome cookie encryption" |
| howto | procedures that took effort to figure out | "Reading Safari cookies" |

## Rules
- Pages live in `pages/`, one topic per page, kebab-case filenames.
- Every synthesized claim cites a source ID from `sources.md` (e.g. `(S003)`).
- Pages cross-reference with relative links: `[title](./other-page.md)`.
- A page that outgrows 600 words is split, and both halves link to each other.
- Conflicting claims are kept side by side under a `> ⚠ conflict:` marker
  until resolved — never silently overwritten.
- Frontmatter per page: `title`, `type`, `sources`, `updated` (ISO date).

## Maintenance workflows
- Grow: `/speckit.wiki.ingest <source>` — the only way knowledge enters.
- Use: `/speckit.wiki.query <question>` — answers come from pages, cited.
- Check: `/speckit.wiki.lint` — drift, orphans, contradictions, staleness.
- Resume: `/speckit.wiki.status` — the session-resume entry point.
