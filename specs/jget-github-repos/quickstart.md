# Quickstart: GitHub Repository Access for jget

**Feature**: `specs/jget-github-repos` | **Date**: 2025-12-02

How to try the feature once implemented, and how to verify it without a GitHub account.

## Prepare

```bash
cd /projects/jmarkin/agent-tools
nix develop            # cgo/yara-x needs the dev shell for build, test and lint
make build             # bin/jget
```

## A token, without writing it anywhere observable

```bash
# Preferred: environment for one shell.
export JGET_GITHUB_TOKEN=...        # read-only token; never paste it into a command line argument

# Or a settings file (owner-only, in .gitignore):
#   ~/.config/jget/settings.toml
#   [github]
#   token = "..."
#   host  = "github.com"            # optional, for a GitHub Enterprise site host
```

Check that nothing leaks:

```bash
bin/jget --print-config | grep -c "$JGET_GITHUB_TOKEN"   # expect 0
```

## Read things

```bash
# A file, verbatim, fenced with its language
bin/jget https://github.com/golang/go/blob/master/src/errors/errors.go

# A directory listing
bin/jget https://github.com/golang/go/tree/master/src/errors

# A repository root: description, default branch, listing, README
bin/jget https://github.com/golang/go

# A private repository, once [github].token is set
bin/jget https://github.com/<org>/<private-repo>/blob/main/README.md

# A specific commit stays stable across reads
bin/jget https://github.com/golang/go/blob/$(git ls-remote https://github.com/golang/go HEAD | cut -f1)/src/errors/errors.go

# Machine-readable envelope
bin/jget --format json https://github.com/golang/go/tree/master/src/errors
```

## See a refusal on purpose

```bash
# No token, a private repository: exit 4, message says it may be private and hints at [github].token
bin/jget https://github.com/<org>/<private-repo>; echo "exit=$?"

# Bad token: exit 5, message names the credential source, never the value
JGET_GITHUB_TOKEN=not-a-token bin/jget https://github.com/<org>/<private-repo>; echo "exit=$?"

# Exhausted quota: exit 6, message carries the reset time from the response headers
```

## Verify without GitHub

```bash
make -C jget test                                  # unit and golden suites, httptest only
make -C jget cover                                 # 80% per changed package
make -C jget lint                                  # gofmt, vet, golangci-lint
nix build .#jget && ./result/bin/jget version
```

## Opt-in live check

The owner-run checklist prints one line per check:

```bash
cd /projects/jmarkin/wt/jget-github-repos
export JGET_GITHUB_TOKEN=...                  # read-only token, never in argv
export JGET_LIVE_GITHUB_REPO=owner/repo        # a repository the token can read
export JGET_LIVE_GITHUB_FILE=README.md         # optional, default README.md
export JGET_LIVE_GITHUB_PRIVATE=owner/private  # optional, enables the 401 check
nix develop --command make -C jget github-live
```

It covers the root, file and listing shapes, the JSON envelope, token absence in every
payload, exit 4 for a missing repository and exit 5 for a rejected token. A check whose
variable is unset prints `skipped` with the name to set.

Whole live suite (`tests/...`, engine included): `make jget-integration` from the repository root.

## What must not happen

- A refusal answered as content, or served from the archive on a later read.
- The token in any stdout, stderr, `--print-config` or archive file.
- A page request to `github.com` before the repository request.
- A request to any host outside the configured GitHub family.
