# llm-d-gui

Web-based management console for llm-d clusters. Deploy models from presets, explore fleet topology, monitor health and KPIs, manage routing, bootstrap infrastructure, and run benchmarks.

## Architecture

- **Backend**: Go REST API + SSE watch hub over Kubernetes and Helm
- **Frontend**: React + Vite + TanStack Query + Tailwind CSS
- **Deployment**: Single binary/container serving the API and static SPA (`web/dist`)

Living docs:

| Doc | Purpose |
|-----|---------|
| [docs/architecture.md](docs/architecture.md) | Current components, UI routes, API surface |
| [docs/observability.md](docs/observability.md) | Prometheus KPIs + Grafana deep links |
| [docs/testing.md](docs/testing.md) | Unit tests + GitHub Actions CI |
| [docs/remote-host.md](docs/remote-host.md) | `llm-d-host` development / deploy notes |
| [docs/llm-d-gui-phased-architecture.md](docs/llm-d-gui-phased-architecture.md) | Phased plan + implementation status |
| [docs/llm-d-gui-feasibility.md](docs/llm-d-gui-feasibility.md) | Original feasibility study (historical) |

## Quick Start

### Development

```bash
# Backend (requires kubeconfig or in-cluster config)
make dev-backend

# Frontend (proxies /api to localhost:8080)
make dev-frontend
```

Default UI home is **Topology** (`/topology`). Namespace is selected in the sidebar (`?ns=`).

### Build

```bash
make build
```

### Test & CI

```bash
make test          # Go + frontend unit tests
make check         # local CI parity (vet, tests, typecheck, build, kustomize)
```

GitHub Actions runs on pushes/PRs to `main`/`master` (Go, web, manifests, Docker build). See [docs/testing.md](docs/testing.md).

### Deploy to Kubernetes

```bash
kubectl apply -k manifests/kustomize/base/
```

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | HTTP listen port |
| `APP_DISABLE_AUTH` | `true` | Disable SAR auth (dev mode) |
| `USERID_HEADER` | `X-Forwarded-User` | User identity header when auth is enabled |
| `PRESETS_DIR` | `presets/v1` | Preset bundle directory |
| `ALLOWED_NAMESPACES` | all | Comma-separated namespace allowlist |
| `PROMETHEUS_URL` | | Prometheus base URL for KPI queries |
| `GRAFANA_BASE_URL` | | Grafana base URL for dashboard links |
| `GRAFANA_USER` | `admin` | Grafana API user (dashboard UID discovery) |
| `GRAFANA_PASSWORD` | `admin` | Grafana API password |
| `GATEWAY_ENDPOINT` | | Inference gateway URL for playground |
| `KUBECONFIG` | | Path to kubeconfig file |
| `WEB_DIST_DIR` | `web/dist` | Optional override for static SPA directory |
| `CLUSTERS_CONFIG_DIR` | `data/clusters` | Multi-cluster registration store |

On `llm-d-host`, prefer `scripts/start-gui.sh` (wires Prom/Grafana and restarts the process). See [docs/remote-host.md](docs/remote-host.md).

## UI

| Route | Purpose |
|-------|---------|
| `/topology` | Fleet map + full graph (default home); multi-namespace inference + observability |
| `/models` | Deployed model list / detail |
| `/deploy` | Deploy from presets |
| `/routing` | Objectives, rewrites, pools |
| `/bootstrap` | Install / preflight llm-d-infra |
| `/clusters` | Multi-cluster registration |
| `/benchmarks` | Benchmark jobs |
| `/playground` | Chat / completions against the gateway |
| `/yaml` | YAML studio |

The header health bar shows cluster health, curated Prometheus KPIs (when configured), and Grafana dashboard links.

## Observability

llm-d-gui deep-links to llm-d Grafana dashboards and shows curated Prometheus KPIs (running / waiting / KV cache) in the health header and Topology host panel.

See [docs/observability.md](docs/observability.md) and apply scrape targets with:

```bash
kubectl apply -k manifests/observability/
```

## Topology

`GET /api/namespaces/{ns}/topology` builds a graph across the selected namespace and related companions (`llm-d*`, `nvidia-device-plugin`, monitoring stacks labeled as part of llm-d).

Fleet map columns: **Entry/router → Model servers → Models → Observability/platform**. Dragged card positions persist in the browser (`localStorage`) per namespace; **Reset layout** restores the default. Edges include inference flow (`fronts`, `selects`, `serves`) and monitoring relationships (`scrapes`, `visualizes`, `notifies`, `manages`).

## API Overview

- `GET /api/config` — runtime configuration, namespaces, Grafana links
- `GET /api/presets` — available deployment presets
- `GET /api/namespaces/{ns}/health` — cluster health
- `GET /api/namespaces/{ns}/metrics` — Prometheus KPIs + Grafana links
- `GET /api/namespaces/{ns}/topology` — fleet topology graph
- `GET/POST/DELETE /api/namespaces/{ns}/models` — model lifecycle
- `PUT /api/namespaces/{ns}/model-servers/{name}/model` — change model on a server
- `GET /api/sse/namespaces/{ns}/models` — live model status stream
- `POST /api/namespaces/{ns}/inference/test` — playground proxy
- `POST /api/bootstrap/install` — install llm-d-infra
- `GET/POST/PUT/DELETE /api/namespaces/{ns}/objectives` — routing objectives
- `GET/POST /api/clusters` — multi-cluster registration
- `POST /api/namespaces/{ns}/benchmarks` — start benchmark run

Full route list: [docs/architecture.md](docs/architecture.md).

## Presets

| ID | Description |
|----|-------------|
| `optimized-baseline-nvidia` | Prefix-cache + load-aware routing |
| `standalone-gpu` | Single decode pool |
| `pd-disaggregation-nvidia` | Prefill/decode with NIXL |
| `cpu-sim` | CPU simulator for dev |
| `wide-ep-lws` | Multi-node MoE wide EP |

## License

Apache 2.0
