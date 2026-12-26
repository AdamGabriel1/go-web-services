# Makefile for api-forge
#
# Targets:
#   make build         — compile to ./bin/api-forge
#   make test          — go test ./...
#   make test-cover    — go test with coverage report
#   make test-race     — go test -race ./...
#   make lint          — golangci-lint run
#   make install       — go install ./...
#   make release       — goreleaser release (local snapshot by default)
#   make release-snapshot — goreleaser --snapshot --clean
#   make goldens       — regenerate golden files
#   make clean         — remove build artifacts

GO ?= go
GOFLAGS := -trimpath
LDFLAGS := -s -w
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PKG := github.com/AdamGabriel1/go-web-services/api-forge/internal/engine

BIN_DIR := bin
BIN := $(BIN_DIR)/api-forge

.PHONY: all build test test-cover test-race lint install release release-snapshot goldens clean

all: build

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS) -X $(PKG).Version=$(VERSION)" -o $(BIN) .

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

test-cover:
	$(GO) test -race -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1
	$(GO) tool cover -html=coverage.out -o coverage.html || true

goldens:
	$(GO) test -run 'TestGolden' ./internal/engine/ -args -update

lint:
	@command -v golangci-lint >/dev/null || { echo "Install golangci-lint: https://golangci-lint.run/install/"; exit 1; }
	golangci-lint run

install:
	$(GO) install -ldflags "-X $(PKG).Version=$(VERSION)" .

release:
	@command -v goreleaser >/dev/null || { echo "Install goreleaser: https://goreleaser.com/install/"; exit 1; }
	goreleaser release --clean

release-snapshot:
	@command -v goreleaser >/dev/null || { echo "Install goreleaser: https://goreleaser.com/install/"; exit 1; }
	goreleaser release --snapshot --clean

clean:
	rm -rf $(BIN_DIR) coverage.out coverage.html
