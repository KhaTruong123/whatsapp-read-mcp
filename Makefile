GO_TOOL = go tool -modfile=tools/go.mod

.PHONY: test lint check build test-install

test:
	go test -count=1 ./...

lint:
	$(GO_TOOL) golangci-lint run ./...

check: test lint
	sh scripts/check-no-secrets.sh
	sh scripts/check-no-personal-data.sh --self-test
	sh scripts/check-no-personal-data.sh
	bash scripts/test-install.sh

test-install:
	bash scripts/test-install.sh

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -o bin/wa-mcp ./cmd/wa-mcp
	sh scripts/sign-binary.sh bin/wa-mcp local.whatsapp-read-mcp.wa-mcp
	CGO_ENABLED=0 go build -trimpath -o bin/.wa-desktop-sync.new ./cmd/wa-desktop-sync
	sh scripts/sign-binary.sh bin/.wa-desktop-sync.new local.whatsapp-read-mcp.wa-desktop-sync
	sh scripts/replace-if-changed.sh bin/.wa-desktop-sync.new bin/wa-desktop-sync
