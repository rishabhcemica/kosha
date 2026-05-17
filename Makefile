.PHONY: build run test up down logs fmt

build:
	go build -o bin/kosha ./cmd/kosha

run:
	go run ./cmd/kosha

test:
	go test ./...

up:
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f kosha

fmt:
	gofmt -s -w .
