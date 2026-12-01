# Root targets delegate to the tool that owns the detail; each tool keeps its Makefile.
GO ?= go

.PHONY: build test lint integration jmdb-% jget-% jmmail-% jconf-%

build:
	$(GO) build -o bin/ ./jmdb/cmd/jmdb ./jget/cmd/jget ./jmmail/cmd/jmmail ./jconf/cmd/jconf

# Live-engine tests skip on empty vars, so this stays docker- and network-free.
test:
	JMDB_TEST_PG_URL= JMDB_TEST_CH_URL= JMDB_TEST_SQLITE_PATH= $(GO) test ./... -count=1

lint:
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then \
		echo "gofmt -w needed:"; echo "$$unformatted"; exit 1; fi
	$(GO) vet ./...
	golangci-lint run

integration: jmdb-integration jget-integration

# Any other per-tool target passes straight through: make jmdb-test, jmdb-build, ...
jmdb-%:
	$(MAKE) -C jmdb $*
jget-%:
	$(MAKE) -C jget $*
jmmail-%:
	$(MAKE) -C jmmail $*
jconf-%:
	$(MAKE) -C jconf $*

# Each tool names its live suite differently; these are the short forms.
jmdb-integration:
	$(MAKE) -C jmdb test-integration
jget-integration:
	$(MAKE) -C jget live
