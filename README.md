# llm-d-gui

Web-based management console for llm-d clusters. Deploy models from presets, monitor health, manage routing, bootstrap infrastructure, and run benchmarks.

## Architecture

- **Backend**: Go REST API + SSE watch hub over Kubernetes and Helm
- **Frontend**: React + Vite + TanStack Query + Tailwind CSS
- **Deployment**: Single container serving API and static SPA

See [docs/llm-d-gui-phased-architecture.md](docs/llm-d-gui-phased-architecture.md) for the full plan.

## Quick Start

### Development

```bash
# Backend (requires kubeconfig or in-cluster config)
make dev-backend

# Frontend (proxies /api to localhost:8080)
make dev-frontend
```

### Build

```bash
make build
```

### Deploy to Kubernetes

```bash
kubectl apply -k manifests/kustomize/base/
```

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | HTTP listen port |
| `APP_DISABLE_AUTH` | `true` | Disable SAR auth (dev mode) |
| `PRESETS_DIR` | `presets/v1` | Preset bundle directory |
| `ALLOWED_NAMESPACES` | all | Comma-separated namespace allowlist |
| `GRAFANA_BASE_URL` | | Grafana base URL for dashboard links |
| `GATEWAY_ENDPOINT` | | Inference gateway URL for playground |
| `KUBECONFIG` | | Path to kubeconfig file |

## API Overview

- `GET /api/config` — runtime configuration
- `GET /api/presets` — available deployment presets
- `GET /api/namespaces/{ns}/health` — cluster health
- `GET/POST/DELETE /api/namespaces/{ns}/models` — model lifecycle
- `GET /api/sse/namespaces/{ns}/models` — live model status stream
- `POST /api/bootstrap/install` — install llm-d-infra
- `GET/POST /api/namespaces/{ns}/objectives` — routing objectives
- `GET/POST /api/clusters` — multi-cluster registration
- `POST /api/namespaces/{ns}/benchmarks` — start benchmark run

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
