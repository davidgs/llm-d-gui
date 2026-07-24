.PHONY: build backend frontend test test-go test-web vet lint check docker run

build: backend frontend

backend:
	go build -buildvcs=false -o bin/llm-d-gui ./cmd/server

frontend:
	cd web && npm ci && npm run build

test: test-go test-web

test-go:
	go test ./... -count=1

test-web:
	cd web && npm ci && npm test

vet:
	go vet ./...

lint: vet
	cd web && npm ci && npm run typecheck

# Full local CI parity (no Docker).
check: vet test-go
	cd web && npm ci && npm run typecheck && npm test && npm run build
	kubectl kustomize manifests/kustomize/base >/dev/null
	kubectl kustomize manifests/observability >/dev/null

docker:
	docker build -t ghcr.io/llm-d/llm-d-gui:latest .

run: backend
	APP_DISABLE_AUTH=true PRESETS_DIR=presets/v1 ./bin/llm-d-gui

dev-backend:
	APP_DISABLE_AUTH=true PRESETS_DIR=presets/v1 go run ./cmd/server

dev-frontend:
	cd web && npm run dev
