---
title: Source references and Vault
type: component
sources: [S001, S002]
updated: 2026-12-14
---

# Source references and Vault

## Shared mechanism

`lib/ref` parses whole-value `{{env:NAME}}`, `{{keyring:SERVICE/ACCOUNT}}`,
`{{vault:MOUNT/PATH#FIELD}}` and named `{{vault.dev:MOUNT/PATH#FIELD}}` references.
Expansion happens once at credential boundaries. An explicit reference never falls
through to another source after a miss or failure. Literals require no reference I/O.
No SDK, cache, renewal or Vault write path is involved. (S001)

Vault uses bounded GET requests with token and optional namespace headers. The backend,
not the reference, selects KV v1/v2; omitted `kv` means v2. Redirects are refused so a
custom Vault token header cannot reach another host. Config misses use code 3; Vault
transport failures, denied access and server failures use code 13. (S001)

## Trust and reports

Trust follows config origin, not merely owner-only permissions. Discovered project
files must not acquire environment/keyring/Vault credentials or redirect trusted
backends. jget additionally retains its owner/mode check. Trusted duplicates must not
elevate unrelated project origins. (S001)

`config show` never resolves references: credential fields remain `<masked>`, including
malformed values; non-secret reference fields retain their text. Inventories validate
selected credentials before classifying literals to prevent malformed references from
entering the ordinary credential fallback chain. jget's exception follows owner B. (S002)

> ⚠ conflict (resolved by owner B): S001 validated every inventory token; S002 selects
> jget sources before parsing. B supersedes the old code-host rule. (S001, S002)

jget keeps trusted per-peer named/kind/vendor priority. Overridden tokens remain unparsed.
Implicit hosts affect ambiguity, not report rows. Status is value-free, without automatic
keyring lookup. (S002)

`auth status` checks local source availability through the injected `RefResolver`.
Vault `selected` means a backend address is configured, not that the server, token or
record works. Reports do not request Vault records. State names remain `selected`,
`unavailable`, `locked`, `not applicable (untrusted config)` and `not tried`. (S001)

Masked default/named Vault-token snapshots are immutable. Failure URLs expose safe
origins. Credential errors stop forced-browser startup. `--version` differs from logging
`-v`. (S002)

## Backend-local CA and package provenance

`ca_file` adds a public PEM bundle to system roots only when the selected trusted backend
resolves. Unix requires current-owner/owner-only regular files, rejects final symlinks and
bounds reads to 1 MiB. Relative literal paths use cwd; named backends do not inherit another
backend's file. Reports and unneeded sources perform no CA read. By owner-approved TD021,
Windows trusts explicit files without UID/ACL checks, while retaining regular-file, PEM,
size and TLS checks. Operators must prevent replacement to avoid token interception;
system roots still work. (S001)

The custom transport keeps hostname verification and clears inherited TLS dialers that
could bypass it. Root pools and globals remain isolated. Packaged versions are linker-stamped
for all four CLIs, and the shared Nix recipe compares the exact version line with metadata
during installation. Local TLS/race and binary tests prove these paths; live Vault remains
an operator check, not an inferred result from offline fixtures. (S001)

## Verification boundaries

CLI-level counting guards are not redundant with resolver unit tests: startup hooks,
origin propagation and inventory omissions can bypass otherwise-correct shared logic.
Parallel lazy resolution also requires synchronized publication and immutable snapshots,
not only a protected map write. Treat those as review gates. (S001)

The jconf live suite requires an explicit integration build tag and securely injected
live variables. Missing variables explicitly skip; default unit tests never opt in
merely because those variables exist. A skip is not evidence of a working Vault. (S001)

Acceptance records distinguish verified checks from limitations. Consult them before
publication. (S001)

## Sources and related pages

- [Feature specification](../../specs/vault-secrets/spec.md)
- [Config contract](../../specs/vault-secrets/contracts/config-surface.md)
- [Acceptance record](../../specs/vault-secrets/acceptance.md)
- [Credential-scoped jget cache](../jget/pages/credential-scoped-cache.md)
