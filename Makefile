BINARY    := wcli
CMD       := ./cmd/wcli
DIST      := dist

COVERAGE_PROFILE := coverage.out
COVERAGE_FLOOR   := 94.1

VERSION   := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT    := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE      := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS   := -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: all
all: build

.PHONY: build
build: ## Build ./wcli with version info, trimming local build paths from the binary.
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) $(CMD)

.PHONY: test
test: ## Run the test suite.
	go test ./...

.PHONY: test-race
test-race: ## Run the test suite with the race detector.
	go test -race ./...

.PHONY: vet
vet: ## Run go vet.
	go vet ./...

.PHONY: fmt-check
fmt-check: ## Fail if any file is not gofmt-clean.
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt needed on:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

.PHONY: vuln
vuln: ## Run govulncheck (installs it into GOBIN if missing).
	@command -v govulncheck >/dev/null || go install golang.org/x/vuln/cmd/govulncheck@039e9e7ff8de846d324f0c5d818718b35cb10194
	govulncheck ./...

.PHONY: cover
cover: ## Run the race test suite with coverage and fail if the total is below COVERAGE_FLOOR.
	WITHINGS_KEYRING_BACKEND=file go test -race -covermode=atomic -coverprofile=$(COVERAGE_PROFILE) ./...
	@total=$$(go tool cover -func=$(COVERAGE_PROFILE) | awk '/^total:/ {sub("%", "", $$3); print $$3}'); \
	echo "total coverage: $$total% (floor $(COVERAGE_FLOOR)%)"; \
	awk -v total="$$total" -v floor="$(COVERAGE_FLOOR)" 'BEGIN { exit (total + 0 >= floor + 0) ? 0 : 1 }' || { \
		echo "coverage $$total% is below the floor of $(COVERAGE_FLOOR)%"; \
		exit 1; \
	}

.PHONY: check
check: vet fmt-check cover ## Everything CI runs: vet, fmt-check, race tests with the coverage floor and the comment guard.

.PHONY: release-check
release-check: ## Validate .goreleaser.yaml.
	goreleaser check

.PHONY: snapshot
snapshot: ## Local dry run of the release: all archives + the cask in dist/, nothing published.
	goreleaser release --snapshot --clean

.PHONY: release-local
release-local: ## Cut a real release of the tag on HEAD from this machine (see docs/RELEASING.md).
	@command -v goreleaser >/dev/null || { echo "goreleaser not found: brew install goreleaser"; exit 1; }
	@gh auth token >/dev/null || { echo "gh is not logged in: gh auth login"; exit 1; }
	@test -z "$$(git status --porcelain)" || { echo "working tree is dirty; commit or stash first"; exit 1; }
	@git describe --tags --exact-match HEAD >/dev/null 2>&1 || { echo "HEAD is not tagged: git tag -s vX.Y.Z -m vX.Y.Z"; exit 1; }
	GITHUB_TOKEN=$$(gh auth token) HOMEBREW_TAP_GITHUB_TOKEN=$$(gh auth token) goreleaser release --clean $(if $(filter 1,$(WITHINGS_RELEASE_ATTEST)),,--skip=sign)

.PHONY: clean
clean: ## Remove build artifacts.
	rm -f $(BINARY)
	rm -rf $(DIST)

.PHONY: help
help: ## List targets.
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'
