.PHONY: run test build
run:
	go run ./cmd/pepelny-predel
test:
	go test ./...
build:
	go build ./...
