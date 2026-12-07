GO_TOOL = go tool -modfile=tools/go.mod

.PHONY: test lint check build

test:
	go test -count=1 ./...

lint:
	$(GO_TOOL) golangci-lint run ./...

check: test lint
	sh scripts/check-no-secrets.sh

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -o bin/wa-mcp ./cmd/wa-mcp
