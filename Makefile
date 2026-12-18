BIN := bin/alertmatter.bin
BUILDSTR := $(shell git describe --tags --always) ($(shell git rev-parse --short HEAD) $(shell date -u +%Y-%m-%dT%H:%M:%SZ))

.PHONY: build
build:
	CGO_ENABLED=0 go build -trimpath -o $(BIN) -ldflags="-s -w -X 'main.buildString=$(BUILDSTR)'" .

.PHONY: test
test:
	go vet ./...
	go test -race ./...

.PHONY: lint
lint:
	golangci-lint run

.PHONY: clean
clean:
	rm -rf bin dist
