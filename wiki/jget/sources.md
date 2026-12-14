# Source Registry

Append-only IDs (S001, S002…). Dedup key: normalized path or URL.
Sources are immutable inputs — the wiki never edits them.

| ID | Source | Type | First ingested | Last ingested | Pages touched |
|----|--------|------|----------------|---------------|---------------|
| S001 | `specs/001-agent-web-fetch/research.md` + `https://github.com/firede/agent-fetch` | file, url | 2026-11-14 | 2026-11-14 | escalation-ladder, file-archive-over-sqlite, go-library-choices, no-in-process-js-solver |
| S002 | `specs/001-agent-web-fetch/spec.md` | file | 2026-11-14 | 2026-11-14 | escalation-ladder, credential-scoped-cache, prompt-injection-guards, no-in-process-js-solver |
| S003 | `specs/001-agent-web-fetch/contracts/cli.md` | file | 2026-11-14 | 2026-11-14 | agent-output-contract |
| S004 | `specs/001-agent-web-fetch/data-model.md` | file | 2026-11-14 | 2026-11-14 | file-archive-over-sqlite, credential-scoped-cache |
| S005 | `internal/` at commit `a3724bf` (the implemented tree) | file | 2026-11-15 | 2026-11-15 | implementation-map, prompt-injection-guards, escalation-ladder |
| S006 | `specs/002-cache-correctness/` (spec, plan, research, data-model, contracts/cli, tasks) | feature-artifact | 2026-11-17 | 2026-11-17 | agent-output-contract, credential-scoped-cache, file-archive-over-sqlite, implementation-map, response-shaping-vs-storage |
| S007 | `internal/` at commit `8032cd8` | file | 2026-11-17 | 2026-11-17 | agent-output-contract, credential-scoped-cache, file-archive-over-sqlite, implementation-map, response-shaping-vs-storage |
| S008 | `specs/vault-secrets/` (spec, contracts, tasks, acceptance) | feature-artifact | 2026-12-14 | 2026-12-14 | credential-scoped-cache |
