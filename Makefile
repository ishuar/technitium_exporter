# technitium_exporter build targets. Run `make help` for a list.

BINARY   := technitium_exporter
PKG      := github.com/ishuar/technitium_exporter
IMAGE    ?= technitium_exporter:dev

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

.PHONY: all
all: fmt-check lint test build ## Run every check and build the binary

.PHONY: build
build: ## Build the binary into ./technitium_exporter
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

.PHONY: test
test: ## Run the tests with the race detector
	go test -race -count=1 ./...

.PHONY: cover
cover: ## Run the tests and print the coverage per function
	go test -count=1 -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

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

.PHONY: docker
docker: ## Build the container image
	docker build \
		--build-arg VERSION=$(VERSION) \
		--build-arg REVISION=$(REVISION) \
		--build-arg BRANCH=$(BRANCH) \
		-t $(IMAGE) .

.PHONY: clean
clean: ## Remove build output
	rm -f $(BINARY) coverage.out
	rm -rf dist

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-10s %s\n", $$1, $$2}'
