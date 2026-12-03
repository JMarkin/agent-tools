# Windows interactive prompts — reproduction recipe

**Requirement**: FR-018 | **Status**: `unverified` — no Windows environment is available to this feature | **Research**: R18

This document is the deliverable for FR-018. **No production code changes for this item.** The report is taken at face value as a real defect, but an unverified change to a bootstrap path that every tool runs through would be worse than the bug.

## Reported symptom

Interactive prompts do not work under Windows. The report does not name a command, an exit code or a console type, so the first job on a Windows machine is to shrink it to one command.

## Affected commands (from the call graph, not from the report)

Two entry points ask a question, and both go through the same terminal detection:

| Command | Detection site | What it wants to ask |
| --- | --- | --- |
| `jmdb` with no discovered config | `jmdb/internal/cli/root.go:107` — `libconfig.Promptable()` | create a config interactively (`jmdb/internal/cli/bootstrap.go:33` calls `libconfig.OpenConsole`) |
| `jconf` with no discovered config | `jconf/internal/cli/client.go:19` — `libconfig.Promptable()` | pick a target, its URL and its token (`jconf/internal/cli/prompt.go:48`) |

Everything else is non-interactive by design (constitution I: no prompt outside documented commands).

## Suspected cause, to be confirmed

`lib/config/console.go` `openTTY()` opens the literal path `/dev/tty` and then requires `term.IsTerminal`. `/dev/tty` is a POSIX device path; Windows has `CONIN$`/`CONOUT$` instead. If `os.OpenFile("/dev/tty", …)` fails on Windows, `Promptable()` returns false, every prompt path is skipped, and the command falls back to the non-interactive error — which matches "prompts don't work" and would look like a missing feature rather than an error.

This is a hypothesis from reading the code. It has not been observed on Windows.

## Reproduction steps (on a Windows machine)

1. Install the release binary for `windows/amd64` from the project's release page, or build from source with `CGO_ENABLED=0 go build ./jmdb/cmd/jmdb` — `jmdb` and `jconf` do not need cgo.
2. From a normal `cmd.exe` or Windows Terminal window with **no** config anywhere:
   - Make sure nothing is discovered: `set JMDB_CONFIG=` and no `%APPDATA%\jmdb\config.toml`, no `./.jmdb/config.toml`.
   - Run `jmdb` with no arguments.
3. Record: the exact command, the exit code, and full stderr.
4. Repeat the same two steps for `jconf` (`set JCONF_CONFIG=` and no `%APPDATA%\jconf\config.toml`, no `./.jconf/config.toml`).
5. Repeat once more for each command from **PowerShell**, then from a **Windows Terminal** tab, then under **WSL**, to separate "no console" from "console of a different kind".
6. Optional narrowing, without a rebuild: run the same command with stdin, stdout and stderr redirected to files. Nothing should be asked in that case on any platform — if prompts do appear, the defect is not in detection.

## What to look for

| Observation | Meaning |
| --- | --- |
| exit code 3 (config) and a message naming the alternatives, no prompt | detection returned false: `openTTY` failed or refused the fd — confirms the hypothesis |
| prompt text appears but input is ignored | the handle opened; the read path (`ReadString`/`term.ReadPassword`) is the problem, and the fix is elsewhere |
| a prompt appears once and then the process hangs | echo-off read on a console handle; needs `term.ReadPassword` on `CONIN$` |
| everything works | the report was about a terminal that has no console at all (CI, service, redirected pipe) — then FR-018 becomes documentation, not code |

## What the fix would be, once reproduced

Not part of this feature. The shape is: an OS-specific `openTTY` behind a build tag — `/dev/tty` on Unix, `CONIN$` on Windows — with `Promptable` and `OpenConsole` unchanged, so neither caller moves. Two build-tagged files in `lib/config/`, one test per platform that swaps the opener (both hooks are already package-level variables, which is what makes this testable without a real terminal).

## Recording the result

Fill the FR-018 row in `contracts/triage-table.md`: `unverified` today, `confirmed` once the observed output matches the first row of the table above, or `refuted` if prompts work on a Windows console.
