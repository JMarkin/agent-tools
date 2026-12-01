---
title: Implementation map
type: component
sources: [S005, S006, S007]
updated: 2026-11-17
---

# Implementation map

What the code actually does today, where each piece lives, and where it departs
from the plan. This page exists because the rest of the wiki describes the
design; the shipped tree is the other half of the truth.

## Packages

| Package | Job | Notable entry points |
|---|---|---|
| `internal/cli` | command tree, flags, exit codes, rendering | `NewRoot`, `Main`, `fetchOne`, `render` |
| `internal/client` | guarded HTTP: azuretls or `net/http`, body cap, retries, SSRF | `New`, `Do`, `Guard` |
| `internal/fingerprint` | browser profiles and the 14-day version cache | `Generate`, `Cache.Profile` |
| `internal/cookies` | browser cookie reads, name-only listing, keychain policy | `Load`, `LoadGuarded` |
| `internal/session` | named AES-256-GCM jars | `Store.Save/Load` |
| `internal/archive` | paths, append-only versions, freshness, walk, diff | `Append`, `Evaluate`, `Versions`, `Forget` |
| `internal/fetch` | the ladder and the cache decision | `Fetcher.Fetch` |
| `internal/content/*` | dispatch, HTML, quality, embedded, PDF | `html.Convert`, `quality.Classify`, `embedded.Extract` |
| `internal/guard` | ingest detector, signature engine, redaction | `Scan`, `Engine` |
| `internal/site` | registry and ten providers | `New`, `Registry.Extract` |
| `internal/plugin` | `plugins.toml` CSS and binary extractors | `Load`, `NewDocument` |
| `internal/browser` | Chrome discovery, chromedp render | `Discover`, `Renderer.Render` |
| `internal/auth` | form login and TOTP | `Login`, `TOTP` |
| `internal/output` | envelope, renderers, token estimate | `Envelope`, `Truncate` |

## Ladder as built

The plan named three rungs; the code has five stop points, in this order:
`markdown` (native), `provider`, `static`, `embedded`, `browser`. The provider
rung runs before static extraction, because a site adapter knows the page better
than a generic extractor. `raw` is the sixth mode, used for unsupported types
and `--raw-html`.

Escalation still happens only on a rejected classification: `thin`,
`login_wall`, `error_page`, `challenge`. A challenge with no escalation
available returns exit 4 and a hint.

## Deviations from the plan

Deliberate, recorded here so the design pages stay honest.

1. **Signature guard is built-in, not yara-x.** The native `yara_x_capi`
   library is not in the devShell, so `guard.Signatures` implements
   `guard.Engine` with literal and regular expressions. The interface exists so
   the yara-x binding can replace it without touching the pipeline.
2. **PDF uses the pure-Go reader.** `github.com/ledongthuc/pdf` sits behind
   `pdf.Extractor`; `pdf_oxide` needs a native installer and CGO flags that a
   plain `go build` does not have.
3. **`internal/browser` is exempt from the 80 % coverage gate.** Reaching it
   needs a real Chrome; a loopback CDP fake is not worth maintaining. The
   renderer's error paths and discovery logic are covered.
4. **`--http3` sends one QUIC SETTINGS profile** for every browser and falls
   back to HTTP/2 once when QUIC is filtered.
5. **Identical bodies were stored again** (S005). *Superseded:*
   `revalidateIdentical` now bumps `validated_at` instead of appending — it
   compares the full markdown, or the body hash when no validators arrive
   (`internal/fetch/fetch.go:253`, S007).

`nix build .#jget` was verified after this page was written: the derivation
builds with `CGO_ENABLED=0` and a real `vendorHash`, and the binary reports the
version from `ldflags` (S005).

## Testing shape

`httptest` fixtures and golden files for everything except the live suite, which
lives behind `-tags=live` and owner-run. Golden files cover twelve HTML
pages, ten providers, one PDF, and every guard rule. The archive tests pin the
same-millisecond collision rule, half-written versions, and the credential
split.

## Related

- [Escalation ladder](./escalation-ladder.md) — the concept behind the rungs.
- [Prompt-injection guards](./prompt-injection-guards.md) — what the rules do.
- [Credential-scoped cache](./credential-scoped-cache.md) — the fingerprint rule.
- [Response options never shape the archive](./response-shaping-vs-storage.md) — what 002 fixed (S006).
