# Testing: source references and Vault secret backend

**Branch**: `master`
**Date**: 2026-12-14
**Feature flag: none (configuration-driven)**

Sources: [spec](spec.md), [plan](plan.md), [tasks](tasks.md), [quickstart](quickstart.md), [live fixture](vault-live.md), [acceptance record](acceptance.md), [technical review](review.md).

## US6 verification — current amendment

**Code checkpoint**: `1ae6fbf` | **Feature flag**: none (configuration-driven).
The five final-review findings are fixed. Historical procedures below remain available;
use the following isolated fixture scenarios for current regression checks.

### Preparation

1. Enter `nix develop` in the repository root. Do not use production settings, real
   keyrings/browser profiles, live services or secret files.
2. Use the named test fixtures below. Each must list matching tests before running;
   a zero-match success is not acceptance.
3. Keep shell tracing off. On failure report only the case/code/counter, never values.

### Scenario 1: configuration reports

1. Run `go test ./jget/internal/cli -run 'Test(RenderVaultTokenSnapshot|PrintConfigVaultTokensRedacted|DoctorConfigVaultTokensRedacted)$' -count=1`.
2. Confirm exit 0. Cases mask non-empty default/named Vault tokens and leave empty
   tokens empty; the original config/map stays unchanged across repeated calls.
3. Both printable-config and doctor-config wrappers must use the same safe snapshot.

### Scenario 2: failed Vault lookup

1. Run `go test ./lib/ref -run '^TestVaultSafeFailure$' -count=1`.
2. Confirm exit 0. Local/fake transport, read and HTTP failures preserve source context
   and existing codes while dropping private base-address components.
3. The malformed-address case uses the existing redacted placeholder; 404 stays Config 3.

### Scenario 3: forced browser

1. Run `go test ./jget/internal/cli -run '^TestBrowserReference$' -count=1`.
2. Missing/malformed/untrusted/upstream selected references must return Config 3 or
   Upstream 13 with zero browser-factory/render calls and no page payload.
3. The ordinary no-cookie case must render through the fake renderer. No real browser
   engine, browser profile or page request is needed.

### Scenario 4: owner-selected B source order

1. Run `go test ./jget/internal/cli ./lib/secret -run 'Test(CodeHostStatus|CredentialPreselected)' -count=1`.
2. Confirm exact winning env names, existing per-peer priority, vendor restriction,
   ambiguity and duplicate-origin rules. Overridden malformed references are ignored.
3. With no env winner, selected malformed text fails and selected references keep their
   existing availability/refusal states without fallback or Vault HTTP.
4. Check the implicit GitHub ambiguity cases: implicit hosts participate in selection
   even when absent from report rows. Selected-document rows/backends remain scoped.
5. Metadata-only outcomes must not probe automatic keyring, retain values or alter stored
   config-report metadata. Existing other-tool defaults still pass the full suite.

### Scenario 5: flags and regression gates

1. Run `go test ./jmdb/internal/cli ./jget/internal/cli ./jconf/internal/cli ./jmmail/internal/cli -run 'Test(Version|Verbose)' -count=1`.
2. Confirm version uses `--version`; repeated `-v` continues to mean logging.
3. Run quickstart section 8's lint/unit/race/coverage/four-package Nix gates. All returned
   0 at the recorded code checkpoint; ref/secret/configcmd coverage was 92.4/90.5/91.6%.
4. Native Windows and live Vault remain separate operator checks. Cross-compilation and
   opt-in skips never substitute for either. Preserve the approved Windows CA policy.

### Regression boundaries

No changed flags, dependencies, vendor hash, archive contract, TLS/hostname/redirect
verification, CA bounds or other tools' credential ordering. See the current acceptance
record for the history-scan limitations and exact verified checkpoint.

## What changed

Credentials can name their source instead of storing a secret. Reports hide credential values. Commands reject inaccessible selected reference sources without silently choosing another.
Owner option B preserves jget code-host environment selection before parsing file tokens.

## How to test

### Preparation

1. Run from the repository root in Bash with `rg` available. Use Nix for Go and jget's native dependencies. Do not use production configs, keyrings or credentials. Disable shell tracing.
2. Build jconf and create a private disposable workspace:

```sh
set +x
umask 077
qa=$(mktemp -d)
trap 'rm -rf -- "$qa"' EXIT
mkdir -p "$qa/bin"
nix develop -c go build -o "$qa/jconf" ./jconf/cmd/jconf
printf '%s\n' 'default = "work"' '[targets.work]' \
  'url = "https://wiki.example.com"' 'token = "{{env:QA_TOKEN}}"' > "$qa/config.toml"
```

3. Define a capture helper. It checks exit codes and both streams without printing captured content. An empty `PATH` directory hides keyring executables. All canaries below are synthetic, not real secrets.

```sh
check_case() {
  local expected=$1 actual
  shift
  if "$@" >"$qa/stdout" 2>"$qa/stderr"; then actual=0; else actual=$?; fi
  printf 'expected=%s observed=%s\n' "$expected" "$actual"
  test "$actual" -eq "$expected" || return 1
  if rg -q -F -e qa-synthetic-value -e qa-vault-token "$qa/stdout" "$qa/stderr"; then
    printf '%s\n' 'FAIL: synthetic credential leaked (captured content suppressed)'
    return 1
  fi
}
```

Stop if a build or assertion fails. Never display captured streams on a real-credential run.

### US1 / US3: environment references, masking and local states

1. Run these three cases:

```sh
check_case 0 env PATH="$qa/bin" QA_TOKEN=qa-synthetic-value \
  "$qa/jconf" --config "$qa/config.toml" config show
rg -q -F '<masked>' "$qa/stdout"
check_case 0 env PATH="$qa/bin" QA_TOKEN=qa-synthetic-value \
  "$qa/jconf" --config "$qa/config.toml" auth status
rg -q -F 'selected' "$qa/stdout"
rg -q -F '{{env:QA_TOKEN}}' "$qa/stdout"
check_case 3 env PATH="$qa/bin" QA_TOKEN= \
  "$qa/jconf" --config "$qa/config.toml" auth status
rg -q -F 'unavailable' "$qa/stdout"
```

2. Confirm exit codes **0, 0, 3**, masked config output and no canaries. Missing required credentials fail; optional credentials can leave status at 0.
3. Run offline grammar, source and report checks. These also cover injected keyring resolution, literal pass-through and exactly-once expansion without touching your keyring:

```sh
nix develop -c go test ./lib/ref ./lib/configcmd -count=1
```

Expected: exit **0**, no live source access. Credential references stay masked in `config show`; do not expect a raw credential reference marker there.

### US1 / US4: malformed references fail before source I/O

1. Create a trusted config with an unknown source and request a page:

```sh
printf '%s\n' 'default = "work"' '[targets.work]' \
  'url = "https://wiki.example.com"' 'token = "{{nope:x}}"' > "$qa/bad.toml"
check_case 3 env PATH="$qa/bin" "$qa/jconf" --config "$qa/bad.toml" page get 1
rg -q -F 'token' "$qa/stderr"
```

2. Confirm exit **3** and a diagnostic naming the credential key. No page request should run. Counter-based tests in the cross-CLI scenario below verify the no-I/O boundary rather than relying on this visible failure alone.

### US2 / US5: Vault layouts, failures and backend selection

1. Run the in-process fixtures, not a live server:

```sh
nix develop -c go test ./lib/ref -run 'Test(ReadVault|NamedBackend)' -v -count=1
nix develop -c go test ./lib/configcmd -run '^TestReferenceCommandsReportsAllVaultBackendsWithoutIO$' -v -count=1
```

2. Confirm matching tests execute and both commands exit **0**. Fixtures check default KV v2, explicit v1/v2, namespaces, distinct default/named answers, missing/empty fields, denied/sealed responses, timeout and redirect refusal. Unknown backend names fail before token/source I/O. Reports name all three backends without fetching them.
3. Interpret Vault `selected` as **locally configured**, not proof of connectivity or authorization. The live scenario below provides the separate real-server check.

### US3: untrusted project origin refuses credentials

1. Create an automatically discovered owner-only project config. Do not pass `--config`, which would change its trust origin:

```sh
mkdir -p "$qa/project/.jconf"
printf '%s\n' 'default = "work"' '[targets.work]' \
  'url = "https://wiki.example.com"' 'token = "{{vault:kv/work#token}}"' \
  > "$qa/project/.jconf/config.toml"
(cd "$qa/project" && check_case 3 env PATH="$qa/bin" JCONF_CONFIG= "$qa/jconf" auth status)
rg -q -F 'not applicable (untrusted config)' "$qa/stdout"
(cd "$qa/project" && check_case 3 env PATH="$qa/bin" JCONF_CONFIG= "$qa/jconf" page get 1)
rg -q -F 'config found in the working directory gets no' "$qa/stderr"
```

2. Confirm **3, 3** and the refusal. File mode 600 must not grant secret-store trust. Cross-CLI counters below prove zero Vault/keyring calls; jget also tests token-supplier trust and forbidden project Vault declarations.

### US4: bounded connection failure with no secret output

1. Use a refused loopback endpoint and a synthetic Vault token:

```sh
printf '%s\n' 'default = "work"' '[vault]' 'address = "http://127.0.0.1:1"' \
  'timeout = "1s"' '[targets.work]' 'url = "https://wiki.example.com"' \
  'token = "{{vault:kv/work#token}}"' > "$qa/vault.toml"
check_case 13 env PATH="$qa/bin" VAULT_TOKEN=qa-vault-token \
  "$qa/jconf" --config "$qa/vault.toml" page get 1
test ! -s "$qa/stdout"
rg -q -F 'kv/work' "$qa/stderr"
```

2. Confirm exit **13**, empty stdout and a backend/path diagnostic without token or raw body. Connection refusal normally returns immediately; the US2 timeout fixture separately verifies the configured deadline. No fallback should hide the source failure.

### All CLIs: masking, trust and no-request regression

1. Run the actual command-boundary fixtures:

```sh
nix develop -c go test ./jmdb/internal/cli ./jget/internal/cli ./jmmail/internal/cli ./jconf/internal/cli ./lib/configcmd ./lib/ref -run 'Test(ReferenceCommands|NamedBackends|NamedBackendUnknown|LiteralWithUnreachable)' -v -count=1
nix develop -c go test ./jget/internal/cli -run 'Test(DiscoveredSettingsReferencesStayUntrusted|TrustedSettingsReferences|CodeHostReferenceTrustFollowsTokenSource|ProjectVaultDeclarationIsRefused|CredentialResolutionIsDemandDriven)' -v -count=1
```

2. Expect **0** with matching tests in every requested package. Check counter assertions for literal configs, `config path`, `config show`, `auth status`, unreachable unused Vault backends and unrelated hosts. Expect zero lookup/request counts on the guarded paths, unchanged literal behavior, masked values and stable required/optional source states.

### Verbosity and no-secret logs

1. Run the integrated logging regressions:

```sh
nix develop -c go test ./jmdb/internal/cli ./jget/internal/cli ./jmmail/internal/cli ./jconf/internal/cli -run 'Test(CredentialLogs|URLLogging|Review)' -v -count=1
nix develop -c go test ./jget/internal/cli -run 'Test(Verbose|ReadFailureIsOneInfoLineWithVerbose)' -v -count=1
```

2. Require matching tests and exit **0**. Check default silence for credential diagnostics, increasing detail at `-v`/`-vv`/`-vvv`, unchanged stdout and source/trust/outcome messages on stderr only. Synthetic resolved values, Vault tokens, private reference paths and raw response bodies must stay absent at every level.
3. These regressions passed after integration. The environment and flag tests compare full stdout/stderr and require the Safari event once while retaining other operation logs. CLI URL tests additionally check unregistered query/userinfo/fragment/path canaries; shared logger tests cover synchronized copies, scrub-before-truncation and terminal-independent defaults.

### Optional live Vault — explicitly skipped

1. This artifact run **did not execute** a live Vault read. For an authorized later run, provision the read-only KV v2 fixture and inject credentials securely using [vault-live.md](vault-live.md). Never paste tokens into chat, arguments or tracked files.
2. Run `nix develop -c make jconf-integration`. With missing variables, require an explicit `TestVaultLive` **SKIP**, not a live PASS. With a configured fixture, require a successful read; connectivity, sealing and authorization failures must fail, not skip.

## Regression and final gates

1. Re-run the integrated gates without resetting or stashing parallel work:

```sh
nix develop -c make lint
nix develop -c make test
nix develop -c go test ./lib/ref ./lib/secret ./lib/configcmd ./jmdb/internal/store -cover -count=1
nix build .#jmdb
```

2. Require exit **0** and at least **80%** coverage for changed non-wiring packages. Preserve stdout envelopes, existing command flags/exit codes, literal credential precedence and trusted/untrusted behavior.
3. Compare results with [acceptance.md](acceptance.md). Seven actual jconf cases returned **0, 0, 3, 3, 3, 3, 13** with no synthetic secrets in either stream. Final core coverage is **91.0% / 89.9% / 91.6% / 82.5%** in the package order above.
4. Full lint, unit tests and the integrated Nix build returned **0**. Scoped race tests passed across 13 packages. All changed non-wiring packages exceed 80%, including logger **82.4%** and driver **92.4%**. Scripted SQL fixtures do not replace live-server checks.
5. TD019/TD020 are resolved; use the following CA/version checks. Public escape and token-fallback regressions passed. The config contract masks credentials even when US3 broadly mentions raw references; required missing credentials return 3 rather than unconditional status success.

## TD019 / TD020: custom CA and package provenance

1. Run local TLS and selected-backend guards, then adapter propagation tests:

```sh
nix develop -c go test ./lib/ref -run 'TestVault(CustomCA|CA)' -v -count=1
nix develop -c go test ./jmdb/internal/store ./jget/internal/cli ./jconf/internal/config ./jmmail/internal/config -run '^TestVaultCAFilePropagation$' -count=1
```

2. Expect exit **0**, including positive private-root/default/named reads, wrong CA/hostname
rejection, isolated globals, zero TLS-bypass hook calls and zero token transfers. Unsafe,
missing, oversized and invalid CA files return Config **3**. TLS verification failures
return Upstream **13**. Metadata tests cover foreign UID without root or skipped tests.
3. For actual Vault verification, add `ca_file` only to a trusted backend, using an absolute
path to a public PEM bundle. Unix requires current ownership, a regular non-symlink file,
no group/other access (0600/0400), and at most 1 MiB. Relative paths use cwd. Reports must
not open the file. Windows trusts explicit files without UID/ACL checks, but still validates
regular-file type, PEM and size. The operator must prevent replacement. The owner will
perform live verification manually; do not treat these fixtures as a live PASS.
4. Verify packaged versions from a Git checkout:

```sh
for tool in jmdb jmmail jconf jget; do
  out=$(nix build --no-link --print-out-paths ".#$tool") || exit
  "$out/bin/$tool" --version || exit
done
```

5. Each build asserts its exact version line against Nix metadata. Expect the same source
revision across the four binaries, not `dev` or `unstable` for this Git-flake build.
The recorded run reported `a1cd521-dirty`; a later checkout/commit must report its own
revision. No version flags or jget engine-identity behavior changed.
