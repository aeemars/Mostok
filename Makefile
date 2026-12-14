.PHONY: tidy fmt vet test build run

tidy:
	go mod tidy

fmt:
	gofmt -l .

vet:
	go vet ./...

test:
	go test -v ./...

build:
	CGO_ENABLED=0 go build -o bin/stock-sentinel ./cmd/server

run:
	go run ./cmd/server
