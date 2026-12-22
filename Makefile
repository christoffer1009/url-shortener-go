.PHONY: build-web build run test bench vet docker-up docker-down

build-web:
	cd web && npm ci && npm run typecheck && npm run build

build: build-web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/url-shortener ./cmd/server

run:
	STORAGE_DRIVER=memory CACHE_DRIVER=memory SEED_DEMO=true go run ./cmd/server

test:
	go test -race -count=1 -v ./...

bench:
	go test -run='^$$' -bench=. -benchmem -benchtime=2s ./internal/domain ./internal/httpapi

vet:
	go vet ./...

docker-up:
	docker compose up --build

docker-down:
	docker compose down -v
