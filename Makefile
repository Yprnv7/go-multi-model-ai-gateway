.PHONY: build test bench lint clean up

build:
	go build -o bin/gateway cmd/server/main.go

up: build
	./bin/gateway

test:
	go test -v -race -coverprofile=coverage.txt -covermode=atomic ./...

bench:
	go run cmd/bench/main.go

lint:
	go vet ./...

clean:
	rm -rf bin/ coverage.txt coverage.html
