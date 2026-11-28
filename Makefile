#!/usr/bin/make

.PHONY: all test build build-static build-generator-static docker-image save-image push-image docker-test docker-build-static docker-build-generator-static goreleaser-build-static release acceptance-tests

RELEASE_VERSION ?= latest

# GitHub-hosted runners only ship the Compose v2 plugin ("docker compose"),
# while older local setups may only have the legacy "docker-compose" binary.
DOCKER_COMPOSE ?= $(shell docker compose version >/dev/null 2>&1 && echo "docker compose" || echo "docker-compose")

# Modules are no longer vendored, so every container build would otherwise
# re-download them. Persisting the caches keeps builds fast and resilient to
# transient module-proxy failures.
GO_MOD_CACHE ?= redis-dump-go-gomodcache
GO_BUILD_CACHE ?= redis-dump-go-gocache
DOCKER_CACHES = -v $(GO_MOD_CACHE):/go/pkg/mod -v $(GO_BUILD_CACHE):/root/.cache/go-build

all: test build

test:
	go test -race ./...
	go vet ./...

build:
	go build -o bin/redis-dump-go

build-static:
	git config --global --add safe.directory $$PWD
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/redis-dump-go

build-generator-static:
	git config --global --add safe.directory $$PWD
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/generator ./utils/generator/main.go

docker-image: build-static
	mkdir -p .docker-context/linux/amd64
	cp bin/redis-dump-go .docker-context/linux/amd64/
	docker build --platform linux/amd64 --build-arg TARGETPLATFORM=linux/amd64 \
		-f Dockerfile -t redis-dump-go:${RELEASE_VERSION} .docker-context
	rm -rf .docker-context

save-image:
	docker save --output redis-dump-go-image.tar redis-dump-go:${RELEASE_VERSION}

push-image:
	docker tag redis-dump-go:latest ghcr.io/daixijun/redis-dump-go:${RELEASE_VERSION}
	docker push ghcr.io/daixijun/redis-dump-go:${RELEASE_VERSION}

docker-test:
	docker run -t $(DOCKER_CACHES) -v $$PWD:/go/src/github.com/daixijun/redis-dump-go -w /go/src/github.com/daixijun/redis-dump-go golang:1.27.4 make test

docker-build-static:
	docker run -t $(DOCKER_CACHES) -v $$PWD:/go/src/github.com/daixijun/redis-dump-go -w /go/src/github.com/daixijun/redis-dump-go golang:1.27.4 make build-static

docker-build-generator-static:
	docker run -t $(DOCKER_CACHES) -v $$PWD:/go/src/github.com/daixijun/redis-dump-go -w /go/src/github.com/daixijun/redis-dump-go golang:1.27.4 make build-generator-static

goreleaser-build-static:
	docker run -t -e GOOS=linux -e GOARCH=amd64 $(DOCKER_CACHES) -v $$PWD:/go/src/github.com/daixijun/redis-dump-go -w /go/src/github.com/daixijun/redis-dump-go goreleaser/goreleaser:v2.20.3 build --single-target --clean --snapshot
	cp dist/redis-dump-go_linux_amd64_v1/redis-dump-go bin/

release:
	docker run -e GITHUB_TOKEN -t $(DOCKER_CACHES) -v /var/run/docker.sock:/var/run/docker.sock -v $$PWD:/go/src/github.com/daixijun/redis-dump-go -w /go/src/github.com/daixijun/redis-dump-go goreleaser/goreleaser:v2.20.3 release --clean

acceptance-tests: docker-build-static docker-build-generator-static
	$(DOCKER_COMPOSE) run tests
