# The targets of Cloud Kit for a developer. CI runs `make ci`, so a green run
# here means a green run there.
# Needs: go, golangci-lint, shellcheck, and bash. pwsh is optional: with it,
# `make test` also tests install.ps1. The recipes use bash, not sh.

SHELL := /bin/bash
# The shell scripts that shellcheck reads. install.ps1 is PowerShell, so it is
# not in the list.
SCRIPTS := scripts/install.sh scripts/check-commit-subject.sh $(wildcard test/*.sh)

# `?=` lets the caller override each value. A tree with no git history gets
# the fallback values.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
# -s -w drops the symbol table, for a smaller file. The -X flags fill the
# variables that cmd/ck/main.go reads for `ck version`.
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

# buf runs through `go run` at a fixed version, so each machine and CI use the
# same buf and need no global install.
BUF := go run github.com/bufbuild/buf/cmd/buf@v1.76.0

.PHONY: help lint shellcheck golint test gotest scripttest pstest build tidy-check proto proto-check ci docs docs-serve

help:
	@echo "Targets: lint, test, build, ci"

lint: golint shellcheck ## Run all linters

golint: ## Run golangci-lint
	golangci-lint run ./...

shellcheck: ## Run Shellcheck on the scripts and their tests
	shellcheck -x $(SCRIPTS)

test: gotest scripttest pstest ## Run all tests; no cloud credentials needed

gotest: ## Run the Go tests with the race detector
	go test -race -cover ./...

scripttest: ## Run the tests of the scripts in scripts/
	@bash "$(CURDIR)/test/test_commit_subject.sh"
	@bash "$(CURDIR)/test/test_install.sh"

pstest: ## Test install.ps1 when pwsh is installed. CI runs it on Windows.
	@if command -v pwsh >/dev/null 2>&1; then pwsh -NoProfile -File "$(CURDIR)/test/test_install.ps1"; else echo "pwsh is not installed, so test/test_install.ps1 is skipped"; fi

# CGO_ENABLED=0 makes a static file, and lets one Linux job cross-build every
# target. -trimpath removes the paths of this machine from the file.
build: ## Build a static ck binary in bin/
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/ck ./cmd/ck

tidy-check: ## Fail when go mod tidy changes go.mod or go.sum
	go mod tidy
	git diff --exit-code -- go.mod go.sum

proto: ## Generate the Go code of the plugin protocol into internal/plugin/cloudv1
	$(BUF) generate internal/plugin/proto

proto-check: ## Fail when the protocol file does not lint, or the generated code is out of date
	$(BUF) lint internal/plugin/proto
	$(BUF) generate internal/plugin/proto
	git diff --exit-code -- internal/plugin/cloudv1

# docs is not here: it needs uv, and the Pages workflow builds the site.
ci: lint test build tidy-check proto-check ## Run every CI check

docs: ## Build the site of Cloud Kit into site/_site (needs uv)
	cd site && uv sync --frozen && uv run zensical build

docs-serve: ## Preview the site at http://localhost:8000/cloudkit-cli/ (needs uv)
	cd site && uv sync --frozen && uv run zensical serve
