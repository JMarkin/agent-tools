# Phase 0 Research: jmdb Connection Store in TOML

**Feature**: `specs/jmdb-toml-config/spec.md`
**Date**: 2026-12-03

Each entry: what was decided, why, and what lost.

## Verified facts (experiments run against the pinned library)

A scratch program using `github.com/pelletier/go-toml/v2 v2.4.3` (the version already in
`go.mod:22`) confirmed:

- Unmarshalling an empty byte slice succeeds and yields an empty map — FR-011 needs no
  special case beyond the existing nil-map initialisation in `store.load`.
- Unmarshalling a JSON body fails with a parse error, and unmarshalling leaves the target
  untouched — FR-010 is satisfied by returning the error before any write.
- Unknown keys are tolerated by default: decoding a table with an extra `zzz = 2` returns
  no error. FR-013 needs no decoder options.
- A `#` comment and a blank line do not disturb decoding.
- `toml.Marshal` writes map keys sorted and struct fields in declaration order
  (`marshaler.go:1027`, `slices.SortFunc`), so a saved file diffs stably.
- Strings marshal as single-quoted literal strings (`active = 'beta'`). Valid TOML, and a
  hand-written double-quoted file decodes identically.
- An alias containing a dot is auto-quoted as `[connections.'my.db']`; no key escaping
  code is needed.

## D1 — Codec: `pelletier/go-toml/v2`, plain `Marshal`/`Unmarshal`

**Rationale**: already a direct dependency used by `jget`, `jmmail` and `jconf`; the same
API shape those tools use. No new dependency, no new build input, no `vendorHash` change.

**Alternatives rejected**:

- Hand-written renderer — more code, more format bugs, for output nobody asked to differ.
- `go-toml` v1 tree API, which preserves comments — a second TOML library for a behaviour
  the spec does not require (see D8).
- `BurntSushi/toml` — a second TOML dependency in one module.

## D2 — Document shape: one table per alias, `active` at top level

```toml
active = "prod"

[connections.dev]
url = 'sqlite://app.db'
driver = 'sqlite'

[connections.prod]
url = 'postgresql://user@host:5432/shop'
driver = 'pg'
readonly = true
```

**Rationale**: key names stay identical to today's JSON (`url`, `driver`, `readonly`), so
documentation and muscle memory carry over; the alias *is* the table name, so a comment can
sit above one connection; `active` sits at the top because TOML requires plain keys before
subtables, and an alias literally named `active` would otherwise collide with the flag.

**Alternatives rejected**: a flat `[aliases]` table of inline tables (unreadable at three
connections, no per-connection comment); an array of tables with `alias = "x"` inside
(duplicate-key risk not caught by the parser, plus index arithmetic); storing the active
flag inside `[connections.<alias>]` (one write path would have to clear a flag in every
other table).

## D3 — File name `config.toml` at every searched location

**Rationale**: user decision. Matches `jmmail` and `jconf`; `jget`'s `settings.toml` is the
only other convention in the monorepo, and jmdb's file is a config file, not settings.

Locations, unchanged in precedence, only the name changes: `--config`,
`JMDB_CONFIG`, `./.jmdb/config.toml`, `$XDG_CONFIG_HOME/jmdb/config.toml`,
`~/.config/jmdb/config.toml`, `~/.jmdb/config.toml` (legacy).

## D4 — Legacy detection: local probe, no `lib/config` change

**Decision**: `jmdb/internal/store` gains a sentinel `ErrLegacyStore`, a `legacyFile`
constant, and a probe with two disjoint rules:

1. **Explicit path** (`--config`, `JMDB_CONFIG`): never probed. The resolved path is the store;
   if it exists and its base name is `connections.json`, refuse; any other name is read as
   today, and a missing explicit path keeps `no config at <path>`. Probing by reusing
   `libconfig.Locate` here would refuse every `--config mine.toml`, because that call reports any
   existing file as found.
2. **Discovery**: only when the new-name location is missing — a resolvable new-format store wins
   over any leftover old file (FR-019) — look for the old name with a second `libconfig.Locate`
   call on a copy of `Tool` whose `File` is the old name and whose `Env` is blank, so the old file
   is searched in exactly the same directories, in the same order, with no new path logic.

`shortcut:` an old file left beside a working new store is not reported; upgrade to a
  precedence-aware comparison if operators start converting into the wrong directory.

The refusal is raised in `store.Locate()` and, crucially, `store.load()` switches from
`Path()` to `Locate()`: `Path()` deliberately swallows a `Locate` error and returns the
project path, which would turn a refusal into "no connections" — the silent failure the
spec forbids.

**Alternatives rejected**:

- A `LegacyFiles` field on `libconfig.Tool` — the constitution says a helper enters `lib/`
  when two tools need it byte for byte; only jmdb has an old name to find
  (`lib/config/config.go:14-27`).
- Reading and converting the old file — this is the hard break the user chose.
- Blocking in `PersistentPreRunE` (`jmdb/internal/cli/root.go:59-67`) — it would also block
  `jmdb version` and `jmdb help`, which never touch the store.

## D5 — Refusal is rendered as `error:no_conn|…`, exit 3

**Decision**: `cli.classify` (`jmdb/internal/cli/root.go:86-92`, the single place every
command error passes through in `ExecuteArgs`) maps `errors.Is(err, store.ErrLegacyStore)`
to `dberr.Config("%v", err)`, which already renders `error:no_conn|<msg>` and exits with
`errs.Config` = 3.

**Rationale**: no change to `dberr` and no call-site changes; every read path — `active`,
`List`, `Lookup`, `Save`, `SetActive` — inherits the same envelope. The store stays free of
the error renderer.

**Alternatives rejected**: teaching `classifyType` about the sentinel (would make
`internal/dberr` import `internal/store`, a layering inversion); string-prefix matching on
the message (fragile).

## D6 — Migration is documented, not coded: move the file aside, re-add aliases with `jmdb connect`

**Decision**: the refusal message and the skill name the conversion steps in this order:

1. move the old file aside (`mv .jmdb/connections.json .jmdb/connections.json.bak`) — its name
   already matches the project ignore glob, so the backup is not committable;
2. re-create each alias from the URLs in that backup with
   `jmdb connect <url> --as <alias>`, adding `--readonly` where the entry had it;
3. delete the backup.

Step 1 comes first because the refusal blocks every store access, including `jmdb connect`.

**Rationale**: the alias list survives only as URLs — `driver` is informational because
engine detection uses the URL (`nix/home-manager/jmdb.nix:57-59`) — so a re-add reproduces the
store exactly. A password can live in the old file: `CreateNew` keeps the URL password when
the store and its temp names are git-ignored (`jmdb/internal/store/write.go:38-42`), so the
operator copies those URLs from their own file and never has to paste a secret anywhere.
Zero new code, and the operator exercises the path they will use afterwards.

**Alternatives rejected**: an auto-conversion on first read (user chose a hard break, and
it would keep a second format alive in the codebase); shipping a converter subcommand (a
permanent surface for a one-time step); a `jq`/`dasel` snippet inside the error message
(shell quoting inside a one-line error, and an unverified external dependency).

## D7 — Home Manager: generate the file with `pkgs.formats.toml`

**Decision**: replace the `connectionsJson` let-binding with an attrset and install
`home.file.".jmdb/config.toml".source = (pkgs.formats.toml { }).generate "config.toml" body`,
keeping the assertion on `active` and the warning about a secret URL. `active` joins the body
through `lib.optionalAttrs (cfg.active != null)`, because a null value fails the generator
(`Cannot convert data to TOML (null values are not supported)`) and `active` defaults to null.

**Rationale**: `pkgs.formats.toml` escapes TOML strings correctly and is the idiom the rest
of nixpkgs uses; `builtins.toJSON` no longer applies. nixpkgs is `nixos-26.05`
(`flake.nix:11`), so the generator is available.

**Alternatives rejected**: `lib.generators.toTOML` inline (equivalent output, but hand-rolled
string escaping for URLs and user-supplied alias names); keeping JSON in the module (the
module would then write a file the binary refuses to read).

## D8 — Comments are tolerated, not preserved

**Rationale**: `toml.Unmarshal` → modify → `toml.Marshal` drops comments. Preserving them
needs a comment-aware representation and would rewrite every write path. Documented as a
limit in the skill: the file is safe to hand-edit, and a write by jmdb normalises the file.

## D9 — Cache stays JSON

`tables.json` (`jmdb/internal/cli/complete.go:26-33`) is a cache of remote metadata, not
configuration, and no user edits it. Out of scope; touching it would widen the diff without
serving the feature.

## D10 — Tests

Fixtures that seed a store move from JSON bodies to TOML bodies; assertions stay identical.
Two new test files: `jmdb/internal/store/legacy_test.go` (probe precedence, refusal, both
files present, explicit old path, nothing written) and `jmdb/internal/cli/legacy_test.go`
(`error:no_conn|…` text and exit code 3 through `ExecuteArgs`). The constitution's 80%
coverage rule applies to `jmdb/internal/store`; `internal/cli` wiring is exempt but the
envelope test is required because the error text is an agent contract.
