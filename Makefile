GO            ?= go
GOLANGCI_LINT ?= golangci-lint
PKGS          := ./...

.PHONY: fmt lint vet build test check

fmt:
	$(GOLANGCI_LINT) fmt

lint:
	$(GOLANGCI_LINT) run

vet:
	$(GO) vet $(PKGS)

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o hirerelay ./cmd/hirerelay

test:
	$(GO) test -race $(PKGS)

check: lint vet build test
