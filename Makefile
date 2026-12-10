.PHONY: build web test

build: web
	go build -o bux ./cmd/bux

web:
	cd web && npm ci && npm run build

test:
	go test ./...
