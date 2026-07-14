.PHONY: build backend frontend test docker run

build: backend frontend

backend:
	go build -buildvcs=false -o bin/llm-d-gui ./cmd/server

frontend:
	cd web && npm install && npm run build

test:
	go test ./...

docker:
	docker build -t ghcr.io/llm-d/llm-d-gui:latest .

run: backend
	APP_DISABLE_AUTH=true PRESETS_DIR=presets/v1 ./bin/llm-d-gui

dev-backend:
	APP_DISABLE_AUTH=true PRESETS_DIR=presets/v1 go run ./cmd/server

dev-frontend:
	cd web && npm run dev
