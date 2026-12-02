# Contract: GitHub repository URL forms and refusals

**Feature**: `specs/jget-github-repos` | **Date**: 2025-12-02

This is the external part of the contract: what an agent may pass, and what it gets back when GitHub says no.

## Accepted URL forms

`<family-site-host>` is `github.com` unless the settings declare another GitHub host. Only `https` on the exact origin is accepted.

| Form | Meaning | `Kind` |
|---|---|---|
| `https://<site>/<owner>/<repo>` | repository root | `root` |
| `https://<site>/<owner>/<repo>/` | same, trailing slash | `root` |
| `https://<site>/<owner>/<repo>/tree/<ref>` | directory at the top level | `tree` |
| `https://<site>/<owner>/<repo>/tree/<ref>/<path>` | directory at `path` | `tree` |
| `https://<site>/<owner>/<repo>/blob/<ref>/<path>` | file at `path` | `blob` |
| `https://<site>/<owner>/<repo>/raw/<ref>/<path>` | same file, raw form | `raw` |
| `https://<site>/<owner>/<repo>/raw/refs/heads/<branch>/<path>` | explicit branch | `raw` |
| `https://<site>/<owner>/<repo>/raw/refs/tags/<tag>/<path>` | explicit tag | `raw` |
| `https://<raw-host>/<owner>/<repo>/<ref>/<path>` | raw-content host form | `raw` |
| `https://github.com/<owner>/<repo>.git` | clone URL; `.git` stripped | `root` |

Accepted decorations, all ignored for content: a `#L10-L20` anchor (never truncates the file), a trailing `/`, `?plain=1`, `?raw=1`.

Not accepted (previous behaviour, unchanged): `/issues/`, `/pull/`, `/wiki/`, `/gist/`, `/settings/`, `/orgs/`, `/search/`, `/marketplace`, `/notifications`, release and tag pages, a repository path that is not exactly two segments, another scheme, another port, any userinfo.

**Ambiguity rule**: the ref and the path split at the **longest existing ref prefix**, resolved through the interface. `blob/main/docs/issues/example` is the file `example` in `docs/issues` at `main`. A branch wins over a tag of the same name at equal length. A commit id shortens only after an unambiguous resolution; an invalid ref is a `not-found` refusal, never a 500-shaped guess.

## Refusal table

| Signal | Class | Exit | Message shape |
|---|---|---|---|
| `401`; `403` without a quota signal, including SSO or insufficient-scope wording | `credential` | 5 | "credential rejected by `<host>/<shape>` (source: `<source>`)" |
| `429`; `403` with `X-RateLimit-Remaining: 0`, `Retry-After`, or a recognized secondary-limit body | `quota` | 6 | "quota exhausted for `<source>`; resets at `<RFC3339 UTC or duration>`" — the clause is omitted when no header gives a time |
| `404` on repository, ref or path, from an authoritative answer | `not-found` | 4 | "not found: `<owner>/<repo>`" plus, for a repository-level 404, "or not visible to this credential"; plus, without a token, "may be private; set `[github].token`" |
| DNS, TLS, timeout, aborted connection, `5xx` | `network` | 8 | "network failure reaching `<host>/<shape>`" |

Rules:

- The classification runs on **every** answer of this path, before any content is decoded.
- A `429` or `503` is attempted **twice** by the existing transport, with or without a `Retry-After` (`jget/internal/client/client.go:83`, `Retries: 1` from `jget/internal/cli/fetch.go:500`, backoff fallback in `retryDelay`). The classifier reads the final answer; the path adds no retry of its own. A bare `5xx` other than `503` is not retried.
- Only status and headers decide a refusal. A `200` is never re-read as a login page: sniffing a body for "sign in" would refuse a source file that discusses it.
- A refusal is an error. It produces no document, no archive version, and no warning that the caller could mistake for content.
- Words such as "rate limit" or "sign in" inside a file's own bytes are not a signal; only status and headers are.
- A refusal in a batch marks that URL only; the rest of the batch proceeds.
- No refusal message contains a token, a cookie, a query string or userinfo.

## Secret rules

- The token never reaches argv. `--header Authorization: ...` keeps working for other sites but is not how the GitHub credential is supplied.
- `--print-config`, `doctor`, verbose diagnostics and every error name the credential **source**, never the value.
- An archive file never holds the token, including when a server reflects a header into its answer.
