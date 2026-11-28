.PHONY: run test build
run:
	go run ./game-server/cmd/pepelny-predel
test:
	go test ./...
build:
	go build ./...
