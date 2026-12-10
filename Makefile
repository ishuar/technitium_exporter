# technitium_exporter build targets. Run `make help` for a list.

BINARY   := technitium_exporter

VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REVISION ?= $(shell git rev-parse --verify --quiet HEAD 2>/dev/null || echo unknown)
BRANCH   ?= $(shell git symbolic-ref --quiet --short HEAD 2>/dev/null || echo unknown)
DATE     ?= $(shell date -u +%Y%m%d-%H:%M:%S)

VERSION_PKG := github.com/prometheus/common/version
LDFLAGS := -s -w \
	-X '$(VERSION_PKG).Version=$(VERSION)' \
	-X '$(VERSION_PKG).Revision=$(REVISION)' \
	-X '$(VERSION_PKG).Branch=$(BRANCH)' \
	-X '$(VERSION_PKG).BuildUser=make' \
	-X '$(VERSION_PKG).BuildDate=$(DATE)'

.DEFAULT_GOAL := all

# Targets run one after the other, also under `make -j`: cover-check reads the
# coverage.out that test writes.
.NOTPARALLEL:

.PHONY: all
all: check

# The gate. A change is done when this exits 0. The git hook (lefthook.yml),
# the Claude Code stop hook (.claude/settings.json) and CI run these targets.
.PHONY: check
check: tidy-check fmt-check lint test cover-check guards agents-check build smoke ## The gate: run every check and build the binary

.PHONY: build
build: ## Build the binary into ./technitium_exporter
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

.PHONY: smoke
smoke: build ## Check that the built binary starts
	./$(BINARY) --version

.PHONY: tidy-check
tidy-check: ## Fail if go.mod or go.sum is not tidy
	go mod tidy -diff

.PHONY: test
test: ## Run the tests with the race detector and write coverage.out
	go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile=coverage.out ./...

.PHONY: cover
cover: test ## Run the tests and print the coverage per function
	go tool cover -func=coverage.out

.PHONY: cover-check
cover-check: ## Fail if a package is below its coverage floor; needs coverage.out from `make test`
	./scripts/check-coverage.sh coverage.out

.PHONY: guards
guards: ## Fail if a guard test of scripts/guard-tests.txt is missing, skipped or failing
	./scripts/check-guards.sh scripts/guard-tests.txt

.PHONY: agents-check
agents-check: ## Fail if AGENTS.md is longer than 100 lines
	@lines=$$(wc -l < AGENTS.md | tr -d ' '); \
	if [ "$$lines" -gt 100 ]; then \
		echo "AGENTS.md has $$lines lines; the limit is 100. Move detail to docs/design.md."; exit 1; \
	fi

.PHONY: golden
golden: ## Rewrite the golden files of the collector tests; review the diff
	go test ./internal/collector -update -count=1

.PHONY: lint
lint: ## Run golangci-lint
	golangci-lint run

.PHONY: fmt
fmt: ## Format the code
	golangci-lint fmt

.PHONY: fmt-check
fmt-check: ## Fail if the code is not formatted
	golangci-lint fmt --diff

.PHONY: vuln
vuln: ## Check dependencies for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

.PHONY: clean
clean: ## Remove build output
	rm -f $(BINARY) coverage.out
	rm -rf dist

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-13s %s\n", $$1, $$2}'
