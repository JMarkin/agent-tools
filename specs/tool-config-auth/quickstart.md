# Quickstart: verify the shared `config` and `auth status` commands by hand

**Feature**: `specs/tool-config-auth/spec.md` | **Date**: 2026-02-14

Everything runs against a throwaway home, so the real configuration is untouched.

```sh
cd /projects/jmarkin/agent-tools
nix develop                     # go, golangci-lint
make build                      # all four binaries into bin/
export HOME=$(mktemp -d) XDG_CONFIG_HOME=          # empty home for every check
B=$PWD/bin
```

## 1. Inspect without a file

```sh
$B/jconf config
# expect: path = $HOME/.config/jconf/config.toml, then defaults marked # default, exit 0
$B/jget config path
# expect: the path and nothing else
```

## 2. Write one key, keep the rest

```sh
mkdir -p work && cd work
$B/jconf config set --local default=prod targets.prod.url=https://wiki.example.com targets.prod.token=secret-token
# expect: refused as a whole, exit non-zero, the offending key and JCONF_PROD_TOKEN hint on stderr
# then, in a git-ignored directory (git init -q && echo '.jconf/' >> .gitignore):
$B/jconf config set --local default=prod targets.prod.url=https://wiki.example.com targets.prod.token=secret-token
cat .jconf/config.toml
cat .jconf/.gitignore
$B/jconf config --local
# expect: targets.prod.token = <masked> # file and default = "prod" # file
```

## 3. Unknown keys survive

```sh
printf 'default = "keep"\n[custom]\nnote = "handwritten"\n' > .jconf/config.toml
$B/jconf config set --local targets.dev.url=https://dev.example.com
grep -q handwritten .jconf/config.toml && echo "unknown key survived"
```

## 4. Conflicts and refusal

```sh
$B/jconf config set --local --global a=1 ; echo "exit=$?"        # usage error, nothing written
$B/jconf config set --local --config /tmp/x.toml a=1 ; echo "$?"  # usage error
```

## 5. Credential sources and unlock

```sh
export JCONF_PROD_TOKEN=secret-token
$B/jconf auth status
# expect: credential: targets.prod.token (required), sources in order rbw, security, env, file;
#         env marked selected, no value anywhere
unset JCONF_PROD_TOKEN
$B/jconf auth status ; echo "exit=$?"
# expect: non-zero, no source selected
rbw add jconf/prod     # store a password for the same account, then:
$B/jconf auth status
# expect: rbw selected, later sources "not tried"
rbw lock               # a locked vault must neither block nor hang, and must never be unlocked by us
$B/jconf auth status
# expect: rbw marked "locked", the next source tried, no prompt
$B/jconf page get 1    # expect: source "locked" reported with a hint to unlock by hand, command fails cleanly
$B/jconf page get 1 </dev/null   # same, no prompt, no waiting
```

## 6. Setup from nothing

```sh
cd "$(mktemp -d)"
$B/jmdb status        # expect: "no config at ..." plus a hint naming jmdb config init; nothing created
$B/jmdb config init   # interactive: URL, then alias; a file appears
$B/jmdb status        # expect: works now, no prompt
```

## 7. Cleanup and lint

```sh
cd /projects/jmarkin/agent-tools
make test && make lint
nix build .#jmdb .#jget .#jmmail .#jconf
```

## 8. Packaged configuration is gone

```sh
rg -n "home\.file" nix/home-manager/jmdb.nix nix/home-manager/jmmail.nix   # expect: no matches
rg -n "sessionVariables" nix/home-manager/jmdb.nix nix/home-manager/jmmail.nix  # expect: still present
```
