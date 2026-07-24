# Observability (Prometheus + Grafana)

llm-d-gui does **not** replace Grafana. It deep-links to llm-d dashboards and
surfaces a small set of Prometheus KPIs (running / waiting / KV cache) in the
Topology page and health header.

## Prerequisites

1. Install Prometheus + Grafana using the llm-d recipe (preferred):

```bash
# From an llm-d checkout
./guides/recipes/observability/install-prometheus-grafana.sh
./guides/recipes/observability/load-llm-d-dashboards.sh
```

Or any kube-prometheus / Prometheus Operator install that can scrape the
`llm-d` namespace (on `llm-d-host` this is release `llmd` in `llm-d-monitoring`).

2. Apply scrape targets for vLLM and the Endpoint Picker (EPP):

```bash
kubectl apply -k manifests/observability/
```

Adjust label selectors in `podmonitors.yaml` / `servicemonitors.yaml` if your
pods use different labels.

3. Point llm-d-gui at Prometheus and Grafana:

```bash
export PROMETHEUS_URL=http://prometheus-operated.llm-d-monitoring.svc:9090
export GRAFANA_BASE_URL=http://grafana.llm-d-monitoring.svc:3000
export GRAFANA_USER=admin          # optional; defaults to admin
export GRAFANA_PASSWORD=admin      # optional; defaults to admin
# or NodePort / Ingress URLs reachable from the GUI process
```

`GRAFANA_USER` / `GRAFANA_PASSWORD` are used only for Grafana HTTP API calls
(dashboard UID discovery). Browser deep links still open Grafana’s own login.

Restart the GUI after setting env vars. On `llm-d-host`, use
`scripts/start-gui.sh` (see [remote-host.md](remote-host.md)).

## What the UI shows

| Surface | Content |
|---------|---------|
| Health header | Saturation badge from Prom KPIs; Grafana dashboard menu |
| Topology | Namespace KPI strip + sparklines; per-host KPIs for selected model-server |
| Config | Dashboard deep links (`/api/config`) |
| Topology graph | Monitoring workloads + edges: scrapes, visualizes, notifies, manages |

## Curated PromQL

- `sum(vllm:num_requests_running{namespace="…"})`
- `sum(vllm:num_requests_waiting{namespace="…"})`
- `avg(vllm:kv_cache_usage_perc{namespace="…"})`

Saturation:

- **warning** — waiting ≥ 1 or KV ≥ 85%
- **critical** — waiting ≥ 5 or KV ≥ 95%

## Topology monitoring edges

When Prometheus / Grafana / Alertmanager / operator workloads are discovered in
related namespaces, the topology builder adds:

| Edge | From → To |
|------|-----------|
| `scrapes` | Prometheus → model-server / EPP pods, kube-state-metrics, Alertmanager |
| `visualizes` | Grafana → Prometheus |
| `notifies` | Prometheus → Alertmanager |
| `manages` | kube-prometheus operator → Prometheus, Grafana, Alertmanager |

These describe the observability stack, not the inference request path.

## Verify scrape

Service names vary by install. Examples:

```bash
# Generic operator install
kubectl -n llm-d-monitoring port-forward svc/prometheus-operated 9090:9090

# llm-d-host (kube-prometheus-stack release llmd)
kubectl -n llm-d-monitoring port-forward svc/llmd-kube-prometheus-stack-prometheus 9090:9090

# open http://localhost:9090/targets — vLLM / EPP should be UP
curl -s 'http://localhost:9090/api/v1/query?query=vllm:num_requests_running' | jq .
```

On some clusters EPP `/metrics` returns **401 Unauthorized**; vLLM scrapes alone
are enough for the curated KPIs above.

## Out of scope (for now)

- Embedding full Grafana iframes
- Distributed tracing UI
- Alertmanager management UI
- P/D coordinator panels (link only; useful once P/D is deployed)
