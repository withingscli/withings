# withings build tooling.
#
# `make build` produces ./withings with version metadata baked in via -ldflags;
# `make check` is what CI (and you, before sending a PR) should run.
#
# Releases normally happen in CI: push a signed v* tag and
# .github/workflows/release.yml runs GoReleaser. `make snapshot` is the local
# dry run; `make release-local` cuts a real release from a laptop (see below).

BINARY    := withings
CMD       := ./cmd/withings
DIST      := dist

VERSION   := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT    := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE      := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS   := -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: all
all: build

.PHONY: build
build: ## Build ./withings with version info, trimming local build paths from the binary.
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
	@command -v govulncheck >/dev/null || go install golang.org/x/vuln/cmd/govulncheck@latest
	govulncheck ./...

.PHONY: check
check: vet fmt-check test-race ## Everything CI runs: vet, fmt-check, test-race.

.PHONY: release-check
release-check: ## Validate .goreleaser.yaml.
	goreleaser check

.PHONY: snapshot
snapshot: ## Local dry run of the release: all archives + the cask in dist/, nothing published.
	goreleaser release --snapshot --clean

# First release / fallback path, for when the org's RELEASER_APP_* secrets do
# not exist yet (or Actions is down). Publishes the GitHub release AND pushes
# Casks/withings.rb to withingscli/homebrew-withings using your own gh login,
# which therefore needs push access to both repos:
#
#   git tag -s v0.1.0 -m "v0.1.0"
#   git push origin main v0.1.0
#   make release-local
#
# Pushing the tag also triggers release.yml. Until the RELEASER_APP_* secrets
# exist that run fails at "Mint tap-push token", before it publishes anything,
# so it cannot collide with this one; once they exist, let CI do the release
# and do not run this target for the same tag.
#
# No SBOMs or cosign signature are produced here unless you export
# WITHINGS_RELEASE_ATTEST=1 (needs syft + cosign, and signs with your own
# identity rather than the GitHub Actions one).
.PHONY: release-local
release-local: ## Cut a real release of the tag on HEAD from this machine (see comment above).
	@command -v goreleaser >/dev/null || { echo "goreleaser not found: brew install goreleaser"; exit 1; }
	@gh auth token >/dev/null || { echo "gh is not logged in: gh auth login"; exit 1; }
	@test -z "$$(git status --porcelain)" || { echo "working tree is dirty; commit or stash first"; exit 1; }
	@git describe --tags --exact-match HEAD >/dev/null 2>&1 || { echo "HEAD is not tagged: git tag -s vX.Y.Z -m vX.Y.Z"; exit 1; }
	GITHUB_TOKEN=$$(gh auth token) HOMEBREW_TAP_GITHUB_TOKEN=$$(gh auth token) goreleaser release --clean

.PHONY: clean
clean: ## Remove build artifacts.
	rm -f $(BINARY)
	rm -rf $(DIST)

.PHONY: help
help: ## List targets.
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'
