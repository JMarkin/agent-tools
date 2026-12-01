# AGENTS.md

Monorepo of the agent-facing CLIs: `jmdb` (databases), `jget` (URL to markdown), `jmmail` (read-only mail), `jconf` (Confluence). One Go module, one flake, one dev shell.

## Language

- Communicate with user: chat, plans, plan-mode: Russian
- Tech docs (code, context, rules, AGENT.md, CLAUDE.md, skills, specs, etc): English
- AI prompts: English
- Think: English
- User-facing docs (README): Russian

## Behavior

- **No fluff:** Delete words like *clearly, obviously, absolutely, incredibly, very, key, breakthrough*.
- **No passive voice:** Active verbs. "We updated the system", not "The system was updated by us".
- **No corporate jargon:** "help", not "facilitate synergies".
- **Short sentences:** Under 10 words when possible. One idea per sentence.
- No "Great question!", no filler, no water.
- NEVER use AskUserQuestion tool. Ask questions as plain text in chat instead.

## Layout

```
lib/{errs,text,cobrahelp}   shared, tool-agnostic
<tool>/cmd/<tool>           binary entry point
<tool>/internal/...         tool-owned code, never imported by another tool
<tool>/Makefile             the tool's own build/test/integration targets
nix/package.nix             one buildGoModule recipe for every tool
nix/home-manager/<tool>.nix, nix/system/<tool>.nix
skills/<tool>/SKILL.md      agent instructions, installed to $out/share/<tool>/skills/<tool>
wiki/<tool>/                per-tool knowledge base
specs/                      new feature specs (spec-kit); legacy per-tool specs stay in the old repos
```

Cross-tool imports go through `lib/` only. A tool never imports another tool's `internal/`.

## Commands

```bash
make build            # all binaries into bin/
make test             # go test ./... with live-engine vars blanked
make lint             # gofmt -l, go vet, golangci-lint
make jmdb-test        # any target passes through to <tool>/Makefile
make jmdb-integration # docker compose for jmdb, live env for jget
nix build .#jmdb .#jget .#jmmail
nix develop           # one shell: go, golangci-lint, yara-x, smolvm
```

`jget` builds with cgo (yara-x), so host builds need `nix develop` or the package build. `jmdb`, `jmmail`, `jconf` build with `CGO_ENABLED=0`.

Tests that need a live service skip on an empty variable:

| tool | variable |
| --- | --- |
| jmdb | `JMDB_TEST_PG_URL`, `JMDB_TEST_CH_URL`, `JMDB_TEST_SQLITE_PATH` |
| jget | live tests live in `jget/tests`, run via `make jget-integration` |

## Nix

- `nix/package.nix` takes `pname` and derives the cmd dir, skill path and binary name from it. Tool-specific needs (cgo, extra build inputs, `postFixup`) arrive through `extra`; extra install lines through `postInstallExtra`.
- One `go.sum` means one `vendorHash` for every tool. After a dependency change:
  `nix build .#jmdb 2>&1 | grep 'got:'` → paste into `flake.nix`.
- Version and jget's kitesurf identity are injected through `ldflags`; a wrong import path there silently yields an empty version. Check `<tool> version` after touching it.

## Agent contracts

Exit codes, JSON envelopes, text formats, flags, env variables and `$out/share/<tool>/skills/<tool>` paths are contracts agents already depend on. Change them only with a spec, never as a side effect of a refactor.

## Security

- NEVER ask user to write secrets in chat
- Instead: provide instructions where to store them securely
  - Local: `.env` / `envs/*.env` files, config file, macOS keychain (`security add-generic-password`)
  - CI/CD: project secret store
- ALWAYS ask before Deploy/push to main/production
- ALWAYS add secrets to `.gitignore`: `envs/*.env`, `*.key`, `credentials.json`, `secrets/`
- NEVER read `envs/*.env` files or any file containing secrets/tokens/credentials. NEVER read environment variables from running containers.
- NEVER display, log, or expose env file contents in chat output.
- Every error message passes through secret scrubbing: no password, no token.
