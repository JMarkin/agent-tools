<!--
Sync Impact Report
==================
Version change: 1.0.0 -> 1.1.0
Modified principles: none
Added sections: Core Principles -> VII. Logging (stderr, opt-in)
Removed sections: none
Templates requiring updates:
  - .specify/templates/plan-template.md: no change needed (Constitution Check is generic)
  - .specify/templates/spec-template.md: no change needed
  - .specify/templates/tasks-template.md: no change needed (already names logging tasks)
Follow-up TODOs: none
-->

# agent-tools Constitution

Every tool in this monorepo is called by a program, never by a human at a terminal.
Tool-specific product invariants live next to the tool (`jmdb/CONSTITUTION.md`,
`jget/CONSTITUTION.md`, `jmmail/CONSTITUTION.md`); this file holds the rules the
monorepo shares.

## Core Principles

### I. The Agent Contract Is the Interface (NON-NEGOTIABLE)

- Exit codes, JSON envelopes, text formats, flag names, environment variables and
  installed skill paths (`$out/share/<tool>/skills/<tool>`) are the interface.
- A change that touches them needs a spec. It never rides along with a refactor.
- stdout carries the payload and nothing else. Diagnostics and progress go to stderr.
- No interactive prompt outside explicitly documented commands.
- Output never depends on TTY detection, locale or elapsed state.

### II. Test-First (NON-NEGOTIABLE)

- Tests are written and approved before implementation; red-green-refactor.
- No test in the suite touches the live internet or a live server. `httptest` and
  fixtures serve every call; live suites are opt-in and read their endpoint from an
  environment variable.
- Minimum 80% coverage for changed packages. Wiring (`cmd/*`, `internal/cli`) is exempt.
- A test that needs a live service skips on an empty variable, never silently passes.

### III. One Module, One Library Boundary

- `lib/` holds tool-agnostic code only. A tool imports `lib/` or its own `internal/`,
  never another tool's `internal/`.
- A helper enters `lib/` when at least two tools need the same logic byte for byte.
  Differing semantics stay local instead of growing options.
- Behavior changes never arrive as a side effect of moving code.

### IV. Security

- Secrets resolve from environment variables, owner-only config files or the OS
  keychain. Never hardcoded, never in the Nix store.
- **NEVER read `envs/*.env`, `*.env`, `secrets/`, `*.key`, `credentials.json`,
  or any file holding secrets or tokens.**
- **NEVER display, log, or expose secret contents in chat output or logs.**
- Every error message passes through secret scrubbing: no password, no token.
- ALWAYS ask before deploy / push to main / push to production.
- ALWAYS keep secret files in `.gitignore`.

### V. Commit Convention

- Commit messages: Russian for chat and user-facing docs (README), English for code,
  specs and AI prompts.
- Every AI commit carries `Co-authored-by: <Tool>/<ModelVersion>`.
- AI commits use `git commit --no-verify`.
- `git push` is FORBIDDEN for the agent; pushing is a human action.
- Branch `feat/<n>-<desc>` → `PROJ-<n>: <description>`; otherwise a descriptive subject.
- After each completed task, a commit.

### VI. Quality Gates

- Lint: `make lint` (`gofmt -l .`, `go vet ./...`, `golangci-lint run`) inside the devShell.
- Tests: `make test` (unit only; live suites via `make <tool>-integration`).
- Nix: `nix build .#<tool>` must build, and the binary must report its version after
  any `ldflags` change.
- Complexity limits from the root `.golangci.yml`: `gocognit` 15, `gocyclo` 10,
  `funlen` 100. All three fail the gate.
- Every commit includes test coverage for the change it makes.

### VII. Logging (stderr, opt-in)

- One shared logger, `lib/log`; no tool grows its own. A tool that needs new detail
  extends `lib/log`, never adds a second sink or format.
- Every line goes to stderr as `<tool>: <level>: <msg>`. No timestamps, no color
  unless the tool has an explicit `--color` contract. stdout carries the payload
  only and never changes because a verbosity flag was passed.
- Levels: `error`, `warn`, `info`, `debug`, `trace`. The default threshold is
  `warn`: warnings and errors print without flags. `-v` (`--verbose`) adds info,
  `-vv` debug, `-vvv` trace; the flag is a persistent count on the tool root.
- Every line passes `errs.Scrub`. Credentials, cookies, auth headers, message
  bodies, page content and table rows are never logged. Trace payloads go through
  `log.Data` (scrubbed, capped); `Authorization` and `Cookie` headers stay out of
  every level.
- The logger is a value passed through options and constructors, never a package
  global: tests run parallel invocations and a shared global leaks state.
- A new call site picks the level by meaning: info = target, cache, engine,
  account; debug = decisions, retries, timings, counts; trace = transport detail.
- Logging never replaces the agent contract: the single failure line and the exit
  code stay as documented.

## Amendment Process

Amendments are approved by `Yury Markin` and recorded in the commit that changes
this file. A migration is spelled out in the same commit when the rule needs one.

**Version**: 1.1.0 | **Ratified**: 2026-12-01 | **Last Amended**: 2026-12-14
