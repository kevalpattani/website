SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

SITEGEN := .tools/bin/sitegen
SNOOPY  := .tools/bin/snoopy
ADDR    ?= 127.0.0.1:8080
OUTPUT  ?= dist

.PHONY: help setup sitegen new dev publish build build-preview build-dev test validate clean

help:
	@echo "Keval Pattani website (kvlp.in) — Snoopy build & publishing workflow"
	@echo ""
	@echo "  make setup                  Install pinned Snoopy, KaTeX npm deps, and build sitegen"
	@echo "  make new TITLE=\"...\"        Scaffold a new draft under drafts/<slug>/"
	@echo "  make dev                    Start local live-reloading preview server ($(ADDR))"
	@echo "  make publish SLUG=...       Move a draft into articles/ and validate it"
	@echo "  make build                  Clean production build for https://kvlp.in + validate"
	@echo "  make build-preview          GitHub Pages preview build (noindex) + validate"
	@echo "  make build-dev              Local build including drafts and development examples"
	@echo "  make test                   Run all Go tests with race detector"
	@echo "  make validate               Validate $(OUTPUT)/ as a strict public build"
	@echo "  make clean                  Remove dist/ and .build/"

setup:
	./scripts/install-snoopy.sh
	npm ci || npm install
	mkdir -p .tools/bin
	go build -o $(SITEGEN) ./cmd/sitegen

sitegen:
	@mkdir -p .tools/bin
	@go build -o $(SITEGEN) ./cmd/sitegen

new: sitegen
	@if [[ -z "$(TITLE)" ]]; then \
		echo 'Usage: make new TITLE="Your Article Title"' >&2; \
		exit 1; \
	fi
	$(SITEGEN) new -root . -title "$(TITLE)"

dev: sitegen
	@test -x $(SNOOPY) || ./scripts/install-snoopy.sh
	$(SITEGEN) dev -root . -addr "$(ADDR)" -snoopy $(SNOOPY) $(if $(NO_EXAMPLES),-no-examples,)

publish: sitegen
	@if [[ -z "$(SLUG)" ]]; then \
		echo 'Usage: make publish SLUG=your-article-slug' >&2; \
		exit 1; \
	fi
	$(SITEGEN) publish -root . -slug "$(SLUG)"

build: sitegen
	@test -x $(SNOOPY) || ./scripts/install-snoopy.sh
	$(SITEGEN) build -root . -output $(OUTPUT) -base-url https://kvlp.in -snoopy $(SNOOPY) -validate=true

build-preview: sitegen
	@test -x $(SNOOPY) || ./scripts/install-snoopy.sh
	$(SITEGEN) build -root . -output $(OUTPUT) -base-url https://kevalpattani.github.io/website -preview -snoopy $(SNOOPY) -validate=true

build-dev: sitegen
	@test -x $(SNOOPY) || ./scripts/install-snoopy.sh
	$(SITEGEN) build -root . -output $(OUTPUT) -include-drafts -include-examples -snoopy $(SNOOPY) -validate=false

test:
	go test -race ./...

validate: sitegen
	$(SITEGEN) validate -root . -output $(OUTPUT) -strict-public=true -preview=false

clean:
	rm -rf dist .build
