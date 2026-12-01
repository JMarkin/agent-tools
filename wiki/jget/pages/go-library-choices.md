---
title: Go library choices
type: decision
sources: [S001]
updated: 2026-11-14
---

# Go library choices

Every piece of the intended behaviour had to be matched to a Go library. Where
Go cannot match the reference exactly, the page says so.

| Need | Chosen | Rejected and why |
|---|---|---|
| TLS/H2/H3 fingerprint | [azuretls-client](https://github.com/Noooste/azuretls-client) | `enetx/surf` (wider API for one job), raw `utls` (ClientHello only; H2 SETTINGS and header order stay ours), plain `net/http` kept as `--no-impersonate` |
| Browser cookies | [sweetcookie](https://github.com/steipete/sweetcookie) | `browserutils/kooky` (older, unstable API), hand-rolled AES-CBC + Keychain |
| Signature guard | [yara-x/go](https://pkg.go.dev/github.com/VirusTotal/yara-x/go) | `hillu/go-yara` (needs libyara installed), shelling out to a `yara` binary |
| Article body | readeck fork of `go-readability` | `go-shiori/go-readability` (superseded, pinned to Readability.js v0.5) |
| HTML to markdown | [Kaufmann html-to-markdown v2](https://pkg.go.dev/github.com/JohannesKaufmann/html-to-markdown/v2) | `jaytaylor/html2text` (unmaintained, text not CommonMark), `xberg-io` (Rust core behind cgo) |
| PDF | [pdf_oxide/go](https://pkg.go.dev/github.com/yfedoseev/pdf_oxide/go) | `pdfium` bindings (large native runtime), `ledongthuc/pdf` kept as fallback |
| Browser render | `chromedp` | `rod`, `playwright-go` (downloads browsers, needs Node) |

## The two cgo dependencies

`yara-x/go` and `pdf_oxide/go` need a C toolchain. Accepted because the
alternative for the signature guard is an external `yara` binary, and the guard
is the one feature that must always work. `pdf_oxide` has a `purego` read-side
backend if Linux builds become a problem; `ledongthuc/pdf` swaps in behind the
same interface.

## The tokenizer shortcut

No tokenizer dependency. Tokens are estimated at `ceil(bytes / 4)` and the
estimate is exposed. `pkoukk/tiktoken-go` was rejected: 1.6 MB of BPE tables,
model-specific, wrong for non-OpenAI callers.

## Reusing an existing fetcher

[`agent-fetch`](https://github.com/firede/agent-fetch) (MIT, v0.5.0) already does
readability, markdown conversion, a browser fallback and batch JSONL, with
almost exactly this dependency set. It was not adopted: it has no browser
cookies, no credential-scoped caching, no TLS fingerprinting, no site providers,
no guards, no archive and no sessions. Extending it would mean owning an
unfamiliar package layout for a feature set larger than the library.

Two ideas were taken: the escalation ladder (see
[Escalation ladder](./escalation-ladder.md)) and network-idle capture instead of
a fixed delay.

## Where the gap remains

azuretls emulates HTTP/2 less completely than the Rust reference. A loopback
fixture hashes SETTINGS plus header order behind a build tag, so a library
upgrade surfaces as a test failure instead of a silent behaviour change.
