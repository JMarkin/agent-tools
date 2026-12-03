---
title: Packaging recipe audit
type: decision
sources: [S004]
updated: 2026-12-03
---

# Packaging recipe audit

The repo carried four per-tool recipes — `nix/package.{jmdb,jget,jmmail,jconf}.nix`
— beside the shared `nix/package.nix`. The audit asked what actually reaches them.
Nothing did, so all four were deleted (217 lines) in `d9acfe9` (S004).

## How reachability was proven

Not a filename grep: every identifier in the four files — file names,
`callPackage` targets, `pkgs.` attributes, `postInstallExtra` names — was searched
across the repository, the `flake.nix` outputs, the home-manager and system
modules, and the documented install routes, because a name-only search misses
indirect imports (S004 — research R6). The result was zero hits. The review re-ran
the search for `package.(jmdb|jget|jmmail|jconf).nix` and for
`package-jmdb|jget|jmmail|jconf` and also found nothing (S004 — review, US6).

## What is kept, and why

- `nix/package.nix`: one `buildGoModule` recipe for all four tools; the flake
  calls it from `flake.nix:52` (S004).
- `nix/home-manager/{jmdb,jget,jmmail,jconf}.nix` and
  `nix/system/{jmdb,jmmail,jconf}.nix`: every install path reaches them (S004).
- The `flake.nix` outputs themselves (S004).

So "one recipe per tool" was never the layout in use; the split files were dead
weight and are gone (S004 — `git show d9acfe9`).

## Rule for the next maintainer

Delete a recipe only when no reference exists in this repository **and** in the
documented install paths; keep a recipe that anything still reaches and record the
reference instead (S004 — spec FR-023, FR-024). No documented install path may
change with the deletion (FR-025).

## Verification, and what is still open

Every flake output builds and every module evaluates with a minimal
configuration; `tasks.md` records that green on the batch branch (S004). The
review pass did not re-run `nix build .#jmdb .#jget .#jmmail .#jconf` (no docker,
no engines there), so a fresh flake build is the remaining proof for FR-025
(S004 — review, "Not re-run here").

## Related

- [Nix toolchain, package and modules](./nix-toolchain.md) — what the surviving
  recipe and the modules do
