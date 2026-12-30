SHELL := /bin/sh
.DEFAULT_GOAL := help
VERSION ?= 0.1.0
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

.PHONY: help build install test race cover lint vuln check examples release

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "%-10s %s\n", $$1, $$2}'

build: ## Build bin/asdlc-init
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/asdlc-init ./cmd/asdlc-init

install: ## Install asdlc-init into GOBIN
	CGO_ENABLED=0 go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/asdlc-init

test: ## Run all tests
	go test ./...

race: ## Run the concurrent parts with the race detector
	go test -race ./internal/tui ./internal/tower ./internal/syncer ./internal/model

cover: ## Run all tests with the coverage gates
	go test -coverprofile=coverage.out ./internal/...
	sh scripts/check_coverage.sh coverage.out

lint: ## Check format, vet and lint rules
	golangci-lint run

vuln: ## Look for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

check: lint cover race vuln build ## Everything CI runs

examples: ## Build the example WASM plugin
	cd examples/plugins/budget-guard && GOOS=wasip1 GOARCH=wasm go build -trimpath -ldflags "-s -w" -o plugin.wasm .

release: ## Build release binaries and checksums in dist/
	mkdir -p dist
	for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" \
			-o dist/asdlc-init_$${os}_$${arch}$$ext ./cmd/asdlc-init || exit 1; \
	done
	cd dist && sha256sum asdlc-init_* > checksums.txt
