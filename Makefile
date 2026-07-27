.PHONY: build backend frontend test test-go test-web vet lint check docker run docs docs-web docs-go docs-go-serve docs-http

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
	kubectl kustomize manifests/kustomize/overlays/lab-local-image >/dev/null
	kubectl kustomize manifests/kustomize/overlays/observability-wired >/dev/null
	kubectl kustomize manifests/kustomize/overlays/ingress >/dev/null
	kubectl kustomize manifests/observability >/dev/null

docker:
	docker build -t ghcr.io/davidgs/llm-d-gui:latest .

run: backend
	APP_DISABLE_AUTH=true PRESETS_DIR=presets/v1 ./bin/llm-d-gui

dev-backend:
	APP_DISABLE_AUTH=true PRESETS_DIR=presets/v1 go run ./cmd/server

dev-frontend:
	cd web && npm run dev

# --- Documentation ---

# Frontend TypeDoc (web/tsconfig.json). Output: docs/api/web/
docs-web:
	cd web && npx --yes typedoc

# Go package reference from godoc. Output: docs/api/go/
docs-go:
	bash scripts/gen-go-docs.sh

# Interactive Go docs (pkgsite) — open http://127.0.0.1:6060/github.com/llm-d/llm-d-gui
docs-go-serve:
	go run golang.org/x/pkgsite/cmd/pkgsite@latest -http=127.0.0.1:6060

# HTTP OpenAPI + Markdown from mux routes + handler comments. Output: docs/api/{openapi.yaml,http.md}
docs-http:
	python3 scripts/gen-http-api-docs.py

# All generated API docs (frontend + Go packages + HTTP)
docs: docs-web docs-go docs-http
