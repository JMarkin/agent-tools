---
title: No in-process JS solver
type: decision
sources: [S001, S002]
updated: 2026-11-14
---

# No in-process JS solver

WAF challenge pages (Cloudflare, Akamai) ship obfuscated JavaScript that
computes a token. The reference implementation executes it in an embedded
engine with a DOM shim and a fetch bridge.

`jget` does not. A challenge escalates to a real Chrome instead.

## Why

- A real browser solves the challenge with a real fingerprint. An in-process
  engine has to fake `navigator`, `crypto.subtle`, canvas and timing, and each
  fake is a detection signal.
- The solver is the most fragile code in the reference: it breaks whenever the
  vendor changes the challenge.
- The browser rung already exists for other reasons, so the solver would be a
  second implementation of the same escape hatch.
- Dropping it removes a JavaScript engine, a DOM shim and a fetch bridge from
  the design.

## What still parses JavaScript-free

`embedded` extraction mines inline structured data — `__NEXT_DATA__`, JSON
payloads, script blobs — straight out of the HTML. That covers single-page apps
that ship their data with the page, without executing anything.

## What it costs

A challenge on a machine without Chrome fails with exit 4 and a hint. That is
the accepted trade: an honest failure beats a solver that silently stops working.

Recorded as a shortcut in the code: add an in-process solver only if browser
escalation turns out to be unavailable on the machines that matter.

## Related

- [Escalation ladder](./escalation-ladder.md) — rung 3 is the substitute.
- [Go library choices](./go-library-choices.md) — the browser library.
