# Stage 5: unit targets need nothing but Go; integration targets need docker compose.
GO ?= go
BIN := bin/jmdb

PG_URL ?= postgresql://jmdb:jmdb@127.0.0.1:55432/shop
CH_URL ?= clickhouse://jmdb:jmdb@127.0.0.1:19000/shop
SQLITE_PATH ?= $(CURDIR)/testdata/sqlite/shop.db

PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64

.PHONY: build test lint up down test-integration check cross

build:
	CGO_ENABLED=0 $(GO) build -o $(BIN) ./cmd/jmdb

# Empty variables are how the live-engine tests skip, so this stays docker-free.
test:
	JMDB_TEST_PG_URL= JMDB_TEST_CH_URL= JMDB_TEST_SQLITE_PATH= $(GO) test ./... -count=1

lint:
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "gofmt -w needed:"; echo "$$unformatted"; exit 1; fi
	$(GO) vet ./...
	golangci-lint run

up:
	docker compose up -d --wait

down:
	docker compose down -v

# -p 1: the packages share one live database, so one package's snap of the whole
# catalog races another package dropping its fixture tables.
test-integration:
	JMDB_TEST_PG_URL='$(PG_URL)' JMDB_TEST_CH_URL='$(CH_URL)' \
	JMDB_TEST_SQLITE_PATH='$(SQLITE_PATH)' $(GO) test ./... -count=1 -p 1

check: lint test cross

# The shipped binary is cgo-free, so every release target cross-builds from any host.
cross:
	@set -e; for platform in $(PLATFORMS); do \
		GOOS=$${platform%/*} GOARCH=$${platform#*/} CGO_ENABLED=0 \
			$(GO) build -o $(BIN)-$${platform%/*}-$${platform#*/} ./cmd/jmdb; \
		rm -f $(BIN)-$${platform%/*}-$${platform#*/}; \
		echo "ok $$platform"; \
	done
