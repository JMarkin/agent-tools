# Research: shared `config` and `auth status` commands

**Feature**: `specs/tool-config-auth/spec.md` | **Date**: 2026-02-14

All unknowns from the plan's Technical Context, resolved. Format: Decision / Rationale / Alternatives.

## R-01: Where the shared code lives

**Decision**: one new package `lib/configcmd` for the Cobra surface, plus new files in the existing `lib/config` (`document.go`, `setup.go`, scope in `config.go`) and `lib/secret` (`rbw.go`, `status.go`). Each tool adds one adapter file `internal/cli/config_commands.go`.

**Rationale**: the constitution allows `lib/` for code at least two tools need byte for byte. Locating, atomic writing, the TOML document operations, the prompt loop and the command surface are identical in all four tools; the key sets, defaults and required fields are not, and stay local. `lib/config` already owns location and writes, so extending it is smaller than a parallel package.

**Alternatives**: (a) everything in `lib/config` — mixes a document model and a terminal wizard into a package that currently only resolves paths and writes bytes, and pushes `lib/config` past the complexity limits; (b) a per-tool implementation — four copies of merge, safety and prompt logic, which is exactly the duplication being removed.

## R-02: Key discovery for `config show` and `config set`

**Decision**: no reflection. Every tool adapter returns its effective settings as `map[string]any`, produced by reusing the tool's own loader and defaults (marshal the defaults struct, then merge the file document over it). `config set`/`unset` operate on the raw TOML document, not on the struct.

**Rationale**: `toml` tags do not encode dynamic names (`accounts.<name>`, `targets.<name>`, `connections.<alias>`), array-of-table indices, or which keys are credentials. Reflection would give the union of field names and nothing else, and would break on `map[string]*Account`. Building the map from the tool's existing loader also makes the reported values the values the tool really uses, including jget's env and flag overrides.

**Alternatives**: reflection over struct tags (cannot name dynamic entries or secret keys); a hand-written key list per tool (a second schema to keep in sync — rejected); deriving keys only from the file (invisible defaults and unknown-key problems).

## R-03: Write algorithm and its guarantees

**Decision**: read the destination into `map[string]any`; apply `key=value` assignments parsed as TOML scalars (falling back to a literal string); serialize the whole map back; replace atomically via a new `lib/config.WriteAtomic` (`0600` temp file in the same directory, `rename`). Deleting uses the same path.

**Rationale**: this is the only approach that keeps keys the tool does not understand, which the spec requires (FR-005). It also costs no new dependency. A struct round-trip would erase unknown keys; a line-oriented edit would have to parse TOML anyway.

**Alternatives**: struct marshal (drops unknown keys, silently changing the user's file); AST/comment-preserving edit (`pelletier/go-toml/v2` has no writer, so this means a new dependency and a new failure surface — the `config edit` escape hatch covers the same need for free).

**Known limit, documented, not fixed here**: the write is atomic per file but not a lock; two concurrent writers can lose one update. Comments and key order are not preserved by programmatic writes.

## R-04: Secret-safety of a write

**Decision**: reuse `lib/config.SecretAllowed`, but fix its fail-open hole first: an unknown git state (no `git` binary, `git rev-parse` error) must count as *not safe*, so a secret is never written where it might be published. Local scope creates the directory and its ignore file before the secret check, and the check covers the file name and the temp-name glob (`TempNameShape`).

**Rationale**: today `queryGitIgnore` returns "not a work tree" for every git failure, which reads as "nothing can be committed here" and lets a secret into a directory that may well be a repository for a user whose `git` is missing from `PATH`. The spec (FR-010) makes the refusal a contract, so the underlying check has to fail closed.

**Alternatives**: keep the current behaviour (a secret can land in an unignored file); always refuse secret writes outside `--global` (over-correction; a plain directory is genuinely safe).

## R-05: Destination selection with `--global` / `--local`

**Decision**: a new `Scope` type and `LocateScope(tool, explicit, scope)` in `lib/config`. Default = today's `Locate` result, except when nothing exists: use the user-level XDG path (today's missing-fallback can be the project path). `--global` = user-level XDG/home path. `--local` = `./<tool.Project>/<tool.File>`. Either flag combined with `--config` or the tool's config environment variable, or both flags at once, is a usage error before any filesystem change.

**Rationale**: `Locate` remains the single owner of search precedence, so the write path cannot drift from the read path. Ordinary loads and the existing implicit setup triggers keep calling `Locate`, which the spec requires (FR-015).

**Alternatives**: git-style `--global` default (a write would silently land in the home directory for a project that already has a local config); always writing to the resolved path (no way to create a local file for a tool that currently resolves to home).

## R-06: Keyring backend `rbw`

**Decision**: add `secret.RBW(service, account)` calling `rbw get <service> <account>` through an argument vector (`<service>` is the entry name, `<account>` the entry's user — `rbw get [OPTIONS] <NEEDLE> [USER]`, verified against `rbw 1.15.0 --help`), with a 2-second context deadline, its own process group, no stdin, discarded stderr, and stdout trimmed of the trailing newline as the macOS backend already does. `--raw` is **not** used: on `rbw 1.15.0` it means "display output as JSON", not "print the password", so it would return a JSON blob as the credential. A locked vault is detected from the exit status and reported as `ErrLocked`, never by waiting. Add a composite `secret.Chain` lookup that tries `rbw`, then the macOS `security` keychain, and returns the first hit. Missing binary, locked vault, timeout, empty output and any other error all fall through to the next source. jmmail, jmdb and jconf stop passing `secret.Keychain` and pass `secret.Chain` instead.

**Unlocking is out of scope, measured**: `rbw unlock` drives `pinentry` through a detached `rbw-agent` daemon, so driving it from another process neither prompts reliably nor keeps the terminal usable.

**Probe evidence** (`/tmp/rbw_unlock_probe.py`, `rbw 1.15.0`, real terminal, `pinentry-curses` and `pinentry-tty`):

- `rbw unlocked` exits 1 in 0.0 s with `agent is locked`, and also with `agent not running` — a fast, usable pre-check whose exit code is not lock-only.
- `rbw get <needle> [user]` on a locked vault exits 1 in 0.01–0.06 s — **it does not hang** and it does not say "locked". Lock detection therefore comes from the follow-up `rbw unlocked` call, never from the read's stderr alone.
- `pinentry` does not accept `/dev/tty` as a fd: with the child in its own session it fails with `No such device or address`, with piped stdio it reports `pinentry cancelled`, and with `pinentry-curses` without a controlling terminal, `Inappropriate ioctl for device`.
- With the caller's real stdio, `rbw stop-agent` followed by `rbw unlock` **does** reach the prompt — and then rejects a correct master password three times (`Password is incorrect`) and leaves the terminal without echo until `stty sane`. This is a known rbw defect, not our misuse: [rbw#352](https://github.com/doy/rbw/issues/352) documents that `pinentry-tty` is not killed when the client gets SIGINT, because `rbw-agent` runs in another process group and never sees the signal, so pinentry keeps `/dev/tty` and keystrokes race the shell (`attempt 2/3`, `attempt 3/3`); [rbw#354](https://github.com/doy/rbw/issues/354) shows the same garbage input when an agent is shared. Unlocking from a child process is therefore unsafe, not merely awkward.
- Consequence: the tools never unlock. The read path classifies (`rbw unlocked`) and reports; the diagnostic tells the user to unlock in their own terminal. This also keeps every command non-interactive, which the constitution's Principle I requires.
- Alternatives reviewed and rejected for this feature: the official `bw` CLI (non-interactive through `BW_SESSION`/`--passwordenv`, but `bw get password` matches by search string, so the `service`/`account` addressing the tools already use does not map onto it, and the session key is another secret to store); `bws` Secrets Manager (no unlock at all, but a separate product with its own plan, projects and a machine-account token — not a reader for a personal vault); `secret-tool` (libsecret: not Bitwarden). Keeping one read-only `rbw` backend is the smallest change that satisfies the spec.

**Rationale**: `Lookup` is already the seam, so a composite is a one-line change at each call site. Bounding the call keeps a locked Bitwarden vault from stalling a CLI that agents call. A golden test pins the exact `rbw` stdout shape (a bare password line) so a future flag change cannot silently ship a JSON body as a credential.

**Consequence for `Resolve`**: the required order is keyring → environment → file, but `Resolve` currently checks the environment *before* the keyring argument it is given. Swapping in `Chain` alone would therefore leave the required order unimplemented while `auth status` reported it. The plan changes `Resolve` itself to keyring-first and updates the three call sites together (spec FR-019 is a deliberate behaviour change).

**Alternatives**: `secret-tool` (the Secret Service CLI) — not installed on the target machine and not what the owner uses; writing `rbw` support into `Resolve` (leaks into every caller and every test); a Go library for Bitwarden (new dependency, new sync state).

**Behavior change to test**: for a trusted config, a keyring entry now wins over an environment variable where previously the environment won (spec FR-019). Two existing tests assert the old order and must be inverted with the code: `lib/secret/secret_test.go` (`TestResolvePrefersEnv`) and `jmmail/internal/cli/deps_test.go` (`TestTrustedConfigPrefersTheEnvironment`).

## R-07: `auth status` shape

**Decision**: `secret.Credential{Name, EnvName, Service, Account, ConfigKey, ConfigValue, Trusted, Required}` and `secret.Status` reporting ordered sources with availability and the winner, never a value. Sources are `rbw`, `security`, `env` and `file` only: a command-line credential is not a lookup the status command can observe, so it stays out of the contract (it is still reported as the `flag` origin of `config show`). `configcmd` prints one block per credential: source name, and one of `selected`, `unavailable`, `not applicable (untrusted config)`, `not tried`.

**Rationale**: resolution is currently invisible and the four tools already answer parts of it in their own words (`jmmail/internal/cli/status.go:48`, `jconf` token hints, `jmdb` password hints). One shape removes the guessing, and reporting `not tried` after a winner is what stops the output from implying a later source was consulted.

**Alternatives**: reusing each tool's existing status text (four different shapes, none covering the keyring); reporting only the winner (still hides why a source was skipped).

## R-08: `config show` output and masking

**Decision**: stdout carries `path = <path>` first, then flattened `key = value # origin` lines sorted lexicographically, origins `file`, `default`, `env`, `flag`. Masking is by adapter predicate over the key path **plus** a conservative default pattern (`password|token|secret|passwd|pwd|api_key|credential|auth`) applied to unknown keys, and detection of userinfo inside any string value.

**Rationale**: the constitution puts payload on stdout and diagnostics on stderr, so the listing is payload and prompts are not. Conservative masking of unknown keys is the only safe default when the tool cannot classify a key; it costs a little legibility and prevents a disclosure. Path detection catches the `.netrc`-style URL password that no key name reveals.

**Alternatives**: never masking unknown keys (a `config set db.password` on a tool that does not know the key would print it back); masking everything unknown (the command stops being useful); showing raw structured values (nested secrets escape flattening).

## R-09: Replacing the two bootstrap implementations

**Decision**: `lib/config/setup.go` gains `SetupField`, `SetupNotice`, `SetupBuild` and `RunSetup`. Each tool keeps its field labels, validators, retry counts and post-write diagnostics, expressed as fields plus a builder, and exposes them through `config init` only. The implicit setup in `jconf/internal/cli/prompt.go` and `jmdb/internal/cli/bootstrap.go` is removed: both files go, the two triggers (`jconf/internal/cli/client.go:20`, `jmdb/internal/cli/root.go:119`) become the "no config at <path>" failure with a `config init` hint, and their tests are rewritten to assert the new failure.

**Rationale**: the two copies differ only in their labels, their validation rule and the document they build. The owner's decision is that nothing sets a tool up implicitly any more, which also settles the constitution's Principle I without an amendment: no ordinary command prompts.

**Alternatives**: keep the implicit triggers (rejected by the owner: a prompt in the middle of an ordinary command); three code paths for one job (wizard, implicit, editor).

## R-10: Editor path

**Decision**: `config edit` resolves `$VISUAL`, then `$EDITOR`, splits the value on whitespace, runs it without a shell, and validates the file by parsing it after exit. No editor and no terminal ⇒ usage error before touching the file.

**Rationale**: no new dependency, and the only supported way to keep comments (see R-03).

**Alternatives**: a Go TUI editor inside the CLI (a whole product for one escape hatch); `xdg-open` (not an editor).

## R-11: Packaged configuration

**Decision**: delete the `home.file` blocks from `nix/home-manager/jmdb.nix` and `nix/home-manager/jmmail.nix` (jmdb: `connections`, `active`; jmmail: `settings.config`), keep every `sessionVariables` block, and leave `jget.nix`, `jconf.nix` and all `nix/system/*.nix` untouched. No migration path, no deprecation note: the project has no external consumers.

**Rationale**: a store symlink is read-only, so every new write path would fail there; the owner confirmed packaged config files are not wanted for these tools.

**Alternatives**: keep the options and let writes fail with a hint (a documented dead end); write to a user path and shadow the symlink (two sources of truth).

## R-12: Test seams and what must not be touched

**Decision**: new package-level seams for editor invocation, subprocess runs (`rbw`, `security`), context deadline, filesystem failure injection and git state; reuse the existing `lib/config.Console` `Line`/`Hide`/`Promptable`/`OpenConsole` and `lib/secret` `Lookup` seams. No unit test may reach the network, a real keyring, a real editor or a controlling terminal.

**Rationale**: the existing suites already swap `keychainLookup`, `runSecurity`, `Promptable` and `IgnoreState`; the new code follows the same pattern instead of inventing a framework.

**Alternatives**: `httptest`-style fake binaries on `PATH` (fragile, platform-dependent).

## Version and dependency facts

- Go module `git.jmarkin.ru/jmarkin/agent-tools`, `go 1.26.10`, toolchain on the machine `go1.27.4`.
- `github.com/pelletier/go-toml/v2 v2.4.3` (parse + marshal, no AST writer), `github.com/spf13/cobra v1.10.2`, `golang.org/x/term`.
- `rbw 1.15.0` installed at `~/.nix-profile/bin/rbw`; `secret-tool` absent.
- Lint gates from `.golangci.yml`: `gocognit` 15, `gocyclo` 10, `funlen` 100.
