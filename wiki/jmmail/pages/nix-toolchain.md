---
title: Nix toolchain, package and modules
type: decision
sources: [S001, S002, S003]
updated: 2025-11-13
---

# Nix toolchain, package and modules

jmmail moved from "install Go yourself" to a flake that provides the devShell, the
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

`nix/package.nix` is `buildGoModule` with `subPackages = ["cmd/jmmail"]`,
`CGO_ENABLED=0`, and no `ldflags`: the binary carries no version string, the
version lives in the derivation name (`self.shortRev or dirtyShortRev`).
`subPackages` narrows `checkPhase` to `cmd/jmmail`, so a `preCheck` runs the real
suite — otherwise `nix build` would report "no test files" and skip every
`internal/…` test (S002).

Modules build the package with the *consumer's* nixpkgs
(`pkgs.callPackage (self + "/nix/package.nix") {}`), not ours, so a host on a
different channel does not get a glibc mismatch (S002).

## Modules

`homeManagerModules.default` owns everything per-user: `home.packages`,
`JMMMAIL_BUDGET` via `home.sessionVariables` and `~/.config/jmmail/config.toml`
from `settings.config`. The agent skill ships inside the package
(`$out/share/jmmail/skills/jmmail/SKILL.md`); the agent config points its skills
list at `$out/share/jmmail/skills` — the module writes nothing into `$HOME`
besides the config file.

`nixosModules.default` and `darwinModules.default` point at the *same*
`nix/system.nix`: it uses only `environment.systemPackages` and
`environment.variables`, which both systems have. The config is a home file, so
the system modules do not offer it — a system module cannot know whose `$HOME`
to write (S002).

## Consequences we accepted

- `programs.jmmail.connections` writes the JSON as a store symlink, so
  `jmmail connect`/`use` fail with `read-only file system` while the option is
  set. Reading works, and a local `./.jmmail` still wins. Documented in the
  option description and the README (S002).
- `settings.url` goes to the world-readable store: passwords must not be in it.
  The module warns when the URL carries credentials (S002).
- `active` is asserted to be a key of `connections`; a config naming a missing
  alias fails evaluation (S002).

## See also

- [Lint gate](./lint-gate.md)
