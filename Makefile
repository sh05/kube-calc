BINARY := kubectl-container_resource_aggregator
CMD := ./cmd/kubectl-container_resource_aggregator
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/sh05/kubectl-container-resource-aggregator/pkg/cmd.Version=$(VERSION)

.PHONY: build test vet lint install clean

build:
	mkdir -p bin
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) $(CMD)

test:
	go test -race -cover ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

install:
	go install -ldflags "$(LDFLAGS)" $(CMD)

clean:
	rm -rf bin
