GO ?= go
COVER_MIN ?= 80
# internal/cli is wiring, cmd/jget is main, internal/browser needs a live engine to cover.
# Its decisions live in the gated internal/browser/engine and internal/browser/plan packages.
COVER_EXEMPT := .*/internal/cli|.*/internal/browser|jget/cmd/jget

# cgo: build/test/lint need pkg-config and yara_x_capi from the devShell (nix develop).
.PHONY: build test lint cover live github-live codehosts-live clean

build:
	$(GO) build ./...

test:
	$(GO) test ./...
	# the !cgo fallback is never exercised by the default build
	CGO_ENABLED=0 $(GO) test ./internal/guard/... ./internal/content/pdf/...

lint:
	gofmt -l .
	$(GO) vet ./...
	golangci-lint run

# Per-package statement coverage gate: 80 % except the exempt paths.
cover:
	@set -eu; \
	for pkg in $$($(GO) list ./... | grep -Ev '^($(COVER_EXEMPT))$$'); do \
		out=$$(mktemp); \
		$(GO) test -covermode=count -coverprofile=$$out $$pkg >/dev/null 2>&1 || { echo "FAIL test $$pkg"; rm -f $$out; exit 1; }; \
		pct=$$($(GO) tool cover -func=$$out | tail -1 | awk '{print $$3}' | tr -d '%'); \
		rm -f $$out; \
		printf '%-45s %s%%\n' "$$pkg" "$$pct"; \
		awk -v p="$$pct" -v m="$(COVER_MIN)" 'BEGIN{exit !(p+0 >= m)}' || { echo "FAIL coverage $$pkg below $(COVER_MIN)%"; exit 1; }; \
	done

live:
	# real network, real artifact: skipped without one (see specs/003-kitesurf-vm-engine/quickstart.md)
	$(GO) test -tags=live ./tests/...

# Owner-run checklist of the GitHub repository read path. Needs
# JGET_LIVE_GITHUB_REPO and, for the private cases, JGET_GITHUB_TOKEN plus
# JGET_LIVE_GITHUB_PRIVATE. Prints one line per check.
github-live:
	$(GO) test -tags=live -run TestManualGitHub -v ./tests/...

# Owner-run checklist of every code host kind. Needs JGET_LIVE_<KIND>_URL and
# JGET_LIVE_<KIND>_REPO; tokens come from JGET_<KIND>_TOKEN. One line per case.
codehosts-live:
	$(GO) test -tags=live -run TestManualCodeHosts -v ./tests/...

clean:
	rm -f coverage.out
