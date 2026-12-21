.PHONY: build web server test dev run clean

CONFIG ?= config.json
DEV_PORT ?= 8080
API_PORT ?= 8081

build: web server

web:
	cd web && npm ci && npm run build

server:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/whatsapp-multiplexer ./cmd/server

# Cross-compile for a GCP e2-micro (x86_64). Use GOARCH=arm64 for t2a instances.
server-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/whatsapp-multiplexer-linux-amd64 ./cmd/server

test:
	go test ./...

run: build
	./bin/whatsapp-multiplexer -config config.json

# Go server and frontend hot reload in one command: open http://localhost:8080.
# Vite serves the page there and proxies to the Go server on :8081, so sign-in
# (server.public_url) works unchanged. Stop `make run` first; Ctrl-C stops both.
dev:
	@test -d web/node_modules || (cd web && npm ci)
	@trap 'kill 0' INT TERM EXIT; \
	WAM_LISTEN=127.0.0.1:$(API_PORT) go run ./cmd/server -config $(CONFIG) & \
	cd web && WAM_BACKEND=http://127.0.0.1:$(API_PORT) npm run dev -- --port $(DEV_PORT) --strictPort

clean:
	rm -rf bin web/dist/assets web/dist/index.html
