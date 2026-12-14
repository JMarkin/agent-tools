# Quickstart: source references and Vault acceptance

**Feature**: `specs/vault-secrets` | Run from the repository root.

Scenarios 1–5 need no live Vault or service credentials. Use only synthetic values.
Observations in sections 1–7 predate US6. Section 8's named suites and final gates
passed after the review correction at code checkpoint `1ae6fbf`; see current acceptance.
The optional live read in scenario 6 requires a separately provisioned fixture.

## 0. Quality gates

```sh
nix develop -c make lint
nix develop -c make test
nix develop -c go test ./lib/ref ./lib/secret ./lib/configcmd ./jmdb/internal/store -cover -count=1
nix build .#jmdb
```

Expected: exit 0 for each gate; changed non-wiring packages need at least 80% coverage.
The [acceptance record](acceptance.md) distinguishes scoped results from full-tree gates.
Do not stash, reset or remove parallel work to make a gate pass.

## 1. Grammar, reports and missing sources (US1, US3)

Build a disposable jconf binary and create a synthetic trusted configuration:

```sh
nix develop -c go build -o /tmp/vault-qa-jconf ./jconf/cmd/jconf
qa=$(mktemp -d)
mkdir -p "$qa/bin"
printf '%s\n' 'default = "work"' '[targets.work]' \
  'url = "https://wiki.example.com"' 'token = "{{env:QA_TOKEN}}"' > "$qa/config.toml"
chmod 600 "$qa/config.toml"
PATH="$qa/bin" QA_TOKEN=qa-synthetic-value /tmp/vault-qa-jconf --config "$qa/config.toml" config show
PATH="$qa/bin" QA_TOKEN=qa-synthetic-value /tmp/vault-qa-jconf --config "$qa/config.toml" auth status
PATH="$qa/bin" QA_TOKEN= /tmp/vault-qa-jconf --config "$qa/config.toml" auth status
```

Observed exit codes: **0, 0, 3**. `config show` masks the credential with `<masked>`.
`auth status` prints the reference and `selected` or `unavailable`, never its value.
A required missing source keeps the existing failure code; optional credentials do not
make the report fail. Neither command makes a Vault request.

```sh
printf '%s\n' 'default = "work"' '[targets.work]' \
  'url = "https://wiki.example.com"' 'token = "{{nope:x}}"' > "$qa/bad.toml"
PATH="$qa/bin" /tmp/vault-qa-jconf --config "$qa/bad.toml" page get 1
```

Observed exit code: **3**, before any network or keyring call. The diagnostic names the
config key. The grammar and report tests also cover embedded/malformed references,
unknown sources, masking and literal configs:

```sh
nix develop -c go test ./lib/ref ./lib/configcmd -run 'Test(Reference|Validate|Parse|Show)' -v -count=1
```

Expected and observed: **0**, matching tests execute.

## 2. In-process Vault (US2, US5)

```sh
nix develop -c go test ./lib/ref -run 'Test(ReadVault|NamedBackend)' -v -count=1
```

Expected and observed: **0**. Fixtures prove KV v1/v2/default version, namespace,
missing/empty fields, denied/sealed/unreachable sources, timeout, redirect refusal,
named backend selection and unknown-backend rejection before source I/O.
No external Vault runs. Vault tokens and response bodies stay out of diagnostics.

## 3. Untrusted configs (US3)

```sh
mkdir -p "$qa/project/.jconf"
printf '%s\n' 'default = "work"' '[targets.work]' \
  'url = "https://wiki.example.com"' 'token = "{{vault:kv/work#token}}"' \
  > "$qa/project/.jconf/config.toml"
chmod 600 "$qa/project/.jconf/config.toml"
(cd "$qa/project" && PATH="$qa/bin" JCONF_CONFIG= /tmp/vault-qa-jconf auth status)
(cd "$qa/project" && PATH="$qa/bin" JCONF_CONFIG= /tmp/vault-qa-jconf page get 1)
```

Observed exit codes: **3, 3**. The report marks the required source
`not applicable (untrusted config)`; the credential-needing command states the refusal
on stderr. Neither reaches Vault or keyring. Owner-only permissions do not elevate
project-origin trust. An optional credential may instead leave `auth status` at 0.

## 4. Bounded failure (US4)

```sh
printf '%s\n' 'default = "work"' '[vault]' 'address = "http://127.0.0.1:1"' \
  'timeout = "1s"' '[targets.work]' 'url = "https://wiki.example.com"' \
  'token = "{{vault:kv/work#token}}"' > "$qa/vault.toml"
PATH="$qa/bin" VAULT_TOKEN=qa-vault-token /tmp/vault-qa-jconf --config "$qa/vault.toml" page get 1
```

Observed exit code: **13**, within the configured bound. Stdout stays empty.
Stderr names backend and path, never token or response body. The in-process timeout
fixture in scenario 2 verifies the deadline separately from immediate connection refusal.

## 5. All four command boundaries (SC-001–SC-005)

```sh
nix develop -c go test ./jmdb/internal/cli ./jget/internal/cli ./jmmail/internal/cli ./jconf/internal/cli ./lib/configcmd ./lib/ref -run 'Test(ReferenceCommands|NamedBackends|NamedBackendUnknown|LiteralWithUnreachable)' -v -count=1
```

Expected and observed: **0**. Counters guard literal configs, masking, source states,
untrusted refusal and credential-free commands, including unreachable unused backends.
See the [acceptance record](acceptance.md) for the observed package coverage and gates.

## 6. Optional live Vault read

Provision the read-only fixture and inject credentials as described in
[vault-live.md](vault-live.md), then run:

```sh
nix develop -c make jconf-integration
```

Missing either required variable explicitly **SKIPs** the live test. The integration
build tag excludes it from default unit tests even when variables exist. A sealed or
unreachable configured instance fails, never skips. This acceptance run did not execute
a real Vault read; a skipped test is not evidence that the live fixture works.

## 7. Custom CA and packaged versions (TD019 / TD020)

```sh
nix develop -c go test ./lib/ref -run 'TestVault(CustomCA|CA)' -v -count=1
nix develop -c go test ./jmdb/internal/store ./jget/internal/cli ./jconf/internal/config ./jmmail/internal/config -run '^TestVaultCAFilePropagation$' -count=1
nix build --no-link .#jmdb .#jmmail .#jconf .#jget
```

Expected and observed: **0**. Local TLS fixtures verify private roots, hostname checks,
refused inherited TLS dialers, no global mutation, bounded file access and default/named
selection. Metadata tests exercise foreign ownership without root or skipped tests.
Every package build compares exact `--version` output with its Nix metadata.

Set literal `ca_file = "/path/to/vault-ca.pem"` on the selected trusted backend. On Unix
use a current-owner regular non-symlink public PEM bundle, owner-only (0600/0400), at most
1 MiB. Relative paths use cwd, not the config directory. Windows trusts explicit CA files
without owner/ACL checks; the operator must prevent replacement. Regular-file, PEM, size
and TLS/hostname checks still apply. Reports never read the file. Live Vault remains the operator's
manual check; no live request or Windows runtime result is claimed here.

## 8. Final-review checks (US6, owner option B)

The tests now exist and their approved RED/GREEN sequence is recorded in acceptance.
The focused suite must list and execute matching tests, not return a no-tests success:

```sh
nix develop -c go test ./jget/internal/cli ./lib/ref ./lib/secret -list 'Test(RenderVaultTokenSnapshot|PrintConfigVaultTokensRedacted|DoctorConfigVaultTokensRedacted|VaultSafeFailure|BrowserReference|CodeHostStatus|CredentialPreselected)'
nix develop -c go test ./jget/internal/cli ./lib/ref ./lib/secret -run 'Test(RenderVaultTokenSnapshot|PrintConfigVaultTokensRedacted|DoctorConfigVaultTokensRedacted|VaultSafeFailure|BrowserReference|CodeHostStatus|CredentialPreselected)' -v -count=1
nix develop -c go test ./jmdb/internal/cli ./jget/internal/cli ./jconf/internal/cli ./jmmail/internal/cli -run 'Test(Version|Verbose)' -count=1
```

Observed: matching regression tests passed in the full unit suite and focused runs.
The fixtures prove:

| Case | Expected outcome |
|------|------------------|
| Default/named/empty Vault tokens | No raw synthetic token in either stream; repeated Render and both wrappers leave original config/map unchanged |
| Vault transport/read/HTTP failure | Upstream 13 with backend/target/reason and safe origin, no private address components; 404 remains Config 3 |
| Forced browser selected-ref failure | Config 3 / Upstream 13; zero construction/render/page calls; no-cookie success still renders |
| B environment winner | Correct actual env name; shadowed valid/malformed/unknown/embedded token is not parsed; zero keyring/Vault calls |
| B no environment winner | Only winning file reference checked; missing/malformed/untrusted states retain existing codes and no fallback |
| Context/trust | Named/kind/vendor per peer, duplicate origins, ambiguity, legacy/self-hosted restrictions and selected-document scope match runtime |
| Stored reports | `config show` still describes stored metadata and masks credentials; status contains no value |
| Flags | All four tools keep `--version` separate from logging `-v/-vv/-vvv` |

Final gates, observed exit 0 at code checkpoint `1ae6fbf`:

```sh
nix develop -c make lint
nix develop -c make test
nix develop -c go test -race ./lib/ref ./lib/secret ./lib/configcmd ./jget/internal/cli
nix develop -c go test ./lib/ref ./lib/secret ./lib/configcmd -cover -count=1
nix build --no-link .#jmdb .#jget .#jmmail .#jconf
```

Every changed non-wiring package must reach >=80%; CLI wiring alone is exempt from that
threshold, not from tests. Add any further changed non-wiring package to coverage/race
commands. Keep native Windows, live Vault and protected-file scan limitations explicit;
never interpret compilation or a skip as runtime/live evidence. Use no production config,
secret files, real keyrings, browser profiles or live endpoints for these checks.
