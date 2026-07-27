# Enterprise deploy guide

Install **llm-d-gui** on an existing Kubernetes cluster, then use **Platform
Bootstrap** to install the llm-d stack (CRDs, infra, optional observability,
HF secret) and a first model.

This is the **supported** path for production-like GPU Kubernetes. Lab hardware
(Pi / Jetson) is documented separately in [remote-host.md](remote-host.md) and
[lab-rebuild.md](lab-rebuild.md).

## Assumptions

| You provide | GUI Bootstrap provides |
|-------------|------------------------|
| Kubernetes API + joined nodes | Gateway API / GAIE CRDs (pinned) |
| NVIDIA drivers on GPU nodes (if using GPUs) | Device plugin when GPUs present but not allocatable |
| `kubectl` / cluster-admin for install | `llm-d-infra` Helm release |
| | Optional kube-prometheus-stack + scrape targets |
| | HF token Secret |
| | Guided first-model deploy |

The GUI does **not** provision VMs, join nodes, or install OS/GPU drivers.

## Install llm-d-gui

```bash
# From this repository
kubectl apply -k manifests/kustomize/base/
```

This creates namespace `llm-d-gui`, ServiceAccount, ClusterRole/Binding,
Deployment, and Service.

### Image

Default manifest image: `ghcr.io/davidgs/llm-d-gui:latest`, published by
[`.github/workflows/publish.yml`](../.github/workflows/publish.yml) on every
merge to `main` (and on `v*` tags). Multi-arch: `linux/amd64` + `linux/arm64`.

Until the first successful publish (or if the GHCR package is still private):

```bash
docker build -t ghcr.io/davidgs/llm-d-gui:latest .
# push, or for k3s lab:
#   docker save ghcr.io/davidgs/llm-d-gui:latest | sudo k3s ctr images import -
# Lab overlay with imagePullPolicy Never:
#   kubectl apply -k manifests/kustomize/overlays/lab-local-image/
```

### Access

```bash
kubectl -n llm-d-gui port-forward svc/llm-d-gui 8080:80
```

Or apply the Ingress overlay after editing the host:

```bash
kubectl apply -k manifests/kustomize/overlays/ingress/
```

### Auth

In-cluster manifests set `APP_DISABLE_AUTH=false`. Ensure your ingress/proxy
passes `X-Forwarded-User` (or set `USERID_HEADER`). For a lab break-glass:

```bash
kubectl -n llm-d-gui set env deploy/llm-d-gui APP_DISABLE_AUTH=true
```

### Observability wiring

After Bootstrap installs Prometheus/Grafana (or you install them yourself):

```bash
kubectl apply -k manifests/kustomize/overlays/observability-wired/
```

Edit the overlay if your service DNS names differ.

## RBAC personas

| Persona | Manifest | Capabilities |
|---------|----------|--------------|
| GUI ServiceAccount | `manifests/kustomize/base/deployment.yaml` | Day-2 + Bootstrap (cluster-scoped) |
| Platform admin (human) | `manifests/rbac/roles.yaml` + ClusterRole `llm-d-gui-platform-admin` | Full Bootstrap / CRD / Helm |
| Model owner | `llm-d-model-owner` Role in `llm-d` | Deploy/view models, limited routing |

Bootstrap mutations are SAR-checked when auth is enabled.

## Platform Bootstrap (UI)

1. Open **Bootstrap**.
2. **Run preflight** — CRDs, GPU capacity vs allocatable, LWS, storage classes.
3. Configure namespace, storage class, optional HF token, observability toggle.
4. Choose a **Helm values profile** (`minimal` default, `lab-jetson`, or `none`) and optionally
   supply custom infra / observability values via **server path** (under `HELM_VALUES_DIRS`)
   and/or **inline YAML**. Merge order: profile → path file → paste. Do not put secrets in
   pasted values; use Kubernetes Secrets instead.
5. **Plan** (dry-run) → **Install**.
6. When Ready, model servers should appear on labeled GPU nodes (Bootstrap
   `model-servers` step). Optionally deploy an enterprise Helm preset from the
   wizard footer or Deploy page (same path/YAML overlay on presets).

List allowlisted values files: `GET /api/helm-values/files?prefix=`.

Pinned chart/manifest versions live in [bootstrap/versions.yaml](../bootstrap/versions.yaml)
(mirrored for Kustomize at `manifests/kustomize/base/bootstrap-versions.yaml` — keep them in sync).

## Day-2

- **Settings** — add or update Hugging Face token Secret; discover and live-apply
  Prometheus / Grafana URLs (no GUI restart)
- **Topology** — fleet map across inference + monitoring namespaces  
- **Playground** — set `GATEWAY_ENDPOINT` or rely on discovery  
- **Routing / Models / Benchmarks** — existing pages  

## Troubleshooting

| Symptom | Check |
|---------|--------|
| Preflight: Gateway API missing | Run Bootstrap install (gateway-crds step) or install CRDs out of band |
| GPUs present but not allocatable | Bootstrap `gpu-plugin` step, or install NVIDIA device plugin manually |
| KPIs disabled | Open **Settings** → Discover / Save observability, or set `PROMETHEUS_URL` |
| Missing HF token | **Settings** → Hugging Face token (creates `llm-d-hf-token`) |
| Playground fails | Gateway Service / NodePort / Ingress URL in `GATEWAY_ENDPOINT` |
