# Data Model: source references and Vault secret backend

**Feature**: `specs/vault-secrets` | **Date**: 2026-12-14

Nothing is persisted. Every entity below is either in-memory for one process run, or config
text a human writes. No new file, no cache, no store (FR-018).

## Entity: Reference

The text inside a config value that names where the value comes from.

| field | type | notes |
|-------|------|-------|
| Raw | string | The whole config value as written, kept for diagnostics and for `config show` |
| Source | string | `env`, `keyring`, `vault`, or `vault.<backend>` |
| Backend | string | Empty for `env`/`keyring`/`vault`; the backend name for `vault.<backend>` |
| Arg | string | Source-specific: an env name, `SERVICE/ACCOUNT`, or `MOUNT/PATH#FIELD` |
| Field | string | Vault only: the record field after `#`. Required for `vault:` |

**Validation** (all checked before any I/O, so a typo never costs a network call):

- A selected value must be entirely one reference; an embedded reference is a config error. Under jget option B, a losing token declaration is never parsed.
- `Source` must be one of the three names. An unknown name is a config error, never a literal.
- `Arg` must be non-empty. `keyring:` splits on the first `/` and both halves must be non-empty.
- `vault:` `Arg` must contain `#` with a non-empty field on both sides.
- `{{{` at the start escapes to a literal `{{`.

**State transitions**: `unparsed` → `parsed` → `refused` (untrusted config) | `resolved` |
`missed` | `failed`. There is no path back to `parsed` after a resolution attempt: expansion
happens exactly once (FR-003).

## Entity: Source

One kind of place a value can come from.

| field | type | notes |
|-------|------|-------|
| Name | string | The name used inside a reference |
| Configured | bool | Can it answer at all — for `vault`, a backend table exists |
| Answered | bool | Did it return a non-empty value this run |

Static in v1: three sources, no runtime registration. `env` and `keyring` are always
configured; `vault` is configured only when a `[vault]` or `[vault.backends.*]` table exists.

## Entity: VaultBackend

A configured store. Holds no secret value (FR-011).

| field | type | default | notes |
|-------|------|---------|-------|
| Name | string | `default` for the bare `[vault]` table | Names the table; `vault.dev` reads `[vault.backends.dev]` |
| Address | string | — | Required, `http`/`https`, host present |
| Namespace | string | empty | Sent as `X-Vault-Namespace`, omitted when empty |
| KVVersion | int | 2 | 1 or 2. Never appears in the reference syntax (FR-009) |
| Timeout | duration | 5s | Bounds one read; per-backend override |
| CAFile | string | empty | Backend-local literal PEM path; Unix current-owner/owner-only regular file, maximum 1 MiB; Windows trusts explicit regular PEM files without UID/ACL checks |

**Declaring vs referencing**: a backend may be declared only in a file the tool trusts. A
project-local file may reference a backend, never declare one — a file that arrives with a
clone must not redirect a credential (research D8, open question 1).

## Entity: Credential (extended)

The existing `Ref` field gains optional, value-free preselection metadata for status reporting (research D17).

| field | type | notes |
|-------|------|-------|
| Ref | string | The selected reference text, empty for an overridden declaration |
| Preselected | optional SourceStatus | Source/name/existing state only; no credential value |

With `Preselected`, `secret.Status` reports metadata without source lookup or reference
resolution. Set the result's selected source only when the row state is `selected`; a
metadata-only `unavailable` file row must not become selected. Clear `ConfigValue` and
ignored malformed reference text before returning the result. Without `Preselected`,
existing reference and ordinary precedence walks remain unchanged (FR-021, FR-027).
The selected document's record identity/trust and required/optional exit rules remain.
Token-supplier trust is determined by the tool's existing origin selection, not inferred
from a duplicate record's position.

## Entity: Entry (extended)

`lib/configcmd.Entry` gains one field; `Origin` keeps its existing values.

| field | type | notes |
|-------|------|-------|
| Ref | string | New. The reference text when the value is one |

`configcmd.render` prints `Ref` and marks it as a reference, and still masks when the key is
classified as a credential (FR-020).

## Entity: Resolved

What one expansion yields. Never stored, never logged.

| field | type | notes |
|-------|------|-------|
| Value | string | The value. Registered with `errs.Register` before it leaves `ref.Expand` |
| Source | string | Which source produced it |
| Outcome | enum | `resolved`, `missed`, `failed`, `refused` |
| Reason | string | Diagnostic text: source, backend, mount, path. Never the token, never a body |

## Entity: CodeHostSelection (tool-local, transient)

| field | notes |
|-------|-------|
| Origin / Kind | Normalized deployment identity; no token may cross it |
| Record identity | The selected document's original config key and origin |
| Supplier provenance | Compatibility/project/user peer and its existing trust decision |
| Source / LookupName | Winning environment variable, selected file declaration or selected reference |
| Status | Existing source/name/state metadata; never a token value |

Selection precedes parsing for jget code-host credentials. Preserve each eligible peer's
named/kind/vendor order, existing peer order, ambiguity and vendor-host restrictions.
An env or earlier file winner leaves losing reference text unparsed. File references
are checked only when selected; runtime expands only the requested matching origin.
Status never fetches Vault, and never probes an overridden keyring reference.

## Entity: ReportSnapshot (transient copy)

Default Vault token and each named token become the existing public mask only when
non-empty. Copy the backend map before changing string fields. Serialize the copy; the
original map, tokens and configuration remain byte-for-byte unchanged across repeated
Render/wrapper calls. No snapshot is persisted and no credential is resolved to render it
(FR-024). A failed Vault lookup shows only the address's safe scheme/host/port identity;
requested mount/path is a separate required diagnostic field (FR-025).

## Relationships

```mermaid
erDiagram
    CONFIG_VALUE ||--o| REFERENCE : "may be written as"
    REFERENCE }o--|| SOURCE : "names one"
    REFERENCE }o--o| VAULT_BACKEND : "vault.<backend> names"
    REFERENCE ||--|| RESOLVED : "expands exactly once"
    CREDENTIAL ||--o| REFERENCE : "Ref field"
    ENTRY ||--o| REFERENCE : "Ref field"
```

## Outcome to exit code

`lib/errs` codes are reused; none is added. The table is append-only, so reusing keeps the
contract stable (research D7).

| Outcome | Condition | Code |
|---------|-----------|------|
| `refused` | untrusted config named `keyring:` or `vault:` | `Config` 3 |
| malformed | unknown source, embedded, unterminated, empty arg | `Config` 3 |
| `missed` | env unset, keyring miss, vault 404, empty field | `Config` 3 |
| `failed` | timeout, refused connection, sealed, 403, 5xx | `Upstream` 13 |
| `failed` + locked | keyring reports `secret.ErrLocked` | `Config` 3, with the existing unlock hint |
| `resolved` | a non-empty value | command continues; exit code is the command's own |