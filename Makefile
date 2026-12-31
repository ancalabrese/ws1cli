BINARY       := ws1
BIN_DIR      := bin
MANIFEST     := specs/manifest.json
SPEC_VERSION ?= $(shell jq -r '.release' $(MANIFEST))
UEM_SPEC_URL := https://raw.githubusercontent.com/euc-dev/ws1-uem-apis/main/docs/versions/$(SPEC_VERSION)

.PHONY: all build run test vet gen fetch-specs install clean

all: build

run:
	go run ./cmd/ws1/main.go

fetch-specs:
	mkdir -p specs/uem
	@set -e; for f in $$(jq -r '.specs[].file' $(MANIFEST)); do \
		base=$$(basename "$$f"); \
		echo "Fetching $(SPEC_VERSION)/$$base..."; \
		curl -fsSL "$(UEM_SPEC_URL)/$$base" -o "specs/$$f"; \
	done

gen:
	go run ./cmd/gen_cli --manifest $(MANIFEST) --out internal/cli/gen

build:
	mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/$(BINARY) ./cmd/ws1

test:
	go test -race ./...

vet:
	go vet ./...

install:
	go install ./cmd/ws1

clean:
	rm -rf $(BIN_DIR)
