projectname := boardgame-hub
PKG := github.com/nerdneilsfield/boardgame-hub
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X $(PKG)/internal/buildinfo.Version=$(VERSION) -X $(PKG)/internal/buildinfo.Commit=$(COMMIT) -X $(PKG)/internal/buildinfo.Date=$(DATE)
GO_FORMAT_PATHS := ./cmd ./internal ./main.go

.DEFAULT_GOAL := help
.PHONY: help build build-web build-all install run test clean cover fmt fmt-check vet lint check release-check release-test hooks

help: ## list makefile targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

build: ## build golang binary (frontend must already be synced into internal/web/dist)
	CGO_ENABLED=0 go build -ldflags '$(LDFLAGS)' -o $(projectname) .

build-web: ## build the web frontend and sync it into internal/web/dist (keeps placeholder.txt)
	npm --prefix web run build
	rsync -a --delete --exclude 'placeholder.txt' web/dist/ internal/web/dist/

build-all: build-web ## build frontend then the single-binary server
	$(MAKE) build

install: ## install the app
	go install -ldflags '$(LDFLAGS)' .

run: ## run the app
	go run -ldflags '$(LDFLAGS)' .

test: ## display test coverage
	CGO_ENABLED=0 go test --cover -parallel=1 -v -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | sort -rnk3

clean: ## clean up environment
	rm -rf coverage.out dist/ $(projectname) $(projectname).exe

cover: ## display test coverage
	go test -v -race ./... -coverprofile=coverage.out
	go tool cover -func=coverage.out

fmt: ## format go files
	go tool gofumpt -l -w $(GO_FORMAT_PATHS)
	go tool goimports -w -local $(PKG) $(GO_FORMAT_PATHS)
	gofmt -w $(GO_FORMAT_PATHS)

fmt-check: ## check go formatting
	@test -z "$$(go tool gofumpt -l $(GO_FORMAT_PATHS))" || { echo "gofumpt: files need formatting"; exit 1; }
	@test -z "$$(go tool goimports -l -local $(PKG) $(GO_FORMAT_PATHS))" || { echo "goimports: files need formatting"; exit 1; }
	@test -z "$$(gofmt -l $(GO_FORMAT_PATHS))" || { echo "gofmt: files need formatting"; exit 1; }

hooks: ## install git hooks
	go tool lefthook install

vet: ## run go vet
	go vet ./...

lint: ## run golangci-lint
	golangci-lint run -c .golangci.yml

check: ## install frontend dependencies, build the server and run CI checks
	npm --prefix web ci
	$(MAKE) build-all
	$(MAKE) fmt-check lint vet test release-check

release-check: ## validate goreleaser config
	goreleaser check

release-test: ## build a snapshot release without Docker
	goreleaser release --snapshot --clean --skip=docker
