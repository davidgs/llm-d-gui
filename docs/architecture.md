# llm-d-gui Architecture

Living architecture document for the llm-d management console. For the original phased plan and status checklist, see [llm-d-gui-phased-architecture.md](llm-d-gui-phased-architecture.md).

## Components

| Component | Path | Role |
|-----------|------|------|
| API Server | `cmd/server/main.go` | HTTP entrypoint; wires clients and static SPA |
| REST Handlers | `internal/api/` | Phase 1–3 routes, CORS, SPA fallback |
| K8s Client | `internal/k8s/` | CRUD, health, enrichment, HF auth, model change, endpoints |
| Helm Client | `internal/helm/` | Install/upgrade/list releases |
| Preset Engine | `internal/presets/` | Well-lit path → values.yaml |
| Topology | `internal/topology/` | Multi-namespace fleet graph builder |
| Prometheus | `internal/prom/` | Curated KPI queries |
| Grafana | `internal/grafana/` | Dashboard UID discovery + deep links |
| Watch Hub | `internal/watch/` | SSE streams from K8s / Helm watches |
| Auth | `internal/auth/` | SubjectAccessReview (optional) |
| Bootstrap | `internal/bootstrap/` | llm-d-infra install wizard |
| Fleet | `internal/fleet/` | Multi-cluster registration |
| Benchmark | `internal/benchmark/` | llm-d-benchmark Job launcher |
| Drift | `internal/drift/` | Helm values drift detection |
| Validator | `internal/validator/` | Cross-resource validation |
| Config | `internal/config/` | Env-based runtime config |
| Frontend | `web/` | React SPA (Vite + TanStack Query + Tailwind) |
| Host scripts | `scripts/start-gui.sh` | Local/remote process start with Prom/Grafana wired |

## Frontend routes

| Path | Page | Notes |
|------|------|-------|
| `/` | redirect | → `/topology` |
| `/topology` | Topology | Fleet map (draggable, persisted) + full graph |
| `/models`, `/models/:name` | Models | List / detail |
| `/deploy` | Deploy | Preset wizard |
| `/routing` | Routing | Objectives, rewrites, pools |
| `/bootstrap` | Bootstrap | Preflight / install |
| `/clusters` | Clusters | Multi-cluster |
| `/benchmarks` | Benchmarks | Job launcher / status |
| `/playground` | Playground | Inference test via gateway |
| `/yaml` | YAML Studio | Raw YAML workflows |

Shared chrome: sidebar namespace selector + `ClusterHealthBar` (health, KPIs, Grafana menu).

## Topology graph

Builder (`internal/topology`) starts from the selected namespace and includes related namespaces (`llm-d*`, device plugins, monitoring labeled as part of llm-d; skips `llm-d-gui`).

**Node kinds:** Node, Pod, Workload (Deployment/StatefulSet/DaemonSet), InferencePool, Model, plus platform roles (prometheus, grafana, alertmanager, operator, monitoring, …).

**Edge types (selection):**

| Type | Meaning |
|------|---------|
| `runs_on` / `owned_by` | Placement / ownership |
| `fronts` / `selects` / `serves` | Inference path (UI synthesis + graph) |
| `scrapes` | Prometheus → model servers / EPP / kube-state-metrics / Alertmanager |
| `visualizes` | Grafana → Prometheus |
| `notifies` | Prometheus → Alertmanager |
| `manages` | Prometheus operator → Prometheus / Grafana / Alertmanager |

Fleet map layout is client-side; positions are stored in `localStorage` under `llm-d-gui:fleet-layout:{namespace}`.

## Observability

See [observability.md](observability.md). Summary: deep links only (no Grafana iframe); KPIs from Prometheus; optional PodMonitor/ServiceMonitor manifests under `manifests/observability/`.

## API routes

Registered in `internal/api/handlers_phase1.go` (Go 1.22+ method patterns):

### Core / Phase 1

```
GET  /api/config
GET  /api/presets
GET  /api/namespaces/{ns}/health
GET  /api/namespaces/{ns}/metrics
GET  /api/namespaces/{ns}/topology
GET  /api/namespaces/{ns}/models
GET  /api/namespaces/{ns}/models/{name}
POST /api/namespaces/{ns}/models
DELETE /api/namespaces/{ns}/models/{name}
PUT  /api/namespaces/{ns}/model-servers/{name}/model
GET  /api/namespaces/{ns}/model-servers/{name}/model
GET  /api/namespaces/{ns}/hf/access
GET  /api/namespaces/{ns}/models/{name}/events
GET  /api/namespaces/{ns}/models/{name}/pods/{pod}/logs
GET  /api/namespaces/{ns}/pods/{pod}/logs
GET  /api/namespaces/{ns}/pools
GET  /api/namespaces/{ns}/routing
GET  /api/namespaces/{ns}/inference/models
POST /api/namespaces/{ns}/inference/test
GET  /api/sse/namespaces/{ns}/models
GET  /api/sse/namespaces/{ns}/models/{name}
```

### Phase 2

```
POST /api/bootstrap/preflight
POST /api/bootstrap/plan
POST /api/bootstrap/install
GET  /api/bootstrap/status
GET  /api/helm-values/files?prefix=
GET  /api/settings?namespace=
PUT  /api/settings/observability
POST /api/settings/observability/discover
PUT  /api/namespaces/{ns}/hf-token
GET/POST/PUT/DELETE /api/namespaces/{ns}/objectives
GET/POST/PUT/DELETE /api/namespaces/{ns}/rewrites
GET  /api/namespaces/{ns}/httproutes
PUT  /api/namespaces/{ns}/pools/{name}
GET/PUT /api/namespaces/{ns}/models/{name}/autoscaling
GET/PUT /api/namespaces/{ns}/epp/config
POST /api/namespaces/{ns}/llm-d-resources
POST /api/namespaces/{ns}/validate
```

### Phase 3

```
GET/POST /api/clusters
GET  /api/clusters/{id}/namespaces/{ns}/pool-imports
POST /api/namespaces/{ns}/benchmarks
GET  /api/namespaces/{ns}/benchmarks
GET  /api/namespaces/{ns}/benchmarks/{id}
GET  /api/namespaces/{ns}/models/{name}/drift
```

Non-API paths fall through to the static SPA (`web/dist`). `/api/*` never serves `index.html` (JSON or 404).

## Deployment

Published image `ghcr.io/davidgs/llm-d-gui:latest` — see [deploy-enterprise.md](deploy-enterprise.md).

```bash
kubectl apply -k 'https://github.com/davidgs/llm-d-gui/manifests/kustomize/base?ref=main'
# or: kubectl apply -k manifests/kustomize/base/
```

RBAC role templates: `manifests/rbac/roles.yaml`.

Observability scrape objects:

```bash
kubectl apply -k manifests/observability/
```

## Development

```bash
make dev-backend   # Go API on :8080
make dev-frontend  # Vite on :5173 (proxies /api; allow .local hosts)
make build         # bin/llm-d-gui + web/dist
make test          # Go + Vitest
make check         # CI-parity local gate
```

See [testing.md](testing.md) for coverage and GitHub Actions.

Remote host workflow: [remote-host.md](remote-host.md).
