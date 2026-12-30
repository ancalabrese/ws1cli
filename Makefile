BINARY       := ws1
BIN_DIR      := bin
MANIFEST     := specs/manifest.json
SPEC_VERSION := 2607
UEM_SPEC_URL := https://raw.githubusercontent.com/euc-dev/ws1-uem-apis/main/docs/versions/$(SPEC_VERSION)

.PHONY: all build test vet gen fetch-specs install clean

all: build

fetch-specs:
	mkdir -p specs/uem
	@for f in mamv1 mamv2 mcmv1 mdmv1 mdmv2 mdmv3 mdmv4 memv1 systemv1 systemv2 systemv3; do \
		echo "Fetching $(SPEC_VERSION)/$$f.json..."; \
		curl -fsSL "$(UEM_SPEC_URL)/$$f.json" -o "specs/uem/$$f.json" || true; \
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
