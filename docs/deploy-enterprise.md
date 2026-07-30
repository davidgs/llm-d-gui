# Enterprise deploy guide

Two installs, in order:

1. **llm-d-gui** — this console (container + RBAC)  
2. **llm-d** — platform + optional first model via **Bootstrap** in the UI  

Installing only step 1 leaves Topology at `not_installed` (idle nodes, no router /
model workloads). That is expected until you run Bootstrap.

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

## Install llm-d-gui (published image)

The in-cluster Deployment pulls **`ghcr.io/davidgs/llm-d-gui:latest`**
(multi-arch `linux/amd64` + `linux/arm64`). Images are published by
[`.github/workflows/publish.yml`](../.github/workflows/publish.yml) on every
merge to `main` and on `v*` tags (`:latest`, `:sha-…`, semver).

You only need the Kustomize manifests (they already pin that image). You do
**not** need to build locally.

### 1. Confirm the image is pullable

```bash
# Optional: from a machine that can reach GHCR
docker pull ghcr.io/davidgs/llm-d-gui:latest
```

If pull fails with `unauthorized` / `denied`, the package is still **private**.
Either:

- Make the package **Public**: GitHub → Packages → **llm-d-gui** → Package
  settings → Change visibility, **or**
- Create a pull secret (next step) with a PAT that has `read:packages`.

### 2. (If private) create an image pull secret

```bash
# GitHub PAT with read:packages (and SSO authorized if the org requires it)
kubectl create namespace llm-d-gui --dry-run=client -o yaml | kubectl apply -f -

kubectl -n llm-d-gui create secret docker-registry ghcr-pull \
  --docker-server=ghcr.io \
  --docker-username=YOUR_GITHUB_USERNAME \
  --docker-password=YOUR_GITHUB_PAT \
  --docker-email=you@example.com \
  --dry-run=client -o yaml | kubectl apply -f -
```

Then patch the Deployment after apply (step 3), or add to a local overlay:

```bash
kubectl -n llm-d-gui patch deploy llm-d-gui --type=json -p='[
  {"op":"add","path":"/spec/template/spec/imagePullSecrets","value":[{"name":"ghcr-pull"}]}
]'
```

### 3. Apply the base manifests

**Option A — no local clone** (kubectl fetches manifests from GitHub):

```bash
kubectl apply -k 'https://github.com/davidgs/llm-d-gui/manifests/kustomize/base?ref=main'
```

**Option B — from a checkout** (same image; useful when iterating on RBAC):

```bash
git clone --depth 1 https://github.com/davidgs/llm-d-gui.git
cd llm-d-gui
kubectl apply -k manifests/kustomize/base/
```

This creates namespace `llm-d-gui`, ServiceAccount, ClusterRole/Binding,
Deployment (`image: ghcr.io/davidgs/llm-d-gui:latest`), Service, and the
bootstrap versions ConfigMap.

Pin a release tag instead of `latest` when you want stability:

```bash
# After apply, or via a small overlay:
kubectl -n llm-d-gui set image deploy/llm-d-gui \
  llm-d-gui=ghcr.io/davidgs/llm-d-gui:v0.1.0   # example tag from GHCR
```

### 4. Verify the pod is running

```bash
kubectl -n llm-d-gui get deploy,pods,svc
kubectl -n llm-d-gui rollout status deploy/llm-d-gui --timeout=120s

# If ImagePullBackOff:
kubectl -n llm-d-gui describe pod -l app=llm-d-gui | tail -40
# → fix package visibility or imagePullSecrets (steps 1–2)
```

### 5. Open the UI

The default Service is **NodePort `30808`** — open it on any cluster node IP
(no `kubectl port-forward` required):

```bash
# Discover the assigned NodePort (should be 30808) and a node address:
kubectl -n llm-d-gui get svc llm-d-gui
kubectl get nodes -o wide

# open http://<node-external-or-internal-ip>:30808
# e.g. http://llm-d-host.local:30808  or  http://192.168.1.135:30808
```

Optional: local-only port-forward (binds localhost unless you pass `--address`):

```bash
kubectl -n llm-d-gui port-forward --address 0.0.0.0 svc/llm-d-gui 8080:80
```

Or apply the Ingress overlay after editing the host (switches the Service to
ClusterIP):

```bash
# From a checkout:
kubectl apply -k manifests/kustomize/overlays/ingress/
# Or remote:
# kubectl apply -k 'https://github.com/davidgs/llm-d-gui/manifests/kustomize/overlays/ingress?ref=main'
```

### Auth

In-cluster manifests set `APP_DISABLE_AUTH=false`. Ensure your ingress/proxy
passes `X-Forwarded-User` (or set `USERID_HEADER`). For a lab break-glass:

```bash
kubectl -n llm-d-gui set env deploy/llm-d-gui APP_DISABLE_AUTH=true
```

---

## Deploy llm-d (Platform Bootstrap)

Installing the GUI does **not** install llm-d. Topology will show cluster status
`not_installed` and *“llm-d is not installed in this namespace”* until you run
**Bootstrap**. That is the supported way to install the platform on an existing
cluster.

What Bootstrap installs (when options are left at defaults):

| Step | What it does |
|------|----------------|
| Gateway / GAIE CRDs | Pinned Gateway API + inference networking CRDs |
| GPU device plugin | Only if GPUs exist but are not allocatable |
| `llm-d-infra` Helm | Router / EPP (OCI chart from `bootstrap/versions.yaml`) |
| Observability | Optional kube-prometheus-stack in `llm-d-monitoring` |
| HF token Secret | Optional `llm-d-hf-token` in the target namespace |
| Model servers | Optional: vLLM on labeled GPU nodes, or **llm-d-inference-sim** for CPU-only |

### CPU-only / Kind (no GPUs)

Use Helm values profile **CPU Simulator** (`cpu-sim`):

1. Bootstrap → Run Preflight (expect “No GPU capacity” warning).
2. Profile defaults to **CPU Simulator** when no GPUs are found.
3. Leave model servers enabled — deploys `ghcr.io/llm-d/llm-d-inference-sim`
   (label `llm-d.ai/guide=simulated-accelerators`). Default model name `random`
   needs **no HF token**.
4. Install Platform → wait until Ready.
5. Open Playground against the gateway; responses are simulated (dev/CI only —
   not real performance numbers).

Day-2: **Deploy** → preset **CPU Simulator** (`cpu-sim`) adds another
modelservice release on the same stack. No GPU labels required for sim
Bootstrap model servers.

### Prerequisites for Bootstrap

- Cluster-admin to install/update the GUI manifests (RBAC below)
- Worker nodes already joined; GPU drivers on GPU nodes if you use GPUs
- The GUI ServiceAccount must be allowed to **create namespaces** (included in
  current `manifests/kustomize/base/`). If Bootstrap fails with
  `cannot create resource "namespaces"`, re-apply the base manifests and retry.
- For **vLLM** model-server Deployments (Lab Jetson): label GPU workers, e.g.

```bash
kubectl label node <gpu-node> llm-d.ai/role=model-server --overwrite
# Router / control node (optional guide label used by lab profiles):
kubectl label node <router-node> llm-d.ai/role=router --overwrite
```

### UI walkthrough

1. Open the GUI (NodePort `30808`, port-forward, or Ingress from above).
2. On **Topology**, if you see `not_installed`, click **Bootstrap** (nav or the
   empty-state link). Do **not** use **Deploy** yet — that page expects infra
   already present and only deploys Helm model presets.
3. **Run Preflight Checks** — reviews CRDs, GPU capacity vs allocatable, LWS,
   storage classes. Warnings are OK for a first install (missing Gateway CRDs
   are installed by Bootstrap).
4. Under **Options**:
   - **Helm values profile**
     - `Minimal` — enterprise / generic GPU clusters (default when GPUs exist)
     - `CPU Simulator` — Kind / laptop / no-GPU (`llm-d-inference-sim`)
     - `Lab Jetson / Pi` — small resources + guide labels ([lab-rebuild.md](lab-rebuild.md))
     - `None` — chart defaults only; supply custom values paths/YAML
   - Optional **Infra / Observability Helm values** (server path under
     `HELM_VALUES_DIRS` and/or inline YAML). Merge order: profile → path file →
     paste. Do **not** put secrets in pasted values.
   - Leave **Install observability** checked unless you already run Prometheus/Grafana.
   - Leave **Deploy model servers** checked: on CPU-sim this installs inference-sim;
     on Lab Jetson it places a small vLLM per labeled model-server node.
   - Paste a **Hugging Face token** only if using real/gated weights (not needed for sim).
5. **Dry-run Plan** (optional) → **Install Platform**.
6. Watch **Steps** until overall status is `ready` (gateway-crds, infra,
   observability, model-servers, etc.). This can take several minutes.
7. Return to **Topology** — you should see router / model-server workloads
   instead of idle capacity-only cards. Cluster badge should leave `not_installed`.

### After Bootstrap: Settings and observability wiring

If banners still say Prometheus/Grafana or `llm-d-hf-token` are missing:

1. Open **Settings**.
2. Paste the HF token and save (creates/updates `llm-d-hf-token`).
3. **Discover** Prometheus / Grafana URLs → **Save** (live-applies; no GUI restart).

Or apply the Kustomize overlay once service DNS names match your install:

```bash
kubectl apply -k manifests/kustomize/overlays/observability-wired/
# remote:
# kubectl apply -k 'https://github.com/davidgs/llm-d-gui/manifests/kustomize/overlays/observability-wired?ref=main'
```

### First model (enterprise Helm presets)

Bootstrap’s **model-servers** step is the lab/edge path (one Deployment per
labeled node). On larger GPU clusters, after Bootstrap is `ready`:

1. Stay on **Bootstrap** → section **Optional: Helm preset model**, **or** open
   **Deploy** in the nav.
2. Pick a preset (disabled presets show why — e.g. needs GPU or LWS).
3. **Deploy first model** / complete the Deploy wizard.

List allowlisted values files: `GET /api/helm-values/files?prefix=`.

Pinned chart/manifest versions:
[bootstrap/versions.yaml](../bootstrap/versions.yaml)
(mirrored at `manifests/kustomize/base/bootstrap-versions.yaml` — keep in sync).

### If infra already exists

Skip Bootstrap install. Use **Deploy** only to add models on top of an existing
llm-d router / InferencePool. Topology empty-state text:
*“Use Bootstrap to install platform + first model, or Deploy if infra already exists.”*

### Verify from the CLI

```bash
kubectl -n llm-d get pods,svc,inferencepools
kubectl -n llm-d-monitoring get pods   # if observability was installed
curl -sS http://127.0.0.1:8080/api/namespaces/llm-d/health
```

---

## Alternative: build and load a local GUI image

Use this only when GHCR is unreachable or you are developing the GUI itself.
See also [lab-rebuild.md](lab-rebuild.md) for the Jetson/Pi lab host.

```bash
git clone https://github.com/davidgs/llm-d-gui.git && cd llm-d-gui
docker build -t ghcr.io/davidgs/llm-d-gui:latest .

# Push to a registry your cluster can pull, OR for single-node k3s:
#   docker save ghcr.io/davidgs/llm-d-gui:latest | sudo k3s ctr images import -

# Lab overlay: imagePullPolicy Never (node-local image)
kubectl apply -k manifests/kustomize/overlays/lab-local-image/
```

## RBAC personas

| Persona | Manifest | Capabilities |
|---------|----------|--------------|
| GUI ServiceAccount | `manifests/kustomize/base/deployment.yaml` | Day-2 + Bootstrap (cluster-scoped) |
| Platform admin (human) | `manifests/rbac/roles.yaml` + ClusterRole `llm-d-gui-platform-admin` | Full Bootstrap / CRD / Helm |
| Model owner | `llm-d-model-owner` Role in `llm-d` | Deploy/view models, limited routing |

Bootstrap mutations are SAR-checked when auth is enabled.

## Day-2

- **Settings** — HF token; discover and live-apply Prometheus / Grafana URLs
- **Topology** — fleet map across inference + monitoring namespaces
- **Playground** — set `GATEWAY_ENDPOINT` or rely on discovery
- **Routing / Models / Benchmarks** — existing pages

## Troubleshooting

| Symptom | Check |
|---------|--------|
| Topology `not_installed` | Expected until Bootstrap completes — open **Bootstrap** → Install Platform |
| Bootstrap `cannot create resource "namespaces"` | **Cluster-admin path:** re-apply `manifests/kustomize/base/`, or pre-create `kubectl create ns llm-d llm-d-monitoring`. **OpenShift project-admin:** use `overlays/openshift-project` with `BOOTSTRAP_SINGLE_NAMESPACE=true` (image must include that support) and Bootstrap into the existing project only. |
| Bootstrap `attempting to grant RBAC permissions not currently held` | GUI ClusterRole needs `escalate` + `bind` on `roles`/`clusterroles` (and matching resource coverage). Re-apply `manifests/kustomize/base/`. Escape hatch: `kubectl apply -f manifests/rbac/roles.yaml` (platform-admin `*`). |
| Bootstrap `cannot get resource "prometheusrules"` / monitoring.coreos.com forbidden | GUI ClusterRole must cover all `monitoring.coreos.com` resources (`*`). Re-apply `manifests/kustomize/base/` (or lab-local-image overlay) |
| EPP CrashLoop / `cannot list inferencepools` as `llm-d-infra-epp` | Role `llm-d-infra-epp-non-sa` missing (failed mid-Helm). Re-apply GUI ClusterRole, then `helm -n llm-d upgrade …` or recreate that Role/RoleBinding from `helm get manifest`, delete the EPP pod |
| Bootstrap other `forbidden` | Re-apply base ClusterRole, or apply `manifests/rbac/roles.yaml` (binds platform-admin to the GUI SA) |
| `ImagePullBackOff` on GUI | Package public? `docker pull ghcr.io/davidgs/llm-d-gui:latest`. Private → `ghcr-pull` + `imagePullSecrets` |
| Preflight: Gateway API missing | Normal before first install; Bootstrap `gateway-crds` step installs them |
| GPUs present but not allocatable | Bootstrap `gpu-plugin` step, or install NVIDIA device plugin manually |
| Model servers stay idle | Node labeled `llm-d.ai/role=model-server`? Model-servers option enabled? |
| KPIs / Prom / Grafana banners | **Settings** → Discover / Save, or observability overlay after Bootstrap |
| Missing HF token banner | **Settings** → Hugging Face token (or paste during Bootstrap) |
| Playground fails | Gateway Service / NodePort / Ingress URL in `GATEWAY_ENDPOINT` |
| Auth errors in UI | Ingress must send `X-Forwarded-User`, or set `APP_DISABLE_AUTH=true` for lab |
