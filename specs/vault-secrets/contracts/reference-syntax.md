# Reference syntax contract

**Feature**: `specs/vault-secrets` | Applies to every string config value the four CLIs read.

## Grammar

A config value is either a literal, used unchanged, or exactly one reference:

```
value     := literal | reference
reference := "{{" source ":" arg "}}"
source    := "env" | "keyring" | "vault" ["." backend]
escape    := "{{{"  ->  literal "{{" followed by the rest
```

- Surrounding spaces inside the braces are trimmed: `{{ vault: X }}` is `{{vault:X}}`.
- No substring expansion. A reference embedded in longer text is an error, not a partial match.
- No recursion. A resolved value is never scanned for further references.
- `{{{vault:x}}` yields the literal `{{vault:x}}`.

## Sources

| source | argument | resolves to |
|--------|----------|-------------|
| `env` | `NAME` | `os.Getenv(NAME)` |
| `keyring` | `SERVICE/ACCOUNT` | the keyring chain; splits on the first `/`, the account may itself contain `/` |
| `vault` | `MOUNT/PATH#FIELD` | one field of one KV record from the default backend |
| `vault.<backend>` | `MOUNT/PATH#FIELD` | the same, from the named `[vault.backends.<backend>]` table |

`#FIELD` is required for `vault:`. The KV engine version never appears here — it is a backend
setting (FR-009).

## Selection before parsing

For most credential paths an explicit reference chooses its source. Owner-approved B is
narrow: jget code-host credentials (`code_hosts[].token`, legacy `github.token`) keep their
existing trusted-origin environment priority. Each eligible peer tries named, kind, then
vendor variables; existing peer, ambiguity and vendor-host restrictions apply.

Parse only the winning file token. An overridden valid, malformed, unknown-source or
embedded reference is not parsed or resolved; another file winner also shadows losing
text. With no environment winner, a selected reference has the failure rules below and
no fallback. Runtime checks only the matching requested origin; `auth status` checks its
selected inventory entries, without Vault HTTP. Other credential flows keep their rules.

## Examples

```toml
# literal, unchanged
password = "hunter2"

# environment
password = "{{env:JMBD_PASSWORD_PROD}}"

# keyring
password = "{{keyring:jmdb/prod-primary}}"

# vault, default backend, field "password"
password = "{{vault:kv/jmarkin/prod#password}}"

# vault, named backend
token = "{{vault.dev:kv/team/ci#token}}"
```

## Failure taxonomy

Rows apply to a selected value, not a shadowed jget token declaration. Grammar/trust
errors precede source I/O; source miss/failure rows may require their bounded lookup.

| input | outcome | exit code | stderr names |
|-------|---------|-----------|--------------|
| `{{nope:x}}` | config error | 3 | the config key; raw malformed credential omitted |
| `{{vault:x}}` unterminated | config error | 3 | the config key |
| `{{env:}}`, empty argument | config error | 3 | the config key |
| `prefix-{{env:X}}` embedded in text | config error | 3 | the config key; "a reference must be the whole value" |
| trusted=false + `keyring:`/`vault:` | refused | 3 | the config key and "untrusted config" |
| `env` name unset or empty | miss | 3 | the source and the variable name |
| keyring entry absent | miss | 3 | the source and `SERVICE/ACCOUNT` |
| vault 404 | miss | 3 | backend, mount, path; "path is absent" |
| vault field present but empty | miss | 3 | backend, mount, path; "field is empty" |
| vault timeout, refused, sealed, 5xx | failure | 13 | backend, mount, path |
| vault 403 | failure | 13 | backend, mount, path |
| keyring locked | failure | 3 | plus the existing `rbw unlock` hint |

A selected reference failure or miss never falls through to another source (FR-005).
An environment winner chosen before parsing under FR-006 is not reference fallback.
Malformed values can contain literal secrets, so public diagnostics name the key without
repeating those values. Diagnostics never carry a Vault token or response body (FR-015).

## Invariants under test

1. Resolved values are registered with `errs.Register` inside `ref.Expand`, so a later
   diagnostic masks them.
2. A value with no reference produces no I/O of any kind.
3. `config show` and shell completion never resolve a reference; credential-needing paths
   alone expand it. Forced `jget browser` must propagate the error before browser startup.
4. Runtime and status apply the same B source selection; overridden references cause no
   keyring/Vault I/O, and stored config metadata does not change.