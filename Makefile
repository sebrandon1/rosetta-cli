GO ?= go
APP_NAME := rosetta
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COVERAGE_FILE := coverage.out
COVERAGE_THRESHOLD ?= 80

# rosetta is a private module.
export GOPRIVATE ?= github.com/sebrandon1/rosetta

.PHONY: help build install fmt vet lint test tidy-check coverage check-coverage demo

help: ## Show the targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

build: ## Build ./rosetta
	$(GO) build -ldflags "-X main.version=$(VERSION)" -o $(APP_NAME) .

install: build ## Install rosetta into $GOPATH/bin
	$(GO) install -ldflags "-X main.version=$(VERSION)" .

fmt: ## Format the code
	gofmt -w .

vet: ## Run go vet
	$(GO) vet ./...

lint: ## Run golangci-lint
	golangci-lint run ./...

test: ## Run the unit tests (CI runs this)
	$(GO) test ./... -race

tidy-check: ## Fail if go.mod or go.sum is not tidy
	$(GO) mod tidy -diff

coverage: ## Print total coverage
	$(GO) test ./... -coverprofile=$(COVERAGE_FILE) -covermode=atomic
	$(GO) tool cover -func=$(COVERAGE_FILE) | tail -1

check-coverage: coverage ## Fail below COVERAGE_THRESHOLD
	@total=$$($(GO) tool cover -func=$(COVERAGE_FILE) | tail -1 | awk '{print $$3}' | tr -d '%'); \
	echo "total coverage: $$total%"; \
	awk -v total="$$total" -v min="$(COVERAGE_THRESHOLD)" 'BEGIN { if (total+0 < min+0) { printf "coverage %.1f%% below threshold %d%%\n", total, min; exit 1 } }'

demo: build ## Run the offline demo: Tier-0, then the whole catalog
	./$(APP_NAME) demo
	./$(APP_NAME) demo --all
