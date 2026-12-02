# Contract: per-tool version output

The only change to the tools themselves. Everything here is additive; no existing flag, output, exit code or skill path moves.

## Measured baseline (before this feature)

| Command | Current output | Exit |
| --- | --- | --- |
| `jmdb version` | `error:usage|unknown command "version" for "jmdb"` | 2 |
| `jmdb --version` | `error:usage|unknown flag: --version` | 2 |
| `jmmail --version` | `jmmail version dev` | 0 |
| `jconf --version` | `jconf version dev` | 0 |
| `jget version` | `jget dev` | 0 |

`jmdb` renders errors as `error:<type>|<message>` (`jmdb/internal/dberr`), which is why its two rows differ from the cobra default.

## Wiring after this feature

`M = git.jmarkin.ru/jmarkin/agent-tools`. All `-X` flags of one tool go into a single `-ldflags` argument.

| Tool | Variable | ldflags | Probe | Expected output |
| --- | --- | --- | --- | --- |
| `jmdb` | `Version` (new, in `jmdb/internal/cli`) | `-X $M/jmdb/internal/cli.Version=<raw tag>` | `--version` | `jmdb version <raw tag>` (new capability) |
| `jmmail` | `Version` (exists) | `-X $M/jmmail/internal/cli.Version=<raw tag>` | `--version` | `jmmail version <raw tag>` |
| `jconf` | `version` (exists) | `-X $M/jconf/internal/cli.version=<raw tag>` | `--version` | `jconf version <raw tag>` |
| `jget` | `version`, `kitesurfDigest`, `kitesurfVersion`, `kitesurfRef` (all exist) | four `-X` flags, see below | `version` | `jget <raw tag>` |

`jget` flags:

```text
-X $M/jget/internal/cli.version=<raw tag>
-X $M/jget/internal/cli.kitesurfDigest=<kitesurf imageDigest>
-X $M/jget/internal/cli.kitesurfVersion=<kitesurf version>
-X $M/jget/internal/cli.kitesurfRef=<imageName>@<imageDigest>
```

The kitesurf triple is parsed from `jget/nix/kitesurf-image.nix` by `scripts/release` (no Nix on the runners). A parse that cannot find one `imageName`, one `imageDigest` (matching `sha256:[0-9a-f]{64}`), one `version`, or the literal `ref = "${imageName}@${imageDigest}";` line fails `meta`; it never stamps `unknown` (FR-017).

## The jmdb addition

`jmdb/internal/cli/root.go` gains, mirroring `jmmail`:

```go
// Version is set at build time with -ldflags.
var Version = "dev"
```

and the root command gains `Version: Version`. Cobra then answers `--version` with `<name> version <version>` using its default template. No new subcommand, no new exit code.

A test lands next to the existing bootstrap tests in `jmdb/internal/cli/bootstrap_test.go`: run `--version`, expect exit 0 and the exact line `jmdb version <Version>`, and assert nothing was created on disk (mirroring `jconf`'s `TestVersionTouchesNothing`).

## Rules

- `<raw tag>` is the tag string verbatim, including prefixes and slashes (`test/release-1`), so a user can match binary to tag character for character.
- Version output never triggers config loading, credential lookup or network access.
- `--version` (or `version`) writes to stdout and exits 0; diagnostics stay on stderr.
- A binary reporting `dev`, `unstable`, everything empty, or a tag with an appended suffix fails the row (SC-003).
- `jget version` also prints the engine identity, so the release body can name it without extra tooling.
