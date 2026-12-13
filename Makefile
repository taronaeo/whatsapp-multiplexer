.PHONY: build web server test dev run clean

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

# Frontend hot reload on :5173, proxied to the Go server on :8080 (run `make run` in another terminal).
dev:
	cd web && npm run dev

clean:
	rm -rf bin web/dist/assets web/dist/index.html
