# Observability (Prometheus + Grafana)

llm-d-gui does **not** replace Grafana. It deep-links to llm-d dashboards and
surfaces curated Prometheus KPIs (running / waiting / KV cache) in the Topology
page and health header.

## Recommended (enterprise)

1. Install Prometheus + Grafana via **Platform Bootstrap** (observability step),
   or the llm-d recipe:

```bash
# From an llm-d checkout
./guides/recipes/observability/install-prometheus-grafana.sh
./guides/recipes/observability/load-llm-d-dashboards.sh
```

2. Apply scrape targets:

```bash
kubectl apply -k manifests/observability/
```

3. Point the GUI at Prometheus / Grafana using **Settings** in the UI (day-2):
   Discover from the monitoring namespace, then Save. That **live-applies** URLs
   to the running process and writes ConfigMap `llm-d-gui-observability` in
   `llm-d-gui` (also used by `scripts/start-gui.sh` on restart).

You can still set env vars instead:

```bash
# Service names are Helm-truncated (often …-stac-prometheus). Discover:
kubectl -n llm-d-monitoring get svc | grep prometheus
export PROMETHEUS_URL=http://<prometheus-cluster-ip>:9090
export GRAFANA_BASE_URL=http://<grafana-host-or-ip>
# Optional — only if Grafana basic auth is required for API discovery:
# export GRAFANA_USER=...
# export GRAFANA_PASSWORD=...   # set locally; do not commit
```

On the lab host, `scripts/start-gui.sh` discovers Prometheus/Grafana URLs automatically.
Set `GRAFANA_USER` / `GRAFANA_PASSWORD` in the environment or via **Settings** if needed.

Or apply [manifests/kustomize/overlays/observability-wired](../manifests/kustomize/overlays/observability-wired/).

`GRAFANA_USER` / `GRAFANA_PASSWORD` are only for Grafana HTTP API (dashboard UID
discovery). Browser deep links use Grafana’s own login.

## What the UI shows

| Surface | Content |
|---------|---------|
| Health header | Saturation badge; Grafana dashboard menu |
| Topology | KPI strip + sparklines; per-host KPIs |
| Topology graph | scrapes / visualizes / notifies / manages edges |

## Curated PromQL

- `sum(vllm:num_requests_running{namespace="…"})`
- `sum(vllm:num_requests_waiting{namespace="…"})`
- `avg(vllm:kv_cache_usage_perc{namespace="…"})`

Saturation: **warning** waiting ≥ 1 or KV ≥ 85%; **critical** waiting ≥ 5 or KV ≥ 95%.

## Lab appendix (NodePorts)

On the Jetson/`llm-d-host` reference lab only:

| Service | URL |
|---------|-----|
| Grafana | http://llm-d-host.local:30776 |
| Prometheus | http://llm-d-host.local:31434 |

See [remote-host.md](remote-host.md). Prefer ClusterIP in real clusters.

## Out of scope

- Grafana iframes, tracing UI, Alertmanager management UI
