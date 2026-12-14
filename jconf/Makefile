GO ?= go
BIN := bin/jconf
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

# The shipped binary is cgo-free; tests must build the same way.
export CGO_ENABLED = 0

.PHONY: build test integration lint check cross tidy hash rename

build:
	$(GO) build -o $(BIN) ./cmd/jconf

test:
	$(GO) test ./... -count=1

integration:
	$(GO) test -tags=integration ./internal/cli -run '^TestVaultLive$$' -v -count=1

lint:
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "gofmt -w needed:"; echo "$$unformatted"; exit 1; fi
	$(GO) vet ./...
	golangci-lint run

check: lint test cross

tidy:
	$(GO) mod tidy

# The shipped binary is cgo-free, so every target cross-builds from any host.
cross:
	@set -e; for platform in $(PLATFORMS); do \
		GOOS=$${platform%/*} GOARCH=$${platform#*/} CGO_ENABLED=0 \
			$(GO) build -o /dev/null ./cmd/jconf; \
		echo "ok $$platform"; \
	done

# nix prints the real vendorHash on a mismatch; this pastes it into nix/package.nix.
hash: tidy
	@out="$$(nix build --no-link --print-out-paths . 2>&1 || true)"; \
	got="$$(printf '%s\n' "$$out" | sed -n 's/.*got: *\(sha256-[^ ]*\).*/\1/p' | head -1)"; \
	if [ -z "$$got" ]; then echo "no vendorHash in nix output:"; printf '%s\n' "$$out"; exit 1; fi; \
	sed -i "s|vendorHash = .*;|vendorHash = \"$$got\";|" nix/package.nix; \
	echo "vendorHash = $$got"

# Rename the placeholder before the first commit: paths, module path and pnames.
rename:
	@test -n "$(NAME)" || { echo "usage: make rename NAME=yourcli"; exit 1; }
	@grep -rl 'jconf' --exclude-dir=.git --exclude-dir=bin --exclude-dir=result \
		--exclude-dir=specs --exclude-dir=.agents --exclude-dir=.specify --exclude-dir=.pi \
		--exclude-dir=nix --exclude=flake.nix --exclude=flake.lock --exclude=stack.nix \
		. | xargs sed -i 's/jconf/$(NAME)/g'
	@mv cmd/jconf cmd/$(NAME)
	@mv skills/jconf skills/$(NAME)
	@echo "renamed to $(NAME): run 'make hash' for the vendorHash"
