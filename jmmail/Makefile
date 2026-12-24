# Unit tests need nothing but Go; live tests are opt-in through JMMMAIL_TEST_* env.
GO ?= go
BIN := bin/jmmail

PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

# 80 % per package; internal/cli is exempt because cobra wiring is not unit-testable there.
COVER_MIN ?= 80
COVER_EXEMPT := jmmail/internal/cli

.PHONY: build test test-live lint cover check cross

build:
	CGO_ENABLED=0 $(GO) build -o $(BIN) ./cmd/jmmail

# Empty JMMMAIL_TEST_* variables are how the live tests skip.
test:
	JMMMAIL_TEST_EWS_URL= JMMMAIL_TEST_IMAP_HOST= $(GO) test ./... -count=1

# Needs real credentials in the environment; never run in CI.
test-live:
	$(GO) test ./... -count=1 -tags live

lint:
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "gofmt -w needed:"; echo "$$unformatted"; exit 1; fi
	$(GO) vet ./...
	golangci-lint run

check: lint test cover cross

# Per-package coverage gate; packages without tests are reported, not failed.
cover:
	@set -e; failed=0; \
	for pkg in $$($(GO) list ./...); do \
		case "$$pkg" in */$(COVER_EXEMPT)|*/jmmail/cmd/*) echo "exempt $$pkg"; continue;; esac; \
		out=$$(JMMMAIL_TEST_EWS_URL= JMMMAIL_TEST_IMAP_HOST= $(GO) test -cover "$$pkg" 2>&1); \
		case "$$out" in *"[no test files]"*) echo "no tests $$pkg"; continue;; esac; \
		pct=$$(printf '%s\n' "$$out" | sed -n 's/.*coverage: \([0-9][0-9.]*\)%.*/\1/p' | tail -1); \
		if [ -z "$$pct" ]; then echo "no tests $$pkg"; continue; fi; \
		if awk "BEGIN{exit !($$pct >= $(COVER_MIN))}"; then \
			echo "ok $$pct% $$pkg"; \
		else \
			echo "FAIL $$pct% < $(COVER_MIN)% $$pkg"; failed=1; \
		fi; \
	done; \
	exit $$failed

# The shipped binary is cgo-free, so every release target cross-builds from any host.
cross:
	@set -e; for platform in $(PLATFORMS); do \
		GOOS=$${platform%/*} GOARCH=$${platform#*/} CGO_ENABLED=0 \
			$(GO) build -o $(BIN)-$${platform%/*}-$${platform#*/} ./cmd/jmmail; \
		rm -f $(BIN)-$${platform%/*}-$${platform#*/}; \
		echo "ok $$platform"; \
	done
