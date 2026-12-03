# Quickstart: jmdb connection store in TOML

**Feature**: `specs/jmdb-toml-config/spec.md`
Validate with shell commands only; no database is needed except where stated.

## Prerequisites

```bash
cd /projects/jmarkin/agent-tools
nix develop          # go, golangci-lint
go build -o bin/jmdb ./jmdb/cmd/jmdb
```

Every scenario below uses a throwaway HOME so the developer's real store is untouched:

```bash
export T=$(mktemp -d) HOME=$T XDG_CONFIG_HOME=$T/xdg
cd $T
```

## S1 — A hand-written store is read (FR-001, FR-003, FR-004, FR-005)

```bash
mkdir -p .jmdb
cat > .jmdb/config.toml <<'EOF'
# local scratch database
active = 'dev'

[connections.dev]
url = 'sqlite:///tmp/s1.db'
driver = 'sqlite'

[connections.prod]
url = 'postgresql://user@127.0.0.1:1/shop'
driver = 'pg'
readonly = true
EOF
JMDB_TEST_SQLITE_PATH=/tmp/s1.db /projects/jmarkin/agent-tools/bin/jmdb status
```

Expected: exit 0, output names alias `dev` and the sqlite URL; the `#` comment causes no
error. `jmdb status --json` shows the same alias.

## S2 — A saved store is valid TOML (FR-002, FR-012)

```bash
/projects/jmarkin/agent-tools/bin/jmdb connect 'sqlite:///tmp/s2.db' --as two
cat .jmdb/config.toml
stat -c '%a' .jmdb/config.toml
```

Expected: the file parses as TOML, contains `[connections.two]` and `active = 'two'`, mode
`600`, and the previous `dev` entry is still there.

## S3 — Read-only survives a round trip (FR-004)

```bash
/projects/jmarkin/agent-tools/bin/jmdb connect 'sqlite:///tmp/s3.db' --as guard --readonly
grep -A3 'connections.guard' .jmdb/config.toml
/projects/jmarkin/agent-tools/bin/jmdb exec 'create table t(i int)'
```

Expected: `readonly = true` present after the save; the write statement is refused with the
two-line read-only error and exit 12.

## S4 — Old store is refused loudly (FR-009, FR-020, FR-021)

```bash
rm -rf .jmdb && mkdir -p .jmdb
cat > .jmdb/connections.json <<'EOF'
{"connections":{"legacy":{"url":"sqlite:///tmp/s4.db","driver":"sqlite"}},"active":"legacy"}
EOF
cp .jmdb/connections.json /tmp/s4.before
/projects/jmarkin/agent-tools/bin/jmdb status; echo "exit=$?"
cmp .jmdb/connections.json /tmp/s4.before && echo "file untouched"
ls .jmdb
```

Expected: one stderr line `error:no_conn|previous-format store .jmdb/connections.json; …`
(`connect` and `--as` both appear), `exit=3`, nothing printed to stdout, the old file byte
identical, and no `config.toml` created.

## S5 — Conversion is one documented step (FR-020)

```bash
/projects/jmarkin/agent-tools/bin/jmdb connect 'sqlite:///tmp/s4.db' --as legacy
mv .jmdb/connections.json /tmp/s4.old && /projects/jmarkin/agent-tools/bin/jmdb status
```

Expected: after re-adding the alias and deleting the old file, `status` works and reports
`legacy`.

## S6 — Broken file is reported, never rewritten (FR-010)

```bash
rm -rf .jmdb && mkdir -p .jmdb
printf 'this is not toml = =\n' > .jmdb/config.toml
cp .jmdb/config.toml /tmp/s6.before
/projects/jmarkin/agent-tools/bin/jmdb status; echo "exit=$?"
cmp .jmdb/config.toml /tmp/s6.before && echo "file untouched"
```

Expected: `error:no_conn|parse .jmdb/config.toml: …`, `exit=3`, file unchanged.

## S7 — Empty file means no connections (FR-011)

```bash
rm -rf .jmdb && mkdir -p .jmdb && : > .jmdb/config.toml
/projects/jmarkin/agent-tools/bin/jmdb connect 'sqlite:///tmp/s7.db' --as first
cat .jmdb/config.toml
```

Expected: no parse error, one connection written.

## S8 — Declarative setup produces a loadable store (FR-016)

```bash
cd /projects/jmarkin/agent-tools
nix build .#jmdb && ./result/bin/jmdb version
```

Then, in a Home Manager configuration with `programs.jmdb.connections` set, `home-manager
build` and check `~/.jmdb/config.toml` parses as TOML and `jmdb status` accepts it.

## Quality gates

```bash
make jmdb-test       # unit tests, no live service
make lint            # gofmt -l, go vet, golangci-lint
nix build .#jmdb && ./result/bin/jmdb version
```

## Docs to spot-check

```bash
rg -n 'connections\.json' skills/ jmdb/README.md llms.txt wiki/ nix/
```

Expected: only historical `specs/` entries and this feature's own artifacts mention the old
name.
