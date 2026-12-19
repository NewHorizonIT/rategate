.PHONY: build test lint generate

BIN := bin/rategate

build:
	go build -o $(BIN) ./cmd/rategate

test:
	go test ./...

lint:
	go vet ./...

generate:
	sqlc generate
