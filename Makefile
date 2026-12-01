.PHONY: fmt test vet build server pki-helper

fmt:
	gofmt -w cmd internal

test:
	go test ./...

vet:
	go vet ./...

build:
	mkdir -p bin
	go build -trimpath -o bin/euryphos-server ./cmd/euryphos-server
	go build -trimpath -o bin/euryphos-pki ./cmd/euryphos-pki

server:
	go run ./cmd/euryphos-server

pki-helper:
	mkdir -p bin
	go build -trimpath -o bin/euryphos-pki ./cmd/euryphos-pki
