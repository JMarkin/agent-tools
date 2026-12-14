# Config surface contract

**Feature**: `specs/vault-secrets` | These names are agent-facing. Changing one needs a spec.

## New config keys

Per tool, in that tool's config file. Nothing is added to any other file.

| key | type | default | meaning |
|-----|------|---------|---------|
| `vault.address` | string | — | Vault base URL. Presence of this key is what makes the `vault:` source configured |
| `vault.namespace` | string | empty | Sent as `X-Vault-Namespace` |
| `vault.kv` | int | 2 | `1` or `2`; selects the read path |
| `vault.timeout` | duration | `5s` | Bounds one read |
| `vault.ca_file` | string | empty | Public PEM bundle; Unix owner-only, Windows explicit-file trust |
| `vault.backends.<name>.address` | string | — | A second backend; same fields as above |

A backend may be declared only in a config file the tool trusts. A project-local file may
reference a backend, never declare one.

`ca_file` is backend-local, including named backends; it does not inherit from `[vault]`.
The literal path is relative to the process working directory, not the config file.
Load at most 1 MiB only when resolving the selected trusted backend. Reports, literals and
untrusted references do not read it. On Unix require a regular current-owner file with no
group/other permissions and reject symlinks/nonregular files. Invalid or unsafe bundles
fail with Config 3, without fallback. Add certificates to system roots in an isolated
transport; preserve hostname checks, redirects and deadlines. Do not mutate global trust.
By explicit owner approval, Windows trusts a configured `ca_file` without checking its owner
or ACL. It still requires a readable regular file and valid PEM within the same size bound.
The operator must prevent replacement: a substituted CA can enable Vault token interception.
The trusted-config gate, hostname verification and default system-root behavior stay unchanged. TLS verification failures remain
Upstream 13. Do not expose CA file contents or sensitive path strings in diagnostics.

## Vault token

The token is a credential like any other: environment variable, keyring, or the config file.
It is never a command-line flag and the tool never writes it anywhere (FR-011).

| tool | env variable | keyring service/account | config key |
|------|--------------|-------------------------|------------|
| all | `VAULT_TOKEN` | `vault` / `token` | `vault.token` |

`VAULT_ADDR` and `VAULT_NAMESPACE` are **not** read: the address comes from config only, so a
stray variable in the environment cannot redirect a credential.

## Trusted config

A project-discovered declaration cannot obtain environment/keyring/Vault authority merely
from its file permissions. Preserve existing per-origin trusted-peer rules. A selected
untrusted reference fails with Config 3 before lookup; optional status may report
`not applicable (untrusted config)` without failing, while required credentials keep their
existing failure code (FR-016).

## Report formats

`config show` keeps its existing shape, `key = value # origin`, where origin stays one of
`file`, `default`, `env`, `flag` (`lib/configcmd/show.go:64`). A referenced value prints its
reference text in the value column; a key classified as a credential still prints `<masked>`
(`lib/configcmd/show.go:15`):

```text
connections.prod.url = {{vault:kv/jmarkin/prod#user}} # file
connections.prod.token = <masked> # file
```

No column is added, removed or renamed. The origin of a referenced value is `file`, because the
file is what named it.

`auth status` keeps its block/JSON shapes and state vocabulary; a selected reference reports
the source it names. For jget code-host credentials, B preserves the existing runtime
environment priority over file tokens, including references. Selection reuses runtime's
per-peer named/kind/vendor checks, origin deduplication, ambiguity, vendor restriction and
trust. Report the exact winning variable, not merely `hostTokenEnv`'s preferred name.
An overridden reference, even malformed text, is not parsed or resolved. With no env
winner, inspect only the winning file token; a selected reference does not fall back.

Inventory records and backend availability stay scoped to the selected document. Effective
peer selection must match the same invocation's config-origin context without discovering
extra configs or borrowing unrelated backends. Preserve record identity separately from
supplier trust; test explicit/global/local selection. `config show` remains a stored-value
report, independent of status selection.

Optional preselected source/name/state metadata is internal to `lib/secret`; it introduces
no secret-bearing output field, flag, source name, state or global precedence change.
Env and literal/empty-file metadata bypass generic keyring lookup. Selected keyring
references keep existing bounded local availability probes; selected Vault references
check local metadata only, never HTTP or token resolution. Overridden references trigger
neither probe.

 `lib/secret` gains one source constant, `vault`, appended to the existing
four (`lib/secret/status.go:12-17`). The middle column is the reference text itself, which
`SourceStatus.Name` carries — `sourceName` (`lib/configcmd/auth.go:108-113`) passes `Name`
through unchanged for every source outside `rbw` and `security`:

```text
credential: prod (required)
  vault: kv/jmarkin/prod#password - selected
```

States stay exactly as today: `selected`, `unavailable`, `locked`,
`not applicable (untrusted config)`, `not tried`.

## Public diagnostic safeguards

jget `--print-config` and doctor configuration output mask every non-empty default/named
Vault authentication token. Empty tokens stay empty, and repeated rendering must not
change the original config/map. No credential lookup is required to mask these fields.

Vault transport/read/HTTP failures format the backend address with the existing safe URL
origin helper. Keep backend, requested mount/path, reason and error code; remove address
userinfo, base path, query and fragment, even if not registered as secrets. Malformed
address formatting uses the helper's existing redacted placeholder. Actual requests and
404/other status classification are unchanged.

`jget browser` propagates any credentials error unchanged before browser construction or
rendering. Do not retry anonymously or with a pre-existing session. Ordinary no-cookie
success still renders. No flag, payload or new error code is added (FR-024–FR-026).

## Exit codes

No new code. Reused from `lib/errs`:

| code | name | when |
|------|------|------|
| 3 | `Config` | malformed reference, untrusted refusal, source miss |
| 13 | `Upstream` | vault unreachable, sealed, denied, 5xx |

Two tools need a one-line change before those codes are reachable, both additive:

- **jmdb** currently collapses every shared config error to `no_conn`, exit 3
  (`jmdb/internal/cli/root.go:99-110`). A vault failure must reach its `conn_error` type instead,
  which already exits 13 (`jmdb/internal/dberr/dberr.go:16`).
- **jget** documents 11 codes and does not include 13 (`jget/internal/errs/errs.go:18-30`). The
  documented set gains an appended `Upstream` row.

Neither change renumbers or reinterprets an existing code.

## No change

Flags, JSON envelopes, stdout payload shape, the `--global`/`--local` scope flags and the
`config`/`auth` command tree are untouched. A command that needs no credential makes no vault
request (FR-019).

## Live-test variables

| variable | tool | behaviour when empty |
|----------|------|----------------------|
| `JCONF_TEST_VAULT_ADDR` | jconf | the live vault test skips |
| `JCONF_TEST_VAULT_TOKEN` | jconf | the live vault test skips |

A sealed or unreachable address makes the live test fail loudly, never skip.

## Docs that must ship with the change

Per tool, because these are contracts (FR-022): `<tool>/README.md` and installed
`skills/<tool>/SKILL.md` cover their affected config/report/exit behavior. jget's README
and skill must describe B's narrow selection-before-parsing exception. Root `llms.txt`
must correctly distinguish `--version` from logging `-v`/`-vv`/`-vvv`; no flag registration,
install path, archive name or other tool's source ordering changes.