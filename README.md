# llm-d-gui

Web-based management console for **llm-d on GPU Kubernetes**. Deploy models from
presets, bootstrap the llm-d platform on an existing cluster, explore fleet
topology, monitor health and KPIs, manage routing, and run benchmarks.

**Primary target:** enterprise / datacenter Kubernetes (EKS, GKE, AKS, OpenShift,
bare-metal GPU racks) with nodes already joined.  
**Lab note:** Pi / Jetson / Nano setups are a [reference lab](docs/remote-host.md)
only — not the product default.

## Complete path (day-0 → day-2)

```text
1. Kubernetes cluster with worker nodes (GPU optional)
2. Install GUI from GHCR (see Quick Start / deploy-enterprise.md)
3. Open the UI → Bootstrap → Platform install
4. Guided first model (or Deploy page)
5. Operate: Topology, Playground, Routing, Observability
```

Details: [docs/deploy-enterprise.md](docs/deploy-enterprise.md).

## Architecture

- **Backend**: Go REST API + SSE watch hub over Kubernetes and Helm
- **Frontend**: React + Vite + TanStack Query + Tailwind CSS
- **Deployment**: Single container serving API + static SPA (in-cluster by default)

| Doc | Purpose |
|-----|---------|
| [docs/deploy-enterprise.md](docs/deploy-enterprise.md) | **Start here** — in-cluster install & Bootstrap |
| [docs/architecture.md](docs/architecture.md) | Components, UI routes, API surface |
| [docs/observability.md](docs/observability.md) | Prometheus KPIs + Grafana deep links |
| [docs/testing.md](docs/testing.md) | Unit tests + GitHub Actions CI |
| [docs/lab-rebuild.md](docs/lab-rebuild.md) | Tear down / rebuild a lab cluster via Bootstrap |
| [docs/remote-host.md](docs/remote-host.md) | Lab host (`llm-d-host`) only |
| [docs/llm-d-gui-phased-architecture.md](docs/llm-d-gui-phased-architecture.md) | Phased plan + status |
| [docs/api/http.md](docs/api/http.md) | HTTP REST/SSE API reference (generated) |
| [docs/api/openapi.yaml](docs/api/openapi.yaml) | OpenAPI 3.0 for the Go server |

## Generating API docs

```bash
make docs-http      # HTTP OpenAPI + Markdown → docs/api/
make docs-go        # Go package godoc → docs/api/go/
make docs-go-serve  # Interactive pkgsite on :6060
make docs-web       # Frontend TypeDoc → docs/api/web/
make docs           # all of the above (except pkgsite serve)
```

## Quick Start (enterprise)

### Prerequisites

- Kubernetes 1.28+ with `kubectl` access (cluster-admin for Bootstrap)
- Worker nodes joined (GPU nodes recommended; CPU-sim preset works without GPUs)
- Optional: NVIDIA drivers already on GPU nodes (device plugin can be installed by Bootstrap)

### Install the GUI in-cluster (published GHCR image)

Full steps (pull secret if private, verify, access):  
**[docs/deploy-enterprise.md](docs/deploy-enterprise.md)**

```bash
# Manifests already use ghcr.io/davidgs/llm-d-gui:latest — no local docker build.
kubectl apply -k 'https://github.com/davidgs/llm-d-gui/manifests/kustomize/base?ref=main'

kubectl -n llm-d-gui rollout status deploy/llm-d-gui
# Default Service is NodePort 30808 — open on any node IP (no port-forward):
#   http://<node-ip-or-hostname>:30808
```

If the pod cannot pull the image, make the GHCR package **Public** or add a
`ghcr-pull` docker-registry secret (see the deploy guide).

### Deploy llm-d (after the GUI is up)

Topology will show **`not_installed`** until you install the platform. Full
walkthrough: **[Deploy llm-d (Platform Bootstrap)](docs/deploy-enterprise.md#deploy-llm-d-platform-bootstrap)**.

1. Open the UI → **Bootstrap** (or click **Bootstrap** from the Topology empty state).
2. **Run Preflight Checks**.
3. Choose profile (`Minimal` for enterprise, `Lab Jetson / Pi` for the lab), leave
   observability / model-servers enabled if desired, paste HF token if needed.
4. **Install Platform** → wait until steps are `ready`.
5. **Settings** → HF token + Discover/Save Prometheus & Grafana if banners remain.
6. Optional enterprise model: Bootstrap “Deploy first model” or the **Deploy** page.

Do **not** start on **Deploy** when status is `not_installed` — that path assumes
infra already exists.

Lab / no-registry GUI builds: [docs/lab-rebuild.md](docs/lab-rebuild.md).

### Local development

```bash
make dev-backend    # Go API :8080 (needs kubeconfig)
make dev-frontend   # Vite :5173
make build          # bin/llm-d-gui + web/dist
make test           # Go + Vitest
make check          # CI-parity local gate
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | HTTP listen port |
| `APP_DISABLE_AUTH` | `true` | Disable SAR auth (dev only; set `false` in-cluster) |
| `USERID_HEADER` | `X-Forwarded-User` | User identity when auth is enabled |
| `PRESETS_DIR` | `presets/v1` | Preset bundle directory |
| `ALLOWED_NAMESPACES` | all | Comma-separated namespace allowlist |
| `PROMETHEUS_URL` | | Prometheus base URL for KPI queries |
| `GRAFANA_BASE_URL` | | Grafana base URL for dashboard links |
| `GRAFANA_USER` | | Grafana API user (optional; for dashboard UID discovery) |
| `GRAFANA_PASSWORD` | | Grafana API password (optional; set via env or Settings — never commit) |
| `GATEWAY_ENDPOINT` | | Inference gateway URL for playground |
| `BOOTSTRAP_STATUS_NAMESPACE` | `llm-d-gui` | ConfigMap namespace for Bootstrap status |
| `BOOTSTRAP_SINGLE_NAMESPACE` | `false` | Project-scoped Bootstrap: skip Namespace create; install observability into the target NS |
| `KUBECONFIG` | | Path to kubeconfig (out-of-cluster) |
| `WEB_DIST_DIR` | `web/dist` | Static SPA directory |
| `CLUSTERS_CONFIG_DIR` | `data/clusters` | Multi-cluster registration store |
| `DOCS_DIR` | `docs` | Documentation root for in-GUI Docs page |
| `HELM_VALUES_DIRS` | `./helm-values:/root:/helm-values` | Colon-separated roots for custom Helm values files (Bootstrap / Deploy). Rejects paths outside these dirs. Mount a ConfigMap/PVC at `/helm-values` in-cluster. |

## UI

| Route | Purpose |
|-------|---------|
| `/topology` | Fleet map + full graph (default home) |
| `/bootstrap` | Platform Bootstrap wizard + first model |
| `/settings` | Day-2 HF token + Prometheus/Grafana (live apply) |
| `/models` | Deployed model list / detail |
| `/deploy` | Deploy from presets |
| `/routing` | Objectives, rewrites, pools |
| `/clusters` | Multi-cluster registration |
| `/benchmarks` | Benchmark jobs |
| `/playground` | Chat / completions against the gateway |
| `/yaml` | YAML studio |
| `/docs` | In-app documentation browser |

## Observability

Deep links to Grafana plus curated Prometheus KPIs. Prefer ClusterIP/Ingress URLs
in-cluster. See [docs/observability.md](docs/observability.md).

```bash
kubectl apply -k manifests/observability/
```

## Presets

| ID | Description |
|----|-------------|
| `optimized-baseline-nvidia` | Prefix-cache + load-aware routing |
| `standalone-gpu` | Single decode pool |
| `pd-disaggregation-nvidia` | Prefill/decode with NIXL |
| `cpu-sim` | llm-d-inference-sim on CPU (Kind/dev; not real perf) |
| `wide-ep-lws` | Multi-node MoE wide EP (requires LWS) |

## License

Apache 2.0
