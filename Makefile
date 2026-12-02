BINARY  := envforge
PKG     := github.com/FabioGentili99/envforge
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X $(PKG)/internal/version.Version=$(VERSION) \
	-X $(PKG)/internal/version.Commit=$(COMMIT) \
	-X $(PKG)/internal/version.Date=$(DATE)

.PHONY: help build build-all test test-rules dashboards ui release-snapshot cover lint fmt tidy clean

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-10s %s\n",$$1,$$2}'

build: ## Build envforge for the current platform into ./bin
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/envforge

build-all: ## Cross-compile for windows/amd64, linux/amd64, linux/arm64
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY)-windows-amd64.exe ./cmd/envforge
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY)-linux-amd64 ./cmd/envforge
	GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY)-linux-arm64 ./cmd/envforge

test: ## Run unit tests
	go test ./...

RULES := platform/prometheus/rules
PROM_IMAGE := prom/prometheus:v3.5.0

test-rules: ## Check and unit-test the platform's alert rules with promtool (needs Docker)
	docker run --rm -v "$(CURDIR)/$(RULES):/rules" -w /rules --entrypoint promtool $(PROM_IMAGE) check rules envforge.rules.yml
	docker run --rm -v "$(CURDIR)/$(RULES):/rules" -w /rules --entrypoint promtool $(PROM_IMAGE) test rules envforge.rules.test.yml

dashboards: ## Regenerate the Grafana dashboards from tools/grafana/dashboards.py (needs Python 3)
	python3 tools/grafana/dashboards.py

ui: ## Rebuild the web UI into internal/ui/dist (needs Node.js 20+; commit the result)
	cd web && npm ci && npm run build

GORELEASER_IMAGE := goreleaser/goreleaser:v2.20.3

release-snapshot: ## Build every release archive into dist/ without publishing (needs Docker)
	docker run --rm -v "$(CURDIR):/src" -w /src -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' $(GORELEASER_IMAGE) release --snapshot --clean

cover: ## Run tests with coverage report
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

lint: ## Run golangci-lint (CI uses v2.15.0; without a local install: docker run --rm -v "$(CURDIR):/src" -w /src golangci/golangci-lint:v2.15.0 golangci-lint run)
	golangci-lint run

fmt: ## Format code
	gofmt -s -w .

tidy: ## Tidy go.mod
	go mod tidy

clean: ## Remove build artifacts
	rm -rf bin dist coverage.out coverage.html
