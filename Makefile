GO            ?= go
GOLANGCI_LINT ?= golangci-lint
GORELEASER    ?= goreleaser
MODULES       := . sources

.PHONY: fmt lint vet build test check snapshot

fmt:
	for module in $(MODULES); do (cd $$module && $(GOLANGCI_LINT) fmt) || exit 1; done

lint:
	for module in $(MODULES); do (cd $$module && $(GOLANGCI_LINT) run) || exit 1; done

vet:
	for module in $(MODULES); do (cd $$module && $(GO) vet ./...) || exit 1; done

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o hirerelay ./cmd/hirerelay

test:
	for module in $(MODULES); do (cd $$module && $(GO) test -race ./...) || exit 1; done

check: lint vet build test

snapshot:
	$(GORELEASER) release --snapshot --clean
