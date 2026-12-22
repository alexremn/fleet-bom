# Every target runs in Docker; the host needs make, git and docker only.
PKG ?= ./...
DIR ?= .
ARGS ?=
GO_IMAGE ?= golang:1.26
LINT_IMAGE ?= golangci/golangci-lint:v2.16.0
GOVULNCHECK ?= golang.org/x/vuln/cmd/govulncheck@v1.11.0

BINARY := fleet-bom
MAIN := ./cmd/fleet-bom
BIN_DIR := bin
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

DOCKER_RUN := docker run --rm -v "$(CURDIR)":/src -w /src \
	-v fleet-bom-gomod:/go/pkg/mod -v fleet-bom-gocache:/root/.cache \
	-e GOFLAGS=-buildvcs=false

.PHONY: build test vet lint fmt-check tidy spdx vuln run ci

build:
	$(DOCKER_RUN) -e CGO_ENABLED=0 $(GO_IMAGE) \
		go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/$(BINARY) $(MAIN)

test:
	$(DOCKER_RUN) $(GO_IMAGE) go test -race -timeout 20m $(PKG)

vet:
	$(DOCKER_RUN) $(GO_IMAGE) go vet $(PKG)

lint:
	$(DOCKER_RUN) $(LINT_IMAGE) golangci-lint run --allow-parallel-runners $(PKG)

fmt-check:
	$(DOCKER_RUN) $(GO_IMAGE) sh -c 'out=$$(gofmt -l $(DIR)) || exit 1; \
		if [ -n "$$out" ]; then echo "not formatted:"; echo "$$out"; exit 1; fi'

tidy:
	$(DOCKER_RUN) $(GO_IMAGE) go mod tidy

spdx:
	$(DOCKER_RUN) $(GO_IMAGE) sh scripts/check_spdx.sh

vuln:
	$(DOCKER_RUN) $(GO_IMAGE) go run $(GOVULNCHECK) $(PKG)

run:
	$(DOCKER_RUN) $(GO_IMAGE) go run $(MAIN) $(ARGS)

ci: fmt-check vet lint test spdx
