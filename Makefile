BINARY  := app-cleaner
PKG     := ./cmd/app-cleaner
BIN_DIR := bin
DIST    := dist

# Version comes from the latest git tag (or commit) when there is one.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
GOFLAGS := -trimpath

# Release targets as os/arch or os/arm/<GOARM>. Linux only: the tool reads
# dpkg, snap, flatpak, systemd and /proc. Override on the command line, e.g.
#   make release PLATFORMS="linux/amd64 linux/arm64"
PLATFORMS ?= linux/amd64 linux/arm64 linux/arm/7 linux/386 linux/riscv64 linux/ppc64le

.PHONY: all build run test cover vet fmt fmt-check check install release clean help

all: check build ## Format check, vet, test, then build

build: ## Build for this machine into bin/
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/$(BINARY) $(PKG)

run: build ## Build and run; pass flags with ARGS="--all --verbose"
	$(BIN_DIR)/$(BINARY) $(ARGS)

test: ## Run unit tests
	go test ./...

cover: ## Run unit tests with per-package coverage; writes coverage.out
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

vet: ## Run go vet
	go vet ./...

fmt: ## Format all Go files
	gofmt -w .

fmt-check: ## Fail if any Go file needs formatting
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "needs gofmt:"; echo "$$out"; exit 1; fi

check: fmt-check vet test ## Everything CI should run

install: ## Install into $GOBIN (default ~/go/bin)
	CGO_ENABLED=0 go install $(GOFLAGS) -ldflags '$(LDFLAGS)' $(PKG)

release: clean-dist ## Cross-compile static binaries for PLATFORMS into dist/, with SHA256SUMS
	@mkdir -p $(DIST)
	@set -e; for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d/ -f1); \
		arch=$$(echo $$platform | cut -d/ -f2); \
		arm=$$(echo $$platform | cut -d/ -f3); \
		name=$(BINARY)-$(VERSION)-$$os-$$arch$${arm:+v$$arm}; \
		echo "building $$name"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$arm \
			go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(DIST)/$$name $(PKG); \
	done
	@cd $(DIST) && sha256sum $(BINARY)-* > SHA256SUMS
	@echo "binaries and SHA256SUMS in $(DIST)/"

clean-dist:
	rm -rf $(DIST)

clean: clean-dist ## Remove build output
	rm -rf $(BIN_DIR) coverage.out

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'
