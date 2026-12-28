GO            ?= go
GOLANGCI_LINT ?= golangci-lint
MODULES       := . sources
MCPB_TARGETS  := darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
VERSION_FLAG   = -X github.com/hirerelay/hirerelay/internal/version.Version=$(VERSION)

.PHONY: fmt lint vet build test check mcpb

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

mcpb:
	@test -n "$(VERSION)" || { echo "usage: make mcpb VERSION=0.1.0" >&2; exit 1; }
	rm -rf dist
	for target in $(MCPB_TARGETS); do \
		goos=$${target%/*}; goarch=$${target#*/}; binary=hirerelay; \
		if [ $$goos = windows ]; then binary=hirerelay.exe; fi; \
		CGO_ENABLED=0 GOOS=$$goos GOARCH=$$goarch $(GO) build -trimpath -ldflags "-s -w $(VERSION_FLAG)" \
			-o dist/bin/$$goos-$$goarch/$$binary ./cmd/hirerelay || exit 1; \
	done
	$(GO) run ./build/mcpb -version $(VERSION)
