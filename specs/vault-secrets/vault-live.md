# jconf live Vault test (T020 / TD007)

## Fixture

An operator must provision the fixture separately. This test never writes to Vault.

- A reachable Vault instance with a KV v2 mount named `secret`.
- An existing record `secret/agent-tools` with a non-empty string field `token`.
  Use a disposable test value, not a production Confluence credential.
- A dedicated, short-lived Vault token with only `read` on
  `secret/data/agent-tools`. No list, write, delete or administrative access is needed.
- A trusted TLS certificate for HTTPS. The test does not disable TLS validation.
  Use HTTP only for an isolated local test instance.
- The fixture must live in the default namespace; this test sets no namespace.

This opt-in suite uses system TLS trust. The owner will verify the real Vault manually.
For per-backend `ca_file`, use the normal trusted CLI configuration and the documented
read-only workflow rather than assuming this system-root fixture exercised it. On Unix
use a current-owner, owner-only regular public PEM file (no symlink), at most 1 MiB;
prefer an absolute path. Windows trusts explicit CA files without UID/ACL checks; the
operator must prevent replacement. Regular-file, PEM, size and TLS checks still apply.
Never disable hostname or certificate verification to make a live check pass.

## Secure opt-in

Inject `JCONF_TEST_VAULT_ADDR` and `JCONF_TEST_VAULT_TOKEN` into the test process
through a secret manager or CI's masked environment-secret facility. The address
must contain no credentials, query or fragment. Do not put credentials in command
arguments, shell history, tracked files or chat. Do not enable shell tracing or
HTTP debugging. The test does not read secret files.

After secure environment injection, run from the repository root:

```sh
make jconf-integration
```

The root passthrough invokes `jconf/Makefile`'s `integration` target. It runs only
`TestVaultLive`, with `-tags=integration -v -count=1`. Missing either required
variable produces an explicit `SKIP`, not evidence of a successful live read.

## Coverage and isolation

The test loads a temporary, owner-only TOML configuration containing the Vault
address and reference, never either credential. It exercises `config.Load`,
`Pick` and trusted `ResolveToken` against the real Vault KV v2 endpoint. It checks
that the reference resolves to a non-empty value without printing that value.
An empty temporary `PATH` hides keyring executables, and the test temporarily
sets `VAULT_TOKEN` from `JCONF_TEST_VAULT_TOKEN`. It never reads the user's keyring
or uses ambient `VAULT_TOKEN`; cleanup restores both environment variables.
Failures omit raw errors and response bodies to prevent disclosure.

No Confluence request runs. The target uses a loopback placeholder URL only for
configuration loading. Vault receives only a GET for `secret/data/agent-tools`.
The integration build tag excludes this test from default `make test` even when
live variables exist.

## Offline verification

```sh
JCONF_TEST_VAULT_ADDR= JCONF_TEST_VAULT_TOKEN= make jconf-integration
JCONF_TEST_VAULT_ADDR=http://127.0.0.1:1 JCONF_TEST_VAULT_TOKEN=offline-placeholder \
  go test ./jconf/internal/cli -run '^TestVaultLive$' -v -count=1
```

The first command must explicitly skip. The second command must report no tests
to run: it sets dummy variables but omits the build tag. Neither command executes
the live branch. A real live read still needs a separate, authorized run.
