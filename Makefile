BINARIES := kube-calc kubectl-calc
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/sh05/kube-calc/internal/cli.Version=$(VERSION)

.PHONY: build test vet lint install clean

build:
	mkdir -p bin
	@for bin in $(BINARIES); do \
		go build -ldflags "$(LDFLAGS)" -o bin/$$bin ./cmd/$$bin || exit 1; \
	done

test:
	go test -race -cover ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

install:
	@for bin in $(BINARIES); do \
		go install -ldflags "$(LDFLAGS)" ./cmd/$$bin || exit 1; \
	done

clean:
	rm -rf bin
