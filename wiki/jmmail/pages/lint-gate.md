---
title: Lint gate
type: decision
sources: [S003]
updated: 2025-11-13
---

# Lint gate

`.golangci.yml` from the `nix-templates` go stack is applied as written:
`funlen`, `gocognit`, `gocyclo`, `gocritic` with all style/performance/experimental
tags, `gosec`, `govet`, `staticcheck` and friends (S003). It was red on the
existing code, so the code changed, not the config.

## Config changes

Exactly two, both narrow:

- `_test.go` is exempt from `funlen`/`gocognit`/`gocyclo`. Table-driven tests are
  long by nature; the limits target production code.
- Pre-existing `G104` and `dupl` exemptions from the template are kept.

Everything else is enforced.

## Code that had to change

- `internal/cli/analytics.go` — six command bodies moved into `runProfile`,
  `runSnap`/`snapTable`/`emitProfiles`, `runERD`/`erdTable`, `diffSchemas` plus
  `emitSchemas`/`emitColumnChanges`, `auditTable` plus `structuralIssues`/
  `phantomFKs`/`fkTarget`, `profileColumn` plus `columnStats`/`columnSummary`/
  `valuesSummary`/`numericSummary`/`sampleSummary`. Cognitive complexity went
  from 49 to under 15 per function; observable output is unchanged.
- `internal/cli/schema.go` — `runSchema`, `runDescribe`, `indexLines`, `fkLines`.
- `internal/cli/write.go` — `splitSQL` split into `copyQuoted`,
  `skipLineComment`, `skipBlockComment`, `appendStatement`.
- `internal/format/format.go` — `jsonValue`/`jsonString`/`pyFloat` split
  (`jsonText`, `jsonBool`, `jsonEscapes` map, `pySpecialFloat`, `floatParts`,
  `pyScientific`, `pyFixed`).
- `closeInto` takes an `error` and returns it instead of mutating a `*error`;
  named results on every `Query`/`Sample`/`queryRows` implementation
  (`gocritic` `unnamedResult`).
- `internal/store` writes `connections.json` with `0600` and its directory with
  `0750` (`gosec` `G301`/`G306`) — the file holds connection URLs.
- `cellInt` clamps `uint64` at `math.MaxInt64` (`gosec` `G115`).
- `query.go` builds the count SQL by concatenation instead of `fmt.Sprintf` with
  `%s` inside quotes (`gocritic` `sprintfQuotedString`; `%q` would Go-escape a SQL
  identifier).

## Verification

`make check` (lint + unit + cross) is green, `make test-integration` against the
docker compose engines is green, and `jmmail snap`/`audit`/`describe`/`profile`
output on the seed SQLite database is byte-identical to before the refactor.

## See also

- [Nix toolchain, package and modules](./nix-toolchain.md)
