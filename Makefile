BINARY_NAME := niflheimd
BUILD_DIR   := build

.PHONY: all build clean fmt vet test

all: build

build:
	@mkdir -p $(BUILD_DIR)
	go build ./...

clean:
	rm -rf $(BUILD_DIR)

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test -race ./...
