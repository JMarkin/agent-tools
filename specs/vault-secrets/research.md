# Research: source references and Vault secret backend

**Feature**: `specs/vault-secrets` | **Date**: 2026-12-14 | **Spec**: [spec.md](spec.md)

D1–D12 record the original design baseline; their line numbers are historical.
D13–D18 amend that baseline after the final review of `a0c3e79` and the owner's option B.
These are design decisions, not evidence that the five fixes have landed.

## D1 — Where reference expansion lives

**Decision**: a new package `lib/ref` holding the grammar, the source adapters and one
seam, `ref.Expand(key, value string, o Options) (string, error)`. It imports `lib/errs`
and `lib/secret`; nothing imports it back, so there is no cycle.

**Rationale**: all four tools decode a config file and read a credential, so the logic is
needed byte for byte by four tools — the `lib/` admission rule in
`.specify/memory/constitution.md` (principle III) asks for two. Putting it in `lib/config`
would give a pure file resolver secret knowledge; putting it in `lib/secret` would graft
references onto `Resolve`/`Status`, which are precedence-shaped, and change today's
keyring→env→config behaviour for existing users (spec SC-004).

**Alternatives considered**: expansion inside `lib/config.ReadDocument` (rejected, see D2);
inside `lib/secret` (rejected: no notion of a config key, and `Status` at
`lib/secret/status.go:52` would couple expansion to ordinary precedence);
per-tool copies (rejected: four copies of one parse rule).

## D2 — Expand per key at use time, not on the raw TOML map

**Decision**: `ref.Expand` is called at the five points where a tool already turns a config
string into a credential — `jmdb/internal/store/store.go:229` `withPassword`,
`jmmail/internal/cli/deps.go:46` `accountPassword`, `jconf/internal/config/config.go:206`
`ResolveToken`, `jget/internal/cli/credentials.go:269` `resolveCodeHost`, and
`jget/internal/cli/settings.go:166` `InstanceEntry.authorization`.

**Rationale**: expanding the document before typed decode would resolve *every* string in
the file, including keys no command reads. `config path`, `config show` and shell completion
would then issue vault requests, breaking FR-019, and SC-004 ("no references, no outbound
request") would stop being true by construction. The five sites already exist and are
already the credential choke points. The forced `jget browser` caller must also propagate
the credential error before browser startup; D16 closes that caller gap.

**Alternatives considered**: expand in `lib/config.ReadDocument` (`lib/config/document.go:17`
— rejected on FR-019); expand inside `toml.Unmarshal` via a custom decoder (rejected: no
hook exists, and the same over-resolution applies); lazy resolution at arbitrary call sites
(rejected: unbounded call sites, order unpredictable, "exactly once" unreportable).

## D3 — Syntax

**Decision**: whole-value references only.

```
value     := literal | reference
reference := "{{" source ":" arg "}}"
source    := "env" | "keyring" | "vault" ["." backend]
escape    := "{{{"  ->  literal "{{"
```

`{{env:NAME}}`, `{{keyring:SERVICE/ACCOUNT}}` (split on the first `/`, the account may
contain `/`), `{{vault:MOUNT/PATH#FIELD}}` and `{{vault.dev:MOUNT/PATH#FIELD}}` where `dev`
names a `[vault.backends.dev]` table (FR-012). `#FIELD` is required. Surrounding spaces
inside the braces are trimmed. No engine version appears in the syntax (FR-009).

**Rationale**: the spec's edge cases demand that an embedded reference, an unknown source
and a recursive reference are all errors rather than silent literals, and that a literal
`{{` stays writable. Whole-value matching plus one escape form covers all three with one
parse rule; anything with expressions needs a func map whose only job is to *prevent* what
the spec forbids.

**Alternatives considered**: `text/template` (rejected: allows embedded substitution and
arbitrary expressions); `os.Expand` (rejected: no escaping, no error channel, and it would
silently expand `$` in ordinary values); substring replacement (rejected: an embedded
reference would resolve inside a longer string, which FR excludes).

## D4 — No source interface; a switch on the source name

**Decision**: `Expand` switches on the source name. `env` is `os.Getenv`. `keyring` uses the
existing `secret.Lookup` (`lib/secret/secret.go:14`), production value `secret.Chain`,
swapped in tests exactly as `jmmail/internal/cli/deps.go:21` and
`lib/configcmd/auth.go:15` already swap it. `vault` sits behind one package seam,
`var readVault = httpRead`, so tests replace it or point it at `httptest`.

**Rationale**: three sources, two of them one line each. An interface would buy a registry
nothing iterates, and would fix a contract the repo's agent-contract rule says to change
only with a spec.

**Alternatives considered**: `map[string]Source` registry (rejected: same cost, more
surface); a `Source` interface with `Name()`/`Resolve()` (rejected: the vault backend needs
address and namespace anyway, so the interface would carry a config struct, not behaviour).

## D5 — Vault client: direct `net/http`, not the official SDK

**Decision**: hand-rolled read over `net/http`. Rejected: `github.com/hashicorp/vault/api`.

**Rationale**, in order of weight:

1. **Dependency weight against one hash.** The repo has one `go.sum` and one `vendorHash`
   (`flake.nix`) feeding four `buildGoModule` recipes. Measured against this module's
   `go.sum`, `vault/api@v1.23.0` adds **17 new modules**: `go-retryablehttp`,
   `cenkalti/backoff/v4`, `go-jose/go-jose/v4`, `go-hclog`, `go-multierror`, `errwrap`,
   `go-cleanhttp`, `go-rootcerts`, `go-secure-stdlib/parseutil`,
   `go-secure-stdlib/strutil`, `go-sockaddr`, the `hcl` Vault fork, `mapstructure`,
   `natefinch/atomic`, `go-test/deep`, `ryanuber/go-glob`, `golang.org/x/time`. Only
   `x/crypto`, `x/net`, `x/text` are already present. For two GET requests.
2. **Implicit environment.** `Config.ReadEnvironment()` reads `VAULT_ADDR`, `VAULT_TOKEN`,
   `VAULT_NAMESPACE` and `VAULT_CLIENT_*` on its own, which collides with our grammar and
   with FR-011 (the token arrives only through the credential chain).
3. **Renewal machinery we must disable.** `LifetimeWatcher` and the retry loop exist for
   lease renewal — exactly what FR-017 forbids. We would carry the dependency to switch it off.
4. **Testability is a tie.** `httptest` covers both; the hand-rolled client needs no SDK
   bootstrap.

**Alternatives considered**: the SDK with renewals disabled (rejected on 1–3); a vendored
copy of the SDK (worse than both); shelling out to the `vault` CLI (rejected: adds a runtime
dependency on a binary the Nix build does not ship, and `rbw` shaped its timeout because it
has no alternative — a first-party HTTP client does).

## D6 — The exact HTTP surface

**Decision**: two GETs, read-only, no `sys/` probe.

| what | call | source |
| --- | --- | --- |
| KV v1 read | `GET {addr}/v1/{mount}/{path}` → record under `data` | [KV v1 API](https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v1) |
| KV v2 read | `GET {addr}/v1/{mount}/data/{path}` → record under `data.data` | [KV v2 API](https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v2) |
| token | request header `X-Vault-Token` | same |
| namespace | request header `X-Vault-Namespace`, omitted when empty | [namespaces](https://developer.hashicorp.com/vault/docs/enterprise/namespaces) |
| sealed | non-2xx whose body reports sealed → "this source did not answer" | [sealed answers 503](https://www.decryptiondigest.com/blog/hashicorp-vault-sealed-after-restart-auto-unseal-troubleshooting) |
| missing path | 404 → a miss, "path is absent", never "permission denied" | KV v2 API (spec FR/edge case) |

**Redirects must be refused by us.** Go's client strips only `Authorization`,
`Www-Authenticate`, `Cookie`, `Cookie2`, `Proxy-Authorization`, `Proxy-Authenticate` on a
cross-host hop (`$(go env GOROOT)/src/net/http/client.go:814`). `X-Vault-Token` is not in
that list, so it would follow a redirect to another host. The client sets `CheckRedirect`
returning `http.ErrUseLastResponse`, the shape already used at
`jconf/internal/confluence/client.go:172` `crossHostRedirect`.

**Timeout shape**, matching `lib/secret/rbw.go:21` (`keyringTimeout = 2s`): a network-bound
`vaultTimeout = 5s` default, overridable per backend, applied as both
`http.Client.Timeout` and a `context.WithTimeout`, with `io.LimitReader` on the body and no
retries.

## D7 — Failure taxonomy and exit codes

**Decision**: no new error codes. `lib/errs` already carries every code needed
(`lib/errs/errs.go:17-33`), and the table is append-only, so reusing `Config` and `Upstream`
keeps the contract stable.

| case | class | code | message names |
| --- | --- | --- | --- |
| `{{nope:x}}`, unterminated `}}`, empty arg, reference embedded in longer text | config error, before any I/O | `Config` 3 | config key + reference text |
| `Trusted=false` with `keyring:` or `vault:` | config error, before any I/O | `Config` 3 | key + "untrusted config" |
| env unset, keyring miss, vault 404, vault field present but empty | source miss | `Config` 3 | source + reference |
| vault timeout, refused connection, sealed, 403, 5xx | source failure | `Upstream` 13 | backend + mount + path; never the token, never the body |
| keyring locked | source failure + `secret.ErrLocked` | `Config` 3 | existing `rbw unlock` hint |

Sealed vaults are `Upstream`, not `Auth`: the tool never authenticates on the user's behalf,
and `Auth` would imply a bad credential.

**Two tools do not reach those codes today, and the fix is part of this feature** — verified,
not assumed:

- **jmdb** currently collapses every shared config error to `no_conn`, exit 3
  (`jmdb/internal/cli/root.go:99-110`). A vault failure must reach its `conn_error` type instead,
  which already exits 13 (`CodeConn` at `jmdb/internal/dberr/dberr.go:16`, `Conn` at `:42`), so
  `error:conn_error|…` and exit 13. Additive: no error that reaches that function today carries
  `Upstream`.
- `jget/internal/errs/errs.go:18-30` documents 11 codes and omits `Upstream` 13, so exit 13 is
  unreachable there. `skills/jget/SKILL.md:253-262` lists neither `3` nor `13`, so that table gains
  two rows. Both are appends to the documented set, which the agent-contract rule allows.

## D8 — Trust gate

**Decision**: the refusal lives inside `ref.Expand`, keyed off `Options.Trusted`, before any
lookup, so one check covers four tools.

**Rationale**: the repo already refuses environment and keyring sources for a config discovered
in the project directory (`Location.Trusted`, declared at `lib/config/config.go:34`, set false at
`:56`). Extending that refusal to references inside the same function means no tool can forget it.

**Integration note**: `jmdb/internal/store/store.go:229`, `jmmail/internal/cli/deps.go:46`
and `jconf/internal/config/config.go:206` already receive or compute `trusted`. jget does
not: it reads the environment regardless of trust, so `resolveCodeHost` needs
`libconfig.Location.Trusted` (`jget/internal/cli/root.go:118`) threaded through. Its project file
has a second, stricter gate of its own — owner and permission bits in
`jget/internal/cli/settings_trust_unix.go:12` — which stays as it is.

## D12 — `lib/secret` stays dependency-free; the resolver is injected

**Finding, verified**: `lib/secret` imports nothing from this module today (`rg agent-tools
lib/secret/*.go` is empty). `ref.Expand` lives in `lib/ref`, which imports `lib/secret`. So a
library call from `lib/secret` into `lib/ref` would close a cycle, and `secret.Status` cannot
resolve a `vault:` reference by itself.

**Decision**: `Status` takes one more parameter, an injected resolver:

```go
func Status(c Credential, rbw, keychain Lookup, resolve func(ref string) (string, error)) StatusResult
```

`lib/secret` keeps zero imports. `lib/configcmd` passes a closure built on `ref.Expand`, so the
token resolution and the trust gate stay in one place (D8) and tests pass a fake. One production
call site today: `lib/configcmd/auth.go:65`.

**Why not resolve in `configcmd` instead**: that would move the trust gate out of `ref.Expand`,
which is the property that makes one check cover four tools. `config show` needs the reference
text, not the value, so it never calls the resolver.

## D9 — Scrubbing gap in jmdb and jget

**Decision**: closing it is in scope, because FR-014 is unsatisfiable without it.

**Finding, verified**: `errs.Register`/`errs.Scrub` are reached only by jconf and jmmail
(`jconf/internal/cli/root.go:133`, `jmmail/internal/cli/root.go:86`). jget's shim exports
only `New`, `Wrap`, `CodeOf` (`jget/internal/errs/errs.go:9-13`) and its diagnostic writer
formats raw (`jget/internal/output/render.go:91-96`). jmdb writes `classified.Error()`
straight to stderr (`jmdb/internal/cli/root.go:223` via `:39`). A credential resolved from a
vault in those two tools could therefore print in a diagnostic.

**Rationale**: the spec makes scrubbing a requirement of *this* feature's values. Fixing it
at the two render sites is two lines plus a test, and it is a safety fix, not a refactor.

## D10 — Reports learn about references without printing values

**Decision**: two added struct fields, no new command.

- `configcmd.Entry` gains `Ref string`: the reference text when the value is one. Filled by
  each tool's `Effective`, which already reads the raw document through
  `libconfig.ReadDocument`.
- `configcmd.render` (`lib/configcmd/show.go:70`) prints `Ref` when set, marked as a
  reference, and still masks when `credential()` (`lib/configcmd/show.go:79`) says the key is
  a secret (FR-020).
- `secret.Credential` gains `Ref string`; `secret.Status` (`lib/secret/status.go:52`), when
  it is set and no tool-supplied selection metadata applies, reports the named source and
  skips the precedence walk (FR-021). D13/D17 add the narrow owner-approved jget exception.

**Rationale**: `show` prints the reference text and `auth status` prints source plus state.
Neither ever holds a resolved value, so no masking rule has to grow.

## D11 — Envelope for jget's JSON output is untouched

**Decision**: no JSON envelope changes. The feature adds config vocabulary, not output.

**Rationale**: `jget/internal/output/envelope.go` is a contract; FR-022 requires documenting
new keys and syntax, not reshaping payloads.

## Open questions carried into the plan

1. **jget's two config files**: may a project file declare a `[vault.backends.*]` table?
   Default taken: user file only. A project file may reference a backend, never declare one —
   a project file arriving with a clone must not be able to redirect a credential.
2. **jmdb's credential is a URL password, not a bare config string.** Default taken: yes,
   `connections.<alias>.url` accepts a reference, so SC-001 covers all four tools.
3. **Sealed vault exit code.** Default taken: `Upstream` 13 (D7).

These three baseline questions have recorded defaults and are resolved, not pending gates.

## D13 — Preserve jget environment priority (owner choice B)

**Decision**: keep code-host selection unchanged: compatibility/project/user declarations,
first origin retained, duplicate peers still supplying tokens. For each eligible trusted peer
of the same kind/origin, try named, kind, then vendor environment variables; this is a
per-peer sequence, not a global named-first pass. Kind ambiguity and vendor/self-host
restrictions stay intact. Legacy `github.token` uses the same policy. Other credential
flows retain their existing explicit-reference semantics (FR-004–FR-006, FR-027).

**Rationale**: the owner chose compatibility with current fetch behavior. Runtime uses
`codeHostDecls`, `resolveCodeHost`, `declaredEnv` and `ambiguousKinds` in
`jget/internal/cli/credentials.go`; inventory must reuse that selection, not approximate it
with the single name returned by `hostTokenEnv`.

An overridden token declaration is not parsed or expanded, including malformed/unknown
references. Without a winning environment value, validate and check only the selected
file reference; a selected miss/failure never falls through. Whitespace environment values
follow runtime trimming. Stored `config show` metadata remains independent.

**Alternatives considered**: explicit reference first (A, rejected by the owner); a second
inventory precedence implementation (drifts on duplicate origins and ambiguity); global
changes to `secret.Status` precedence (break other tools).

## D14 — One immutable Vault-token redactor

**Decision**: mask non-empty `Vault.Token` and each `Vault.Backends[*].Token` centrally in
`jget/internal/cli/config.go:Config.Render`. Copy the backend map before changing entries.
Empty tokens remain empty. Both `settings.go:printableConfig` and
`diagnostics.go:redactedConfig` keep using this renderer (FR-024).

**Rationale**: copying `Config` alone shares its map. Tests must compare the original
configuration before/after repeated calls and inspect both stdout and stderr with
synthetic canaries. Test wrappers directly rather than running real doctor probes.

**Alternatives considered**: per-wrapper redactors (two leak paths); masking in place
(corrupts later credential resolution); relying on secret registration (rendering must not
resolve or register credentials to become safe).

## D15 — Safe Vault error origins

**Decision**: apply existing `lib/log.URLTarget` to `backend.Address` only in
`lib/ref/vault.go:failed`. Keep request construction, backend identity, requested target,
reason and error code unchanged. Malformed target formatting is tested directly through
`failed`, because request validation can fail earlier (FR-025).

**Rationale**: `errs.Scrub` cannot know every private URL component. The shared formatter
already drops userinfo, base path, query and fragment, retaining scheme/host/port or the
existing redacted placeholder. Cover transport/read errors, 401/403 and other HTTP errors;
404 remains Config 3. No new redaction helper or dependency is needed.

**Alternatives considered**: register URL fragments as secrets (incomplete); sanitize every
caller (duplicates policy); rewrite the actual endpoint (unrelated behavior change).

## D16 — Resolve credentials before forced-browser startup

**Decision**: `jget/internal/cli/fingerprint.go:doBrowser` returns any credentials error
unchanged before `a.browser()` or `Render`. Normal no-cookie success still renders
(FR-005, FR-026). This also stops suppression of non-reference credential errors.

**Rationale**: silently rendering another identity is not a successful lookup. Regression
fixtures must count construction and rendering, prove Config 3 / Upstream 13 survives,
and exercise no-cookie success without a real browser.

**Alternatives considered**: anonymous/session fallback (wrong identity); catching only a
subset of source errors (still silently ignores failures). The ordinary fetch
`browserFactory` is not a forced-browser seam. Use existing warm construction fixtures
where sufficient; if a fake successful forced renderer requires injection, add one private
local seam for this path, not a renderer framework or global policy.

## D17 — Neutral status metadata, tool-local selection

**Decision**: extend `lib/secret.Credential` with optional preselected `SourceStatus`
metadata (source/name/existing state only, no value). When present, `Status` emits that
metadata without running the generic keyring/env/file walk or reference resolver; clear
`ConfigValue` and do not return an ignored malformed reference. Set `Selected` only for
an existing `selected` state. Without this metadata, existing reference and ordinary
status behavior remains unchanged. `lib/configcmd/auth.go` keeps its renderer (FR-027).

jget computes this metadata from the same declaration-selection helpers as runtime. A
winning environment row names the exact variable; a selected literal/empty file value can
also describe selected/unavailable without accidentally probing an automatic keyring.
For a selected reference, retain the existing injected local-availability checker instead
of resolving the credential. The shared library does not learn jget ordering or origins.

**Rationale**: current `secret.Status` tries `Ref` first, otherwise rbw/security before env.
Clearing `Ref` alone therefore reports a source runtime does not use. Metadata is the
smallest generic escape hatch; it introduces neither new source/state names nor fields
in the rendered payload.

Inventory records remain limited to the selected document and retain its identity/trust.
Selection uses the effective declaration peers permitted by that same invocation's
config-origin rules; do not discover extra configs or borrow unrelated backends. Preserve
selected-document backend availability rules from `lib/configcmd/auth.go`. Distinguish the
record's origin from the token-supplying peer's trust. Test explicit/global/local selection,
duplicates, compatibility, ambiguity, trimmed/empty env values and untrusted origins.

No keyring/Vault I/O may occur for an overridden reference or metadata-only selection.
Selected keyring availability keeps existing bounded local probes; selected Vault checks
backend metadata only, never HTTP or token resolution. Config show still reads the stored
value through `effectiveEntries`/`settingsFor`.

**Alternatives considered**: global environment mutation (races); clearing only `Ref`
(auto-keyring wins); a separate jget formatter (duplicates output contracts); a new policy
flag or callback registry (not needed for one tool-local selection rule).

## D18 — Verification and historical evidence

**Decision**: fix `llms.txt` to distinguish `--version` from logging counts; update jget's
README/installed skill and shared contracts for B. Add test-first tasks for D14–D17, then
run native lint/unit/race, changed non-wiring package coverage >=80%, and four Nix builds.
Use existing version tests in jmdb/jget/jconf and add a focused jmmail version/verbosity
regression if missing (FR-022, SC-007).

**Rationale**: tests and builds at `a0c3e79` pass but do not cover the five defects. Prior
acceptance/review/testing records remain historical; add a pending-amendment notice and
record new outcomes only after implementation. No real secrets, live Vault or Windows
runtime are required. TD021 Windows CA trust and every TLS/CA bound remain unchanged.

**Alternatives considered**: treating green historical checks as release clearance;
claiming Windows execution from cross-compilation; adding a new audit/report subsystem.
All are unnecessary or misleading. Optional after-plan wiki ingest is skipped by request.