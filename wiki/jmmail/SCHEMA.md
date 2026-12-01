# Wiki Schema

This file defines how this wiki is structured and maintained. Edit it to
change the rules; `/speckit.wiki.*` commands read it before writing anything.

## Scope
1. Everything we learn about shipping jmmail: the Go CLI, its mail backends
   (EWS and IMAP), the SQLite cache, the Nix packaging and the module surface
   other hosts consume.

## Page types
| Type | Holds | Example title |
|------|-------|---------------|
| concept | domain ideas and definitions that outlive any feature | "Message identity" |
| decision | choices made, alternatives rejected, and why | "Why FTS5 over LIKE" |
| component | how a part of the system actually works | "Sync marker" |
| reference | distilled external facts (APIs, papers, vendor limits) | "EWS FindItem paging" |
| howto | procedures that took effort to figure out | "Keychain setup" |

## Rules
- Pages live in `pages/`, one topic per page, kebab-case filenames.
- Examples use `example.com`; no real hosts, addresses or domains.
- Every page lists its sources from `sources.md`.
