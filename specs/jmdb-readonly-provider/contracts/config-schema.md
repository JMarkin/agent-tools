# Contract: `connections.json` read-only field

Agent- and user-facing contract for the persisted config. Everything not listed here is unchanged.

## File

Path resolution stays exactly as it is today (`lib/config.Locate`): `--config`, `JMDB_CONFIG`,
`./.jmdb/connections.json`, XDG config, `~/.config/jmdb/connections.json`, legacy `~/.jmdb/...`.

## Shape

```json
{
  "connections": {
    "prod": {
      "url": "postgresql://user:pass@db.internal:5432/shop",
      "driver": "postgres",
      "readonly": true
    },
    "dev": {
      "url": "postgresql://localhost:5432/shop",
      "driver": "postgres"
    }
  },
  "active": "dev"
}
```

## Guarantees

| # | Guarantee | Requirement |
|---|---|---|
| 1 | `readonly` is optional. A file without it loads as a writable connection. | FR-001, SC-003 |
| 2 | `"readonly": false` and an absent key are the same thing, and both are written back as an absent key. | FR-001 |
| 3 | A file written before this feature loads unchanged and re-saves without gaining a `readonly` key. | SC-003 |
| 4 | The value is a JSON boolean. No string form (`"true"`, `"yes"`) is accepted, so the file stays unambiguous. | FR-001 |
| 5 | The field belongs to one entry, so aliases can differ even when they point at the same URL. | FR-001 |
| 6 | `url`, `driver`, `connections`, `active` keep their current meaning, types and defaults. | SC-003 |
| 7 | Passwords are never written into the file by this feature; `readonly` adds no secret. | — |

## Writes

- `jmdb connect <url> --as <alias> --readonly` → `"readonly": true` on that entry.
- `jmdb connect <url> --as <alias>` (no flag) → an existing entry keeps its current `readonly` value.
- `jmdb connect <url> --as <alias> --readonly=false` → the key is removed from that entry.
- Hand-editing the file is supported: the next invocation applies whatever it reads.

## Not part of this contract

- Where the file lives inside XDG/home (existing behaviour, unchanged).
- Keychain/`JMDB_<ALIAS>_PASSWORD` secret resolution (unchanged).
- Any global/default read-only setting: there is none, deliberately (FR-013).
