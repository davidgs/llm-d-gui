# llm-d-gui Architecture

Living architecture document for the llm-d management console.

## Components

| Component | Path | Role |
|-----------|------|------|
| API Server | `cmd/server/main.go` | HTTP entrypoint |
| REST Handlers | `internal/api/` | Phase 1–3 API routes |
| K8s Client | `internal/k8s/` | CRUD, health, enrichment |
| Helm Client | `internal/helm/` | Install/upgrade/list releases |
| Preset Engine | `internal/presets/` | Well-lit path → values.yaml |
| Watch Hub | `internal/watch/` | SSE streams from K8s watches |
| Auth | `internal/auth/` | SubjectAccessReview |
| Bootstrap | `internal/bootstrap/` | llm-d-infra install wizard |
| Fleet | `internal/fleet/` | Multi-cluster registration |
| Benchmark | `internal/benchmark/` | llm-d-benchmark Job launcher |
| Drift | `internal/drift/` | Helm values drift detection |
| Frontend | `web/` | React SPA |

## API Routes

See [llm-d-gui-phased-architecture.md](llm-d-gui-phased-architecture.md) for the full API specification.

## Deployment

```bash
kubectl apply -k manifests/kustomize/base/
```

RBAC role templates for platform admin and model owner are in `manifests/rbac/roles.yaml`.

## Development

```bash
make dev-backend   # Go API on :8080
make dev-frontend  # Vite dev server on :5173
```
