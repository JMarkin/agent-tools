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

## Amendment Process

Amendments are approved by `Yury Markin` and recorded in the commit that changes
this file. A migration is spelled out in the same commit when the rule needs one.
