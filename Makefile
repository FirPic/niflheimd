BINARY_NAME := niflheimd
BUILD_DIR   := build

.PHONY: all build clean fmt vet lint test cover

all: build

build:
	@mkdir -p $(BUILD_DIR)
	go build -o $(BUILD_DIR)/ ./cmd/...

clean:
	rm -rf $(BUILD_DIR)

fmt:
	gofmt -l -w .

vet:
	go vet ./...

# Same staticcheck version as .github/workflows/ci.yml.
lint:
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

test:
	go test -race ./...

cover:
	@mkdir -p $(BUILD_DIR)
	go test -race -coverprofile=$(BUILD_DIR)/cover.out ./...
	go tool cover -func=$(BUILD_DIR)/cover.out | tail -1
