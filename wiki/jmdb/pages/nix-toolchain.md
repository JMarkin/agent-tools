---
title: Nix toolchain, package and modules
type: decision
sources: [S001, S002, S003]
updated: 2025-11-13
---

# Nix toolchain, package and modules

jmdb moved from "install Go yourself" to a flake that provides the devShell, the
package, and modules for Home Manager, NixOS and nix-darwin. The layout follows
the `go` stack of `nix-templates` (S001).

## What came from the template

`common/flake.nix` + `stacks/go/stack.nix` (S001): flake-parts, nixpkgs
`nixos-26.05`, systems `x86_64-linux`/`aarch64-linux`/`aarch64-darwin`, devShell
with `go`, `gopls`, `gofumpt`, `gotools`, `golangci-lint`, `nixd`,
`nixpkgs-fmt`. Also `.envrc` (`use flake`), `.editorconfig`, `.golangci.yml`
and the Spec Kit scaffold (`.specify/`, `.agents/skills/`, `AGENTS.md`).
The template has no `packages` and no modules — those are ours (S002).

## Package

`nix/package.nix` is `buildGoModule` with `subPackages = ["cmd/jmdb"]`,
`CGO_ENABLED=0`, and no `ldflags`: the binary carries no version string, the
version lives in the derivation name (`self.shortRev or dirtyShortRev`).
`subPackages` narrows `checkPhase` to `cmd/jmdb`, so a `preCheck` runs the real
suite — otherwise `nix build` would report "no test files" and skip every
`internal/…` test (S002).

Modules build the package with the *consumer's* nixpkgs
(`pkgs.callPackage (self + "/nix/package.nix") {}`), not ours, so a host on a
different channel does not get a glibc mismatch (S002).

## Modules

`homeManagerModules.default` owns everything per-user: `home.packages`,
`JMDB_URL`/`JMDB_BUDGET` via `home.sessionVariables` and a declarative
`~/.jmdb/config.toml`, rendered as TOML by `pkgs.formats.toml`. The agent skill
ships inside the package (`$out/share/jmdb/skills/jmdb/SKILL.md`); the agent
config points its skills list at `$out/share/jmdb/skills` — the module writes
nothing into `$HOME` besides the connections file.

`nixosModules.default` and `darwinModules.default` point at the *same*
`nix/system.nix`: it uses only `environment.systemPackages` and
`environment.variables`, which both systems have. Connections are home files, so
the system modules do not offer them — a system module cannot know whose `$HOME`
to write (S002).

## Consequences we accepted

- `programs.jmdb.connections` writes the TOML store as a symlink into the Nix
  store, so `jmdb connect`/`use` fail with `read-only file system` while the
  option is set. Reading works, and a local `./.jmdb` still wins. Documented in
  the option description and the README (S002).
- `settings.url` goes to the world-readable store: passwords must not be in it.
  The module warns when the URL carries credentials (S002).
- `active` is asserted to be a key of `connections`; a config naming a missing
  alias fails evaluation (S002).

## See also

- [Lint gate](./lint-gate.md)
- [Packaging recipe audit](./packaging-recipes.md) — the per-tool recipes this page does not mention were deleted as unreferenced
