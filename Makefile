# goisam-gui: make help tells what there is.

GO  ?= go
BIN := goisam-gui
OS  := $(shell $(GO) env GOOS)
EXE := $(shell $(GO) env GOEXE)

# On Linux, Wails uses cgo and the development packages of GTK 4 and WebKitGTK 6. If they
# are not installed, it can do without them, with a backend that it calls experimental.
# Choose with make CGO=1 or make CGO=0.
TAGS := production
ifeq ($(OS),linux)
CGO ?= $(shell pkg-config --exists gtk4 webkitgtk-6.0 2>/dev/null && echo 1 || echo 0)
ifeq ($(CGO),0)
TAGS := production,purego
endif
export CGO_ENABLED := $(CGO)
endif
ifeq ($(OS),windows)
WINDOW := -H windowsgui
endif
FLAGS := -trimpath -tags $(TAGS) -ldflags "-s -w $(WINDOW)"

.DEFAULT_GOAL := build
.PHONY: help build run install desktop test cover fmt fmt-check vet tidy-check check icon guide

help: ## Show this help
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "  %-12s %s\n", $$1, $$2 }' $(firstword $(MAKEFILE_LIST))

build: ## Build the program in this folder (default)
	$(GO) build $(FLAGS) -o $(BIN)$(EXE) .

run: ## Run it: make run ARGS="-lang ca shop.db"
	@$(GO) run $(FLAGS) . $(ARGS)

install: ## Install it with go install
	$(GO) install $(FLAGS) .

# Not with go install: its folder can be that of a version of Go, and go away with it.
desktop: build ## Install it in ~/.local/bin and in the menu of the desktop (Linux)
	install -Dm755 $(BIN) $(HOME)/.local/bin/$(BIN)
	install -Dm644 icon.png $(HOME)/.local/share/icons/hicolor/256x256/apps/goisam-gui.png
	touch $(HOME)/.local/share/icons/hicolor # or GNOME does not see the new icon until the next session
	mkdir -p $(HOME)/.local/share/applications
	sed 's|@BIN@|$(HOME)/.local/bin/$(BIN)|' goisam-gui.desktop > $(HOME)/.local/share/applications/io.github.jncss.goisam_gui.desktop

test: ## Run the tests with the race detector
	CGO_ENABLED=1 $(GO) test -race ./internal/...

cover: ## Show how much of each function the tests cover
	$(GO) test -coverprofile=coverage.out ./internal/...
	$(GO) tool cover -func=coverage.out

fmt: ## Format the code
	gofmt -w .

fmt-check: ## Fail if something is not formatted
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "Run make fmt on:"; echo "$$files"; exit 1; fi

vet: ## Look for mistakes in the code
	$(GO) vet -tags $(TAGS) ./...

tidy-check: ## Fail if go.mod or go.sum need go mod tidy
	$(GO) mod tidy -diff

check: fmt-check tidy-check vet test build ## All the checks, before a push

# Without the page about the format of the file, which is of no use to write programs.
guide: ## Copy the guide of goisam for the assistant, after changing its version
	install -m644 $(filter-out %/11-file-format.md,$(wildcard $(shell $(GO) list -m -f '{{.Dir}}' github.com/jncss/goisam)/docs/en/[0-9]*.md)) internal/manager/guide

icon: ## Make icon.png from icon.svg
	rsvg-convert -w 256 icon.svg -o icon.png
