BIN     := bin/websearch-mcp
PKGS    := ./...
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: all build test race vet fmt check install clean

all: check build

build:
	go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/websearch-mcp

test:
	go test $(PKGS)

race:
	go test -race $(PKGS)

vet:
	go vet $(PKGS)

fmt:
	gofmt -l -w .

check: fmt vet test

install: build
	install -Dm755 $(BIN) $(HOME)/.local/bin/websearch-mcp

clean:
	rm -rf bin
