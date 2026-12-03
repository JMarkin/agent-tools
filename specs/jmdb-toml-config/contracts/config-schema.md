# Contract: jmdb connection store document

**Status**: replaces the `connections.json` document
**Owner**: `jmdb/internal/store` (`store.go`, `write.go`)
**Requirement coverage**: FR-001, FR-002, FR-003, FR-004, FR-005, FR-006, FR-011, FR-013, FR-016, FR-020

The file is an agent contract: agents read it, hand-edit it, and the Home Manager module
generates it. Anything here changing again needs a spec.

## Location

| Precedence | Location | Trusted |
| --- | --- | --- |
| 1 | `--config <path>` | yes |
| 2 | `JMDB_CONFIG` | yes |
| 3 | `./.jmdb/config.toml` | no |
| 4 | `$XDG_CONFIG_HOME/jmdb/config.toml` | yes |
| 5 | `~/.config/jmdb/config.toml` | yes |
| 6 | `~/.jmdb/config.toml` (legacy) | yes |

Format is TOML. File mode `0600`, directory mode `0750`. A store inside a project directory is
listed in `<project>/.jmdb/.gitignore` (see `FR-020`); the ignore entry follows the rename.

## Document

```toml
active = 'prod'

[connections.dev]
url = 'sqlite://app.db'
driver = 'sqlite'

[connections.prod]
url = 'postgresql://user@host:5432/shop'
driver = 'pg'
readonly = true
```

| Key | Type | Required | Meaning |
| --- | --- | --- | --- |
| `active` | string | no | Alias activated on start. `JMDB_URL` beats it. |
| `connections.<alias>.url` | string | yes | Connection URL; a password inside it wins over env and keychain. |
| `connections.<alias>.driver` | string | no | Informational; engine detection uses the URL. |
| `connections.<alias>.readonly` | bool | no | Absent = writable. Enforced by the engine's own guard. |

Rules:

- Empty file = no connections. Comment lines and blank lines are legal.
- Unknown keys are ignored by the reader.
- Comments are not preserved by a write; jmdb normalises the file it saves.
- Alias names are TOML bare keys when possible; the encoder quotes anything else, e.g.
  `[connections.'my.db']`.

## Generated form (Home Manager)

```nix
body = { connections = lib.mapAttrs (_: c: { inherit (c) url driver; }) cfg.connections; }
  // lib.optionalAttrs (cfg.active != null) { active = cfg.active; };

home.file.".jmdb/config.toml".source = (pkgs.formats.toml { }).generate "config.toml" body;
```

`active` goes in through `optionalAttrs` because TOML has no null: `nix build` of
`(pkgs.formats.toml { }).generate` with a null value fails with
`Cannot convert data to TOML (null values are not supported)`, and `programs.jmdb.active`
defaults to null.

## Refused input

A file named `connections.json` in any searched location, or one passed explicitly, is never
parsed. See `contracts/error-envelope.md`.
