PORT ?= 8080
BINARY := bin/forecast-api

.PHONY: build run test race fmt lint verify bench clean

build:
	go build -o $(BINARY) ./cmd/forecast-api

run:
	go run ./cmd/forecast-api --demo --addr "127.0.0.1:$(PORT)"

test:
	go test -cover ./...

race:
	go test -race ./...

fmt:
	golangci-lint fmt

lint:
	golangci-lint fmt --diff
	golangci-lint run
	go vet ./...
	go fix -diff ./...

verify: lint test race build

bench:
	go test -run '^$$' -bench . -benchmem ./...

clean:
	rm -f $(BINARY)
