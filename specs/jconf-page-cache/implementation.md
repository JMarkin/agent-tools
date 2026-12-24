# Implementation report

Completed T001–T050. The three CLIs share line selection, Markdown navigation
where applicable, and pinned output parents for jget and jconf. Only jconf
publishes changes. The implementation keeps the existing jget archive keys
and checks a separate session digest and guard evidence before selection.

## Validation

Tests used local fixtures, isolated homes and disabled live endpoints.
The release checks used an isolated source snapshot excluding unrelated
lib/configcmd work. All commands below exited 0 on their final runs.

- make jconf-check, make jmmail-check, make jget-test
- make test, make lint, gofmt -l ., go vet ./..., golangci-lint run
- go test -race -count=1 -cover for jconf/internal/..., lib/{textselect,mdselect,lockfile,safeoutput}, jget/internal/{cli,archive,fetch,guard}, jmmail/internal/{cache,cli,mailbox/imap}
- nix build .#jconf .#jget .#jmmail --no-link
- CGO_ENABLED=0 Windows amd64 cross-build of jget

Coverage (%): textselect 100, mdselect 96.7, lockfile 87.9, safeoutput 82.2;
jconf cache 80.8, CLI 90.9, md 90.4, output 92.0, confluence 84.3;
jget archive 83.4, fetch 90.2, guard 91.0, CLI 86.7;
jmmail cache 81.7, IMAP 85.9, CLI 78.9 (wiring exemption).
The mail coverage target now matches module-qualified package paths.
The jconf sandbox supplies Git for the staging protection test.

Temporary Go overlay tests compared lines 2:6 across all three CLIs and
the Deploy section and outline across jconf and jget. Outputs matched.
A skill walkthrough used a fake Confluence server: path, offline lines,
live read, full preview beyond byte 20000, one pinned PUT, offline version 8.
Package tests cover the other quickstart cases with separate fixtures.

Review regressions include late DOM findings, assembled listings and outlines,
header and cookie scope, no-store, linked output ancestors and missing cache
roots, UIDVALIDITY changes, conflicting URL IDs, redirect replay, protected
CDATA, lagging title lookups and mandatory status truncation.

No live Confluence, web or mail integrations, deployment or push. Offline
snapshots can outlive revoked permissions. Use separate targets per account.
