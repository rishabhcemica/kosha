.PHONY: build run test up down logs fmt verify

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

verify:
	@test -z "$$(gofmt -s -l .)" || (echo "gofmt issues:" && gofmt -s -l . && exit 1)
	go vet ./...
	go test ./... -timeout 240s
	docker build -t kosha:dev .
