# Configuration

`jget` is configured from four sources. Later sources win:

1. built-in defaults,
2. one config file, the first candidate that exists: `--config <path>`, then
   `$JGET_CONFIG`, then `./.jget/settings.toml`, then
   `$XDG_CONFIG_HOME/jget/settings.toml` (usually `~/.config/jget/settings.toml`), then
   `~/.config/jget/settings.toml`,
3. `JGET_*` environment variables,
4. command-line flags.

A run needs no config file at all, and nothing is ever created. An explicit `--config` or
`$JGET_CONFIG` path that does not exist is reported as `config file ignored: ...` and does
not fall back to a discovered file.

`jget --print-config` prints the resolved values and never prints a secret;
`jget doctor` reports the same configuration with a check per subsystem.

Booleans (`setBool`) read anything except `0`, `false`, `no` (case-insensitive)
as true; an unset variable leaves the earlier value alone. Durations
(`JGET_MAX_STALE`) use Go syntax: `90s`, `15m`, `1h30m`.

## Paths

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `XDG_CONFIG_HOME` | path | `~/.config` | — | base for `jget/settings.toml` and `jget/plugins.toml` |
| `XDG_DATA_HOME` | path | `~/.local/share` | — | base for the archive when `JGET_ARCHIVE_DIR` is unset |
| `XDG_STATE_HOME` | path | `~/.local/state` | — | base for the state dir when `JGET_STATE_DIR` is unset |
| `JGET_ARCHIVE_DIR` | path | `$XDG_DATA_HOME/jget/archive` | `--archive-dir`, `archive_dir` | archive root: one directory per URL, one directory per version |
| `JGET_STATE_DIR` | path | `$XDG_STATE_HOME/jget` | `state_dir` | session keys (AES-256-GCM, `0600`) and the 14-day browser-version cache |

## Project settings

A `./.jget/settings.toml` in the working directory is the third candidate of the search
order: when it exists, `jget` reads it instead of the XDG or home file. It is not searched
upward from subdirectories, and nothing is cached between runs.

| Property | Rule |
| --- | --- |
| keys | the same keys as the user file, plus `[[confluence.instances]]` |
| precedence | flags → `JGET_*` variables → project settings → XDG file → home file → defaults |
| trust | the file must be owned by you with no group or other permission bit (`0600`); otherwise it is ignored with one warning naming the path and the permission |
| secrets | allowed in an instance entry; the example file is safe to commit |

```toml
format = "md"

[[confluence.instances]]
url   = "https://wiki.example.com" # origin only, no path
name  = "wiki"                     # optional label used in messages
user  = "me"                       # optional; with a token it becomes HTTP Basic
token = "<personal access token>"  # no user → Bearer
```

`.jget/settings.toml` is listed in the repository `.gitignore`; a committed
`.jget/settings.example.toml` carries placeholders only. A file that arrives with a checkout
is inert until you `chmod 600` it.

## Output and diagnostics

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `JGET_VERBOSE` | bool | false | `--verbose`, `verbose` | adds the `info` level to stderr diagnostics; stdout and the envelope do not change |

`--color=auto\|always\|never` and `--format=md\|json\|jsonl` have no environment
variable; set them in the config file (`color`, `format`) or per call.

## Cache and archive

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `JGET_MAX_STALE` | duration | `0` (always revalidate) | `--max-stale`, `max_stale` | serves a stored version without any request when it was validated within this window; the envelope then reports `cache: "stale"` (`cache: "offline"` under `--offline`). `--refresh` and `no-store` still win, and another credential fingerprint is never served |
| `JGET_ARCHIVE` | bool | true | `archive` | `0` stops every write to the archive; reads and `--offline` keep working |
| `JGET_ARCHIVE_RAW` | bool | true | `archive_raw` | `0` stores metadata and markdown only, like `--no-raw`; saves the compressed raw body |

## Guards

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `JGET_GUARD_ACTION` | `redact` \| `refuse` | `redact` | `guard_action` | `redact` removes the matched span from the payload and reports it; `refuse` aborts with exit 4 instead of delivering the body |
| `JGET_GUARD_BYPASS` | bool | false | `guard_bypass` | delivers bodies unscanned for one run and prints an audited `warn` line on stderr |

## Network

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `HTTP_PROXY`, `http_proxy` | URL | — | `--proxy`, `proxy` | proxy for plain-HTTP requests, both transports |
| `HTTPS_PROXY`, `https_proxy` | URL | — | `--proxy`, `proxy` | proxy for HTTPS requests, both transports |
| `NO_PROXY`, `no_proxy` | host list | — | — | hosts that bypass the environment proxy. An explicit `--proxy` ignores it |
| `JGET_SSRF_ALLOW_PRIVATE` | bool | false | `ssrf_allow_private` | stops blocking loopback, link-local, cloud-metadata and private ranges. Diagnostics and tests only |
| `JGET_SSRF_ALLOWLIST` | comma CIDRs | — | `ssrf_allowlist` | re-allows the listed ranges even when the private block is on |

`ALL_PROXY` is not read: neither transport resolves it.

## Browser

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `JGET_CDP_URL` | URL | — | `--cdp-url`, `cdp_url` | attach to any running CDP endpoint instead of starting a browser, e.g. `http://127.0.0.1:9222` |
| `JGET_BROWSER_PATH` | path | — | `--browser-path`, `browser_path` | executable the renderer launches. There is no autodiscovery anymore: an empty value means no local browser |
| `JGET_KITESURF_ARTIFACT` | path | `$XDG_CACHE_HOME/jget/kitesurf.smolmachine` | `--kitesurf-artifact`, `kitesurf_artifact` | offline engine image: the fallback machine and the per-render machine start from it |
| `JGET_NO_VM_COOKIES` | bool | false | `--no-vm-cookies`, `no_vm_cookies` | stops the import of browser cookies into the engine session |
| `JGET_ENGINE_IDLE` | duration | `1h` | `--engine-idle`, `engine_idle` | how long the warm engine machine may sit unused before it stops itself; `0` never stops it |
| `JGET_NO_WARM_ENGINE` | bool | false | `--no-warm-engine`, `no_warm_engine` | skip the warm machine and render in a machine per fetch, as before |

`--no-browser` (TOML `no_browser`) turns the browser rung off entirely; it has
no environment variable.

The render path is chosen once per command, first match wins:

1. `--no-browser` — no render at all.
2. `--cdp-url` — attach to that endpoint.
3. `--browser-path` — launch that executable.
4. the warm engine machine — one long-lived machine reused by every render;
5. the engine artifact — one Cloudflare Kitesurf machine per rendered fetch,
   which is also the fallback when the warm machine cannot be made healthy.

Without hardware virtualisation and without cases 2 and 3, rendering is
unavailable and jget says so on stderr; a failed render keeps the static result.
The fallbacks are silent: output, `resolved_mode` and exit codes do not change
because a machine was reused, restarted or skipped.

The request identity (User-Agent, client hints, header order) is a pinned browser
profile from `internal/fingerprint`, cached in `JGET_STATE_DIR/fingerprint.json`
for 14 days. Bumping the version table there regenerates the pin on the next run,
so an upgrade never keeps advertising the version the old build shipped.

### The engine machine

The default render path keeps one Cloudflare Kitesurf engine alive in a smolvm
microVM, named `jget-engine`, and every render attaches to it. Nothing of the
host filesystem is mounted into the machine: network is the only capability, and
the only published port is the engine's CDP port on host loopback. The machine is
created from the digest-pinned image, so no artifact is needed for it; the
artifact remains the offline path and the per-render fallback.

The machine stops itself after `engine_idle` (default one hour) with no jget
running: a detached `jget engine reap` child wakes once a minute and removes it.
`jget engine status|start|stop` inspect, prime and remove it by hand. The state is
small and lives under `$XDG_STATE_HOME/jget/engine/`: `machine.json` (the record),
`render.lock` and `create.lock` (kernel file leases), `reaper.pid`, `reaper.log`.
There is no "stopped" record: a stop deletes both the machine and the record.

Cookies are refreshed on every render: values read from the browser profile are
injected and overwrite the same name/domain/path, while cookies the engine earned
itself (anti-bot clearances above all) stay until the machine stops. Nothing is
ever written back to the browser profile.

The artifact is one self-contained executable (~171 MB), packed from
`ghcr.io/cloudflare/kitesurf@sha256:ea0f4459d6e268c3cdd4d511423cf3f413d803e7edb0a63a62e2fae2f5223244`
(engine version 2026.11.11):

```sh
nix build .#kitesurf-smolmachine && ./result/bin/create-kitesurf-smolmachine ~/.cache/jget
```

Packing needs `/dev/kvm` (Linux) or Hypervisor.framework (macOS arm64) and ~8 GiB
free while it runs; the script refuses to overwrite an existing artifact unless
`FORCE=1`. Before feature 004 every render paid a machine boot: ~8.5 s cold,
~2.5 s warm. With the warm machine the boot leaves the request path; the target
is a rendered fetch under 1.2 s, measured by `make live` on the owner's host.

Cookies from the selected source (`--cookies`, `--firefox-profile`) go into the
engine session before the first navigation, unless `--no-vm-cookies`. Values are
never printed.

### Engine unavailable

`jget doctor` warns about the same conditions without starting anything, but it
checks the default artifact locations only — a path given to
`--kitesurf-artifact` is not what it looks at. The artifact lookup itself tries
the configured path first, then `<cache home>/jget/kitesurf.smolmachine`, then
`share/jget/kitesurf.smolmachine` next to the executable. Each stderr line is
followed by `  hint: ...` naming the next step.

| stderr line | Cause | Fix |
| --- | --- | --- |
| `jget: warn: engine unavailable: <paths> are missing` | no artifact at any of the tried paths | run the packer, or point `--kitesurf-artifact` at an existing file |
| `jget: warn: engine unavailable: cannot run smolvm` | `smolvm` is not on `PATH` | `nix develop`, or install smolvm |
| `jget: warn: engine unavailable: hardware virtualisation is not available (no /dev/kvm)` | the host cannot boot a microVM | enable KVM, or pass `--cdp-url` / `--browser-path` |

An artifact that exists but cannot run names its own reason: `<path> is missing`,
`<path> is not a regular file`, `<path> is not executable`.

The Nix package puts `smolvm` on the wrapped binary's `PATH`, so the warm machine
works out of the box; the `cannot run smolvm` row applies to a hand-built binary
(`go build`, `go install`) run outside the devShell.

A warm machine that cannot be used never changes a fetch: jget falls back to the
per-render machine and then to the static result, silently. `jget doctor` has one
`engine` row (`jget-engine running … / stopped / unresponsive / stale image`)
and one `browser` row: with no artifact on the host it reports the warm machine
instead of the missing file, because the machine needs no artifact. `--verbose`
prints why a fallback happened.

## Cookies

| Variable | Type | Default | Flag / TOML | Effect |
| --- | --- | --- | --- | --- |
| `JGET_FIREFOX_PROFILE` | path | auto-discovered | `--firefox-profile`, `firefox_profile` | Firefox profile dir, or a `cookies.sqlite` path. Use it when the profile lives outside the standard root (on macOS only `~/Library/Application Support/Firefox` is searched); Linux already reads `~/.mozilla/firefox` and `$XDG_CONFIG_HOME/mozilla/firefox` |

`--cookies` (TOML `cookies`, default `auto`) picks the source: `auto`, `chrome`,
`brave`, `firefox`, `safari`, `edge` or `none`.

## Credentials

These are secrets. They are read from the environment or from an owner-only settings file,
never from argv, and never appear on stdout, in an error message or in a log line.

| Variable | Type | Used by | Effect |
| --- | --- | --- | --- |
| `JGET_LOGIN_<NAME>_USER` | string | `jget login --session <name>` | form login user for the session; `<NAME>` is the session name uppercased |
| `JGET_LOGIN_<NAME>_PASSWORD` | string | `jget login --session <name>` | form login password for the same session |
| `JGET_OTP_<NAME>_SECRET` | base32 string | `jget otp <name>`, `login --otp-secret-env` | TOTP secret; the generated code is the only thing printed |
| `JGET_KEYCHAIN_INTERACTION` | `never` | `jget fetch`, `jget cookies` | `never` forbids waiting for a keychain prompt: a read that would block fails fast with exit 4 and a hint. Any other value allows the prompt |

Session cookies are stored encrypted under `JGET_STATE_DIR`; the archive keys a
version by the fingerprint of cookie *names* plus a hash of the authorization value, so a
different credential set never reads another identity's body.

### Confluence instances

A Confluence credential lives in a `[[confluence.instances]]` entry, in the project settings
file or in the user config file. There is no environment variable for it.

| Field | Type | Effect |
| --- | --- | --- |
| `url` | origin | the instance this entry speaks for, matched by scheme, host and port |
| `token` | secret | alone: `Authorization: Bearer <token>` |
| `user` | string, optional | with a token: `Authorization: Basic base64(user:token)` |
| `name` | string, optional | label used in warnings and errors; defaults to the origin |

A project entry wins over a user-configuration entry for the same origin, a duplicate origin
warns once, and a credential is sent only to the origin of its own entry. When a settings entry
supplies the credential, the envelope reports `credential_source: "settings"`.

### Code hosts

A code host is one deployment jget may read repositories from: `github`, `gitlab`,
`forgejo` or `gitea`. Declare every deployment in one list. `kind` picks the URL grammar,
the interface base and the authentication scheme; nothing else in the tool changes when a
host is added.

```toml
[[code_hosts]]
kind = "github"
url  = "https://github.example.com"

[[code_hosts]]
kind = "gitlab"
url  = "https://gitlab.example.com"
name = "corp" # optional label: its token is JGET_CORP_TOKEN

[[code_hosts]]
kind = "forgejo"
url  = "https://code.example.com"
name = "home"

[[code_hosts]]
kind = "gitea"
url  = "https://gitea.example.org"
```

No token is written to the file; see the precedence below.

| Field | Required | Rule |
| --- | --- | --- |
| `kind` | yes | `github`, `gitlab`, `forgejo`, `gitea`. Any other name is a usage error naming the four, exit 2 |
| `url` | yes | a bare `https://host[:port]` origin: no path, no query, no fragment, no `user:token@`. A trailing `/` is ignored. A plain-`http` deployment is not supported |
| `name` | no | label used in messages; `JGET_<NAME>_TOKEN` is its variable |
| `token` | no | the secret; an entry without one reads anonymously |

Interface base and header per kind. The header is sent only to a host of the entry's own
deployment, and an anonymous read sends none:

| Kind | Interface base | Header |
| --- | --- | --- |
| `github` | `api.github.com`, or `https://<host>/api/v3` on a self-hosted deployment | `Authorization: Bearer <token>` |
| `gitlab` | `https://<host>/api/v4` | `PRIVATE-TOKEN: <token>` |
| `forgejo` | `https://<host>/api/v1` | `Authorization: token <token>` |
| `gitea` | `https://<host>/api/v1` | `Authorization: token <token>` |

The three link shapes, spelled the way each host's own web UI spells them:

| Kind | File | Directory | Root |
| --- | --- | --- | --- |
| `github` | `/<o>/<r>/blob/<ref>/<path>` | `/<o>/<r>/tree/<ref>[/<path>]` | `/<o>/<r>` |
| `gitlab` | `/<project>/-/blob/<ref>/<path>` | `/<project>/-/tree/<ref>[/<path>]`, legacy without `/-/` | `/<project>` |
| `forgejo` | `/<o>/<r>/src/branch/<ref>/<path>`, `src/tag`, `src/commit`, `raw/...` | `/<o>/<r>/src/branch/<ref>[/<path>]` | `/<o>/<r>` |
| `gitea` | same as `forgejo` | same as `forgejo` | same as `forgejo` |

`<project>` is the whole GitLab path, subgroups included (`group/sub/project` is one
project, not a nested repository). A link that names no ref takes the repository's default
branch and reports it; jget never assumes `main`. Issue, merge-request, pull-request, wiki
and release links on any kind keep the page conversion.

Credential precedence, per entry, first non-empty wins:

1. `JGET_<NAME>_TOKEN` when the entry has a `name`,
2. `JGET_<KIND>_TOKEN`, for example `JGET_GITLAB_TOKEN`,
3. the vendor's own variable, only when the entry's origin is the vendor's own:
   `GITHUB_TOKEN` on `github.com`, `GITLAB_TOKEN` on `gitlab.com`. `forgejo` and `gitea`
   have none. The previous release's `[github]` section is the exception: its
   `JGET_GITHUB_TOKEN` and `GITHUB_TOKEN` answer for the deployment `JGET_GITHUB_HOST` or
   its `host` names, a self-hosted one included,
4. the project settings entry with the same kind and origin,
5. the user config entry with the same kind and origin.

An entry without a token answers anonymously and never borrows another host's token. The
envelope's `credential_source` names the step (`env:JGET_CORP_TOKEN`, `env:GITLAB_TOKEN`,
`[github]`, `project`, `user`), never the value; `--print-config` prints
`token = "REDACTED"`.

Two entries on one origin: the first wins and the run prints one warning naming the origin
and the ignored entry. Two deployments of one kind are legal and keep their own tokens.

A declared origin is reachable even on a private address: writing it down is the
permission. Every host that was not declared keeps the private-range refusal, so
`JGET_SSRF_ALLOW_PRIVATE` is not needed for a code host.

| Code | Meaning on this path |
| --- | --- |
| 4 | the repository, the ref or the path is absent, or invisible to this credential: `not found: <endpoint>, or not visible to credential <source>`. A ref the repository does not carry names the repository and the ref: `gitlab: <project> has no ref "<ref>"` |
| 5 | the credential was rejected (`<kind> credential rejected by <endpoint>`), or was never sent (`<kind> credential required by <endpoint>`) |
| 6 | the quota is exhausted; the message carries the reset time the host's headers report |
| 8 | the network, DNS, TLS or proxy failed |

The same cause gives the same code on every kind. A refusal is never stored, so it is
never served from the archive as content, and a refused link in a batch does not abort the
rest.

### GitHub repositories

This is the previous release's single-deployment form, still read as one `github` entry
whose source label is `[github]`. It keeps working, and `[[code_hosts]]` is the way to
declare more.

A GitHub token lives in a `[github]` section, in the project settings file or in the user
config file, or in the environment.

```toml
[github]
token = "..."
host  = "github.com"   # optional; a GitHub Enterprise site host
```

| Variable | Effect |
| --- | --- |
| `JGET_GITHUB_TOKEN` | the token; wins over every file |
| `GITHUB_TOKEN` | the token, when the tool-specific variable is unset |
| `JGET_GITHUB_HOST` | the deployment the environment token answers for; `github.com` by default |

Order: `JGET_GITHUB_TOKEN`, `GITHUB_TOKEN`, the trusted project `[github]`, the user `[github]`.
A project section without its own token never redirects a token from another source.

The token answers for every host of one deployment: the site, the raw-content host, the
interface host and the archive host. It never travels to another host, and the page cookies
of a request never travel with it. A repository read uses this credential only: an explicit
`--header` or a named session applies to the page request, which a repository read does not
make.

With a token, private repositories and the raised quota work. Without one, public repository
links still work at the anonymous quota. The envelope reports `credential_source` as
`env:JGET_GITHUB_TOKEN`, `env:GITHUB_TOKEN`, `project` or `user`, never the value.

A repository read answers a file, a directory listing or the repository root with its README.
It addresses the resolved commit, so repeated reads of the same revision are stable, and the
archive stores the rendition under the existing credential-scoped key. The exit codes are
the ones the [code hosts](#code-hosts) section lists, because it is the same read path.

### A private repository answers 404

GitHub answers `404` instead of `403` for a repository the credential cannot
see, so it cannot be used to probe for private repositories. The message says
"or not visible to this credential", exit 4, and nothing is stored.

Check the credential outside the tool before blaming the read:

```bash
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $JGET_GITHUB_TOKEN" \
  https://api.github.com/repos/<owner>/<repo>
```

A `200` here with a refusal in the tool is a defect worth reporting. A `404`
means the token does not see the repository: a fine-grained token must select it
in *Repository access* and be approved by its organization, a classic one needs
the `repo` scope and an SSO authorization.

## Live test suite

Only read by tests behind the `live` build tag; `go test ./...` never uses them.

| Variable | Effect |
| --- | --- |
| `JGET_LIVE_AUTH_URL` | page that requires a session, for the authenticated live fetch |
| `JGET_LIVE_AUTH_COOKIE` | cookie name the live fetch sends |
| `JGET_LIVE_AUTH_VALUE` | cookie value for that name |
| `JGET_LIVE_CONFLUENCE_URL` | Confluence page for the live provider test; its credential comes from `.jget/settings.toml`, and the test skips when the variable is unset |
| `JGET_LIVE_GITHUB_REPO` | `owner/repo` a token can read, for the live repository read |
| `JGET_LIVE_GITHUB_FILE` | path inside that repository for the file check; `README.md` by default |
| `JGET_LIVE_GITHUB_PRIVATE` | `owner/repo` that only a token can read; skipped when unset |
| `JGET_GITHUB_TOKEN` | token for both GitHub live cases; the cases skip when it is unset |
| `JGET_LIVE_<KIND>_URL` | deployment of one code host kind; `JGET_LIVE_GITHUB_URL` defaults to `https://github.com`, the other kinds skip when unset |
| `JGET_LIVE_<KIND>_REPO` | `owner/repo` or GitLab project path the checklist reads on that kind; the kind skips when unset |
| `JGET_LIVE_<KIND>_FILE` | path inside that repository for the file check; `README.md` by default |
| `JGET_LIVE_<KIND>_PRIVATE` | `owner/repo` that only a token can read; the kind's own repository when unset |
| `JGET_<KIND>_TOKEN` | token of that kind (`JGET_GITLAB_TOKEN`, `JGET_FORGEJO_TOKEN`, `JGET_GITEA_TOKEN`); never a flag |

The owner-run checklist prints one line per check and needs only the live tag:

```bash
JGET_GITHUB_TOKEN=... JGET_LIVE_GITHUB_REPO=owner/repo JGET_LIVE_GITHUB_PRIVATE=owner/private \
  make -C jget github-live
```

It covers the three document shapes, the JSON envelope, token absence in every
payload, exit 4 for a repository that does not exist and exit 5 for a rejected
token. A skipped line names the variable to set.

The code-host checklist covers all four kinds, one line per kind and case: the root, a
file, a directory, the private repository, a wrong token, a missing repository, and the
quota when the host reports one. It prints the kind, the case and the state, and never a
token or its prefix:

```bash
JGET_LIVE_GITLAB_URL=https://gitlab.example.com JGET_LIVE_GITLAB_REPO=team/app \
  JGET_GITLAB_TOKEN=... make -C jget codehosts-live
```

## See also

- `specs/001-agent-web-fetch/contracts/cli.md` — flags, exit codes, envelope.
- `specs/001-agent-web-fetch/data-model.md` — archive layout and the freshness
  state machine.
