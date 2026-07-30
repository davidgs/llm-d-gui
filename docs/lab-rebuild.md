# Lab rebuild (reference)

Tear down and rebuild a **lab** llm-d cluster (for example `llm-d-host` /
Jetson) using the enterprise Bootstrap path instead of one-off SSH scripts.

> Lab only. Production clusters should follow [deploy-enterprise.md](deploy-enterprise.md)
> and change-control practices — do not blindly delete namespaces.

## 1. Decommission (destructive)

On a cluster you own and are willing to wipe:

```bash
export KUBECONFIG="${KUBECONFIG:-$HOME/.kube/config}"

# Stop GUI process if running out-of-cluster on the host
# pkill -f llm-d-gui || true

# Remove model / infra Helm releases in llm-d (names vary)
helm -n llm-d list
# helm -n llm-d uninstall <release> ...

# Monitoring stack (example release name from kube-prometheus-stack)
helm -n llm-d-monitoring list
# helm -n llm-d-monitoring uninstall llmd || true

kubectl delete namespace llm-d --wait=false || true
kubectl delete namespace llm-d-monitoring --wait=false || true
# Keep nvidia-device-plugin if you still need GPU scheduling for other apps:
# kubectl delete namespace nvidia-device-plugin --wait=false || true

# Optional: remove Gateway / GAIE CRDs only if nothing else needs them
# kubectl get crd | grep -E 'gateway.networking|inference.networking'
```

Leave the **Kubernetes control plane** and node membership intact.

## 2. Reinstall llm-d-gui

**Out-of-cluster on the lab host (recommended for Jetson/Pi labs):**

Prefer this when you do not want to pull from GHCR, or before the first
`publish` workflow has run / the package is public.

```bash
cd /root/llm-d-gui   # or your clone
bash scripts/start-gui.sh
# http://llm-d-host.local:8080
# Builds web/dist if missing, then starts one Go process that serves API + SPA.
```

**In-cluster** from the published image — full steps (visibility, pull secret,
verify) are in [deploy-enterprise.md](deploy-enterprise.md):

```bash
# From GHCR (multi-arch includes arm64); no local docker build required:
kubectl apply -k 'https://github.com/davidgs/llm-d-gui/manifests/kustomize/base?ref=main'
# or from a checkout: kubectl apply -k manifests/kustomize/base/

# Or build/import locally when GHCR is unreachable:
# docker build -t ghcr.io/davidgs/llm-d-gui:latest .
# docker save ghcr.io/davidgs/llm-d-gui:latest | sudo k3s ctr images import -
# kubectl apply -k manifests/kustomize/overlays/lab-local-image/

kubectl -n llm-d-gui get svc llm-d-gui
# open http://<node-ip-or-hostname>:30808  (default NodePort)
```

## 3. Bootstrap from the UI (or API)

1. Open Bootstrap → Run preflight.  
2. Target namespace `llm-d`, enable observability if desired, paste HF token if needed.  
3. Set **Helm values profile**:
   - **Lab Jetson** for real vLLM on GPU nodes (this lab’s default), **or**
   - **CPU Simulator** if you want `llm-d-inference-sim` with no GPUs (Kind/dev only).  
   Optionally set infra values path to `/root/llm-d-router-values.yaml` (must be under
   `HELM_VALUES_DIRS`, which includes `/root` by default).  
4. Plan → Install; wait for all steps Ready.  

Default infra chart is **OCI** `oci://ghcr.io/llm-d/charts/llm-d-router-standalone` (v0.9.0).
If you prefer to apply lab values out of band after Bootstrap:

```bash
helm -n llm-d upgrade --install llm-d-router \
  oci://ghcr.io/llm-d/charts/llm-d-router-standalone --version v0.9.0 \
  -f /root/llm-d-router-values.yaml
kubectl -n llm-d patch svc llm-d-router-epp -p '{"spec":{"type":"NodePort"}}'

# Jetson Orin Nano (~8GB): use Qwen/Qwen3-0.6B (or smaller). Qwen2.5-1.5B OOMs.
# Keep --gpu-memory-utilization around 0.45 and memory requests ≤4Gi.
# Apply only one model-server manifest — not both — or you get duplicate ReplicaSets.
kubectl apply -f /root/vllm-jetson.yaml
```

5. With **Lab Jetson**, Bootstrap creates **vLLM model servers** on nodes labeled
   `llm-d.ai/role=model-server` (default model `Qwen/Qwen3-0.6B`). With **CPU
   Simulator**, it deploys `inference-sim` instead (no GPU labels / no HF token).
   Helm “first model” presets are optional and meant for enterprise GPUs.

> **Bootstrap installs platform + model servers** (when enabled): CRDs, router/EPP,
> optional observability, HF secret (if provided), and either vLLM per model-server
> node or a single inference-sim Deployment. On Jetson labs, observability is
> pinned away from nodes labeled `llm-d.ai/role=model-server`.


## 4. Verify

```bash
kubectl -n llm-d get pods,svc,inferencepools
kubectl -n llm-d-monitoring get pods   # if observability installed
curl -sS http://127.0.0.1:8080/api/namespaces/llm-d/health
```

If you skipped HF token or observability wiring during Bootstrap, open **Settings**
in the GUI: paste the HF token and Discover/Save Prometheus + Grafana (live apply).

Topology should show router / model servers / model; Playground works once
`GATEWAY_ENDPOINT` points at your gateway Service.
