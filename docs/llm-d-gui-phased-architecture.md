# llm-d-gui Phased Architecture Plan

Builds on [docs/llm-d-gui-feasibility.md](llm-d-gui-feasibility.md). Target stack: **Go backend** (client-go, helm-sdk) + **React SPA**, deployed as a single in-cluster service with optional OIDC proxy.

**Phase 1 assumption:** `llm-d-infra` is already installed; GUI manages model lifecycle and observability.
**Deployment target:** [llm-d-incubation/llm-d-modelservice](https://github.com/llm-d-incubation/llm-d-modelservice) Helm chart (not legacy `llm-d-deployer`).

Living current-state docs: [architecture.md](architecture.md), [observability.md](observability.md), [README.md](../README.md).

## Implementation status (current)

| Area | Status | Notes |
|------|--------|-------|
| Phase 1 scaffold + presets + models + playground | **Done** | Home page is **Topology** (replaces early “Cluster Overview”) |
| Health + Grafana deep links + Prom KPIs | **Done** | `GET …/metrics`, health bar, Topology panel |
| Topology fleet map / multi-ns graph | **Done** | `internal/topology`; layout persistence in browser |
| Phase 2 APIs (bootstrap, routing, pools, autoscaling, EPP, validate) | **Done (API)** | UI pages exist; polish varies |
| Phase 3 APIs (clusters, benchmarks, drift) + YAML Studio | **Done (API / basic UI)** | Multi-cluster and benchmarks usable; advanced EPP editor still thin |
| Auth / RBAC templates | **Partial** | `APP_DISABLE_AUTH`, SAR path, `manifests/rbac/roles.yaml` |
| In-cluster OIDC proxy | **Not required for current host** | Optional production layer |

The sections below remain the design plan. Feature maps and task checklists are
annotated where the product diverged (notably Topology vs Overview).

---

## System Architecture (All Phases)

```mermaid
flowchart TB
    subgraph client [Browser]
        SPA[React SPA]
    end

    subgraph gui [llm-d-gui Pod]
        API[Go REST API]
        SSE[SSE Watch Hub]
        PresetEngine[Preset Engine]
        HelmExec[Helm SDK]
        K8sClient[client-go]
        PromClient[Prometheus Client]
    end

    subgraph auth [Auth Layer]
        Proxy[oauth2-proxy or OIDC ingress]
    end

    subgraph cluster [Kubernetes]
        Infra[llm-d-infra release]
        ModelHelm[llm-d-modelservice releases]
        GAIE[InferencePool + InferenceObjective]
        GW[Gateway + HTTPRoute]
        EPP[Router + EPP + vLLM pods]
        Metrics[Prometheus + Grafana]
    end

    SPA --> Proxy
    Proxy --> API
    SPA --> SSE
    API --> K8sClient
    API --> HelmExec
    API --> PresetEngine
    API --> PromClient
    SSE --> K8sClient
    HelmExec --> ModelHelm
    K8sClient --> GAIE
    K8sClient --> GW
    K8sClient --> EPP
    PromClient --> Metrics
    Infra --> GW
    ModelHelm --> EPP
```

### Recommended Repository Layout

```
llm-d-gui/
  cmd/server/main.go
  internal/
    api/              # HTTP handlers, middleware, SAR auth
    k8s/              # client-go wrappers, GVK registry, enrichment
    helm/             # helm-sdk install/upgrade/status
    presets/          # well-lit path → values.yaml mapper
    topology/         # multi-namespace fleet graph
    watch/            # shared K8s watches → SSE fan-out
    prom/             # Prometheus query helpers
    grafana/          # dashboard UID discovery
    bootstrap/ fleet/ benchmark/ drift/ validator/ auth/ config/
  web/                # React SPA (Vite)
    src/pages/        # Topology (home), Models, Deploy, Routing, …
    src/services/
    src/components/   # ClusterHealthBar, ObservabilityPanel, …
  presets/            # versioned preset bundles (JSON/YAML)
  manifests/          # Kustomize + observability PodMonitors
  scripts/            # start-gui.sh (host / local process helper)
  docs/
    architecture.md   # living current-state architecture
    observability.md
    testing.md        # unit tests + GitHub Actions
    remote-host.md
    llm-d-gui-feasibility.md
    llm-d-gui-phased-architecture.md  # this plan
```

### Cross-Cutting Architectural Decisions

| Concern | Solution | Rationale |
|---------|----------|-----------|
| **No llm-d management API** | Thin BFF over K8s + Helm (KServe pattern) | All state is declarative; avoid duplicating controller logic |
| **Preset abstraction** | `presets/` bundles map UI choices → Helm values + optional CR manifests | Hides YAML surface; version presets independently of UI |
| **API version drift** | GVK registry with version detection (`InferenceModel` vs `InferenceObjective`) | GAIE and llm-d APIs are evolving |
| **Auth** | SubjectAccessReview before mutations; optional OIDC header passthrough | K8s-native RBAC; no custom user DB |
| **Real-time status** | Shared K8s watch per `(namespace, GVK)` → SSE to browsers | Model pulls and pod startup take minutes |
| **Long operations** | Async job records + watch underlying Jobs/Pods | Helm install is synchronous but model download is not |
| **Validation** | Server-side preset validator before Helm upgrade | Fail fast on HF token, port mismatch, incompatible P/D config |
| **Observability** | Grafana deep links + curated Prometheus KPIs in health bar / Topology; topology edges for monitoring stack | Reuse llm-d dashboards; avoid full Grafana embed |

---

## Phase 1: Model Operations Console

**Goal:** Deliver day-2 value assuming `llm-d-infra` is installed. Users deploy models from presets, monitor health, test inference, and link to Grafana.

**Out of scope:** Cluster bootstrap, traffic splitting, autoscaling config, advanced EPP tuning.

### Phase 1 Feature Map

| UI View | User actions | Backend integration |
|---------|-------------|---------------------|
| **Topology** (shipped; replaces Overview) | Fleet map + full graph across inference + related monitoring namespaces; drag layout (persisted) | `GET /api/namespaces/{ns}/topology`; health + Prom KPIs |
| **Model Catalog** | Browse presets (hardware + well-lit path) | Static preset registry in `presets/v1/` |
| **Deploy Model** | Form: model URI, HF secret, accelerator, replicas, P/D toggle | `PresetEngine` → Helm values → `helm upgrade --install` |
| **Model List** | List deployed models, filter by status | Helm releases labeled `app.kubernetes.io/managed-by=llm-d-gui` + underlying Deployments/Pods |
| **Model Detail** | Replicas, conditions, events, pod logs, YAML | K8s enrichment: Helm release → Deployments → Pods → Events |
| **Inference Playground** | Send chat/completions to gateway endpoint | Proxy or direct-link to Gateway OpenAI endpoint (configurable) |
| **Metrics** | Open Grafana dashboards; curated Prom KPIs in header / Topology | `/api/config` + `GET …/metrics` |

### Phase 1 Data Model

Primary write path is **Helm release** (not CRD):

```yaml
# Generated by preset engine for llm-d-modelservice
modelArtifacts:
  name: Qwen/Qwen3-32B
  uri: hf://Qwen/Qwen3-32B
  authSecretName: llm-d-hf-token
  size: 80Gi
accelerator:
  type: nvidia
decode:
  create: true
  replicas: 2
prefill:
  create: false   # standalone preset
routing:
  servicePort: 8000
  parentRefs:
    - name: llm-d-gateway   # from infra
```

Read path aggregates:

```mermaid
flowchart LR
    HelmRelease[Helm Release] --> Deployments
    Deployments --> Pods
    Pods --> Events
    InferencePool[InferencePool] --> EPPPods[EPP Pods]
    Gateway[Gateway] --> HTTPRoute
    HTTPRoute --> InferencePool
```

### Phase 1 API Design

Namespace-scoped REST (mirrors KServe):

```
GET  /api/config                          # namespaces, Grafana URLs, gateway endpoint
GET  /api/namespaces/{ns}/health          # infra component summary
GET  /api/namespaces/{ns}/metrics         # curated Prom KPIs + Grafana links
GET  /api/namespaces/{ns}/topology        # multi-namespace fleet graph
GET  /api/namespaces/{ns}/models          # list Helm releases + aggregated status
GET  /api/namespaces/{ns}/models/{name}   # detail + enrichment
POST /api/namespaces/{ns}/models          # deploy from preset (async)
DELETE /api/namespaces/{ns}/models/{name} # helm uninstall
GET  /api/namespaces/{ns}/models/{name}/events
GET  /api/namespaces/{ns}/models/{name}/pods/{pod}/logs
GET  /api/namespaces/{ns}/pools           # InferencePool list (read-only)
GET  /api/namespaces/{ns}/routing         # InferenceObjective list (read-only)
POST /api/namespaces/{ns}/inference/test  # playground proxy (optional)

SSE:
GET  /api/sse/namespaces/{ns}/models
GET  /api/sse/namespaces/{ns}/models/{name}
```

### Phase 1 Preset Engine

Initial preset catalog (3–5 presets, expandable):

| Preset ID | Well-lit path | Key values |
|-----------|--------------|------------|
| `optimized-baseline-nvidia` | `optimized-baseline` | prefix-cache + load-aware EPP env vars |
| `standalone-gpu` | basic single-pool | decode only, no prefill |
| `pd-disaggregation-nvidia` | `pd-disaggregation` | prefill + decode + NIXL proxy |
| `cpu-sim` | sim preset | no GPU, for dev/test |

Preset bundle structure:

```
presets/v1/
  optimized-baseline-nvidia/
    manifest.json       # UI metadata (label, description, required secrets)
    values.yaml         # llm-d-modelservice overrides
    validation.json     # JSON Schema constraints for form fields
```

Source values from [llm-d-benchmark config/scenarios/guides/](https://github.com/llm-d/llm-d-benchmark/tree/main/config/scenarios/guides) where possible; pin chart versions in `presets/v1/versions.yaml`.

### Phase 1 Architectural Considerations and Solutions

**1. Detecting "is llm-d installed?"**
- *Problem:* GUI must fail gracefully if infra is missing.
- *Solution:* Health check probes for: Gateway CR with expected label, router Deployment, GAIE CRDs installed, HF token Secret (optional warning).
- *Endpoint:* `GET /api/namespaces/{ns}/health` returns `ready | degraded | not_installed` with component checklist.

**2. Helm release as source of truth vs CRDs**
- *Problem:* Modular path uses Helm, not `ModelService` CR.
- *Solution:* Tag all GUI-managed releases with labels/annotations (`llm-d.ai/managed-by=llm-d-gui`, `llm-d.ai/preset-id`). Store user metadata in Helm release notes or a companion ConfigMap.
- *Future:* If CRD path returns, add adapter interface (`ModelBackend`) with Helm and CRD implementations.

**3. Status during long model downloads**
- *Problem:* Helm returns success before pods are Ready.
- *Solution:* Post-install, track `Pending`/`Init` pods and model-download Jobs; expose phased status: `Installing → Downloading → Starting → Ready → Degraded`.
- *Implementation:* SSE watch on Pods + Jobs; map pod conditions to UI phases.

**4. Inference playground security**
- *Problem:* Browser cannot call cluster-internal Gateway directly.
- *Solution (Phase 1):* Backend inference proxy with request size limits, rate limiting, and SAR check (`create` on `pods/log` or custom verb). Config exposes gateway URL to backend only.
- *Alternative:* Document `kubectl port-forward` flow with direct browser call (simpler, less integrated).

**5. Grafana integration**
- *Problem:* llm-d ships dashboard JSON, not embeddable UI.
- *Solution:* `/api/config` returns `grafanaBaseUrl` + dashboard permalinks (UID discovery via Grafana API). Curated Prometheus KPIs via `/api/namespaces/{ns}/metrics`. Avoid iframe auth complexity.

**6. Auth/RBAC**
- *ClusterRole for GUI SA:* `subjectaccessreviews/create`, Helm release CRUD in allowed namespaces, read/write on Deployments/Pods/Events/Logs, read on `inference.networking.k8s.io` resources.
- *User auth:* SAR before `POST/DELETE`; list/get enforced by K8s RBAC on impersonation or SA (standalone mode uses SA; production uses OIDC + user impersonation header).

### Phase 1 Deliverables

- Go API server with Helm deploy, K8s enrichment, SSE watches
- React UI: topology (home), catalog, deploy wizard, model list/detail, playground
- 3–5 presets for NVIDIA standalone + optimized baseline (+ wide-ep-lws, cpu-sim)
- Kustomize manifests for in-cluster deployment
- `docs/architecture.md` with API reference
- Prometheus KPIs + Grafana deep links

### Phase 1 Success Criteria

- Deploy `Qwen/Qwen3-32B` from preset in under 5 form fields (+ HF secret)
- Live status updates without page refresh during 10+ minute model pull
- Successful inference test from playground against gateway endpoint
- Non-admin user with namespace RoleBinding can deploy/view but not delete cluster infra

### Phase 1 Implementation Tasks

- [x] Scaffold Go API server + React SPA + Kustomize manifests (`cmd/server`, `internal/`, `web/`, `manifests/`)
- [x] Implement K8s client wrappers, Helm SDK deploy/status, health probe for `llm-d-infra`
- [x] Build preset engine with 3–5 `llm-d-modelservice` bundles (optimized-baseline, standalone-gpu, pd-disaggregation)
- [x] Implement Phase 1 REST API + SSE watch hub for models, pods, and events
- [x] Build React views: topology (fleet map), model catalog/deploy, model detail, inference playground, Grafana + Prom KPIs
- [x] Add SAR auth, ClusterRole templates, namespace allowlist, `APP_DISABLE_AUTH` dev mode

---

## Phase 2: Routing, Disaggregation, Autoscaling, Bootstrap

**Goal:** Expand from model console to platform management — routing policies, P/D configuration, autoscaling, and optional cluster bootstrap wizard.

### Phase 2 Feature Map

| UI View | User actions | Backend integration |
|---------|-------------|---------------------|
| **Bootstrap Wizard** | Install `llm-d-infra`, prerequisites, HF token, storage class | Helmfile/SDK for infra chart; preflight checks |
| **Routing Manager** | Create/edit `InferenceObjective`, `InferenceModelRewrite` | K8s CRUD on `inference.networking.k8s.io` + `llm-d.ai/v1alpha2` |
| **Traffic Split UI** | Canary weights, model rollouts | `InferenceModelRewrite.spec.rules[].targets` |
| **P/D Config** | Enable/configure prefill pool, NIXL connector, ports | Helm values: `prefill.create`, `routing.proxy`, port alignment validation |
| **Pool Manager** | View/edit `InferencePool` selectors, EPP ref | CRUD with validation against pod labels |
| **Autoscaling** | Configure WVA, HPA, KEDA on EPP saturation | Helm values for `autoscaling`, `wva.*`, `eppKedaSaturation` |
| **EPP Presets** | Select scheduler profile (prefix-cache, load-aware, flow-control) | `EndpointPickerConfig` ConfigMap from preset or form |
| **Advanced Deploy** | Parallelism (TP/DP), multinode toggle, container overrides | Extended deploy form + `multinode` LWS path |

### Phase 2 Architecture Additions

```mermaid
flowchart TB
    subgraph phase2 [Phase 2 Additions]
        Bootstrap[Bootstrap Service]
        RoutingCRUD[Routing CRUD]
        AutoscaleConfig[Autoscale Config]
        EPPPresets[EPP Preset Manager]
        Validator[Cross-resource Validator]
    end

    Bootstrap --> HelmInfra[llm-d-infra Helm]
    RoutingCRUD --> InferenceObjective
    RoutingCRUD --> InferenceModelRewrite
    RoutingCRUD --> HTTPRoute
    AutoscaleConfig --> WVA[VariantAutoscaling]
    AutoscaleConfig --> HPA
    EPPPresets --> EPPConfigMap[EndpointPickerConfig CM]
    Validator --> RoutingCRUD
    Validator --> AutoscaleConfig
```

### Phase 2 API Additions

```
# Bootstrap (cluster-admin only)
POST /api/bootstrap/preflight          # check CRDs, nodes, GPU, storage classes
POST /api/bootstrap/install            # llm-d-infra helm install (async job)
GET  /api/bootstrap/status

# Routing
GET/POST/PUT/DELETE /api/namespaces/{ns}/objectives
GET/POST/PUT/DELETE /api/namespaces/{ns}/rewrites
GET  /api/namespaces/{ns}/httproutes

# Pools
GET/PUT  /api/namespaces/{ns}/pools/{name}

# Autoscaling
GET/PUT  /api/namespaces/{ns}/models/{name}/autoscaling

# EPP
GET  /api/namespaces/{ns}/epp/config
PUT  /api/namespaces/{ns}/epp/config   # apply preset or custom ConfigMap

# Batch deploy (model + pool + route + objective)
POST /api/namespaces/{ns}/llm-d-resources
```

### Phase 2 Architectural Considerations and Solutions

**1. Bootstrap wizard safety**
- *Problem:* Infra install requires cluster-admin; can break existing gateways.
- *Solution:* Multi-step wizard with read-only preflight (CRD presence, existing GatewayClasses, GPU node labels, default StorageClass). Dry-run Helm (`helm install --dry-run`) before apply. Require explicit confirmation for cluster-scoped resources.
- *Idempotency:* Use `helm upgrade --install` with locked chart versions; store install manifest in `llm-d-gui` ConfigMap for drift detection.

**2. InferenceModel → InferenceObjective migration**
- *Problem:* Clusters may have different GAIE API versions.
- *Solution:* Discovery on startup: `kubectl api-resources` equivalent via client-go. GVK registry selects correct version. UI shows unified "Routing Policy" abstraction; adapter layer maps to correct CRD.

**3. Port alignment validation (P/D)**
- *Problem:* `routing.servicePort`, `InferencePool.targetPorts`, and vLLM `--port` must match.
- *Solution:* `CrossResourceValidator` runs on deploy and routing save; returns structured errors: `"servicePort 8000 does not match InferencePool targetPort 8200"`.

**4. Traffic split conflicts**
- *Problem:* Overlapping `InferenceModelRewrite` rules rejected by controller.
- *Solution:* Before apply, surface `status.conditions` from existing rewrites; pre-validate rule overlap server-side where schema allows; show controller error messages inline.

**5. Autoscaling UX**
- *Problem:* WVA, HPA, and KEDA have different config surfaces.
- *Solution:* Tiered UI — "Simple" (target replicas min/max, CPU/GPU threshold) maps to HPA; "SLO-aware" exposes WVA `tpot`/`ttft` targets from [llm-d-benchmark defaults.yaml `wva` section](https://github.com/llm-d/llm-d-benchmark/blob/main/config/templates/values/defaults.yaml); "Advanced" shows raw YAML.

**6. EPP configuration without overwhelming users**
- *Problem:* `EndpointPickerConfig` plugin graph is complex.
- *Solution:* Preset-only in standard UI (optimized-baseline, precise-prefix-cache, flow-control); full YAML editor behind "Advanced" tab. Never expose raw plugin graph in default flow.

**7. Multinode / LWS**
- *Problem:* `multinode: true` requires LeaderWorkerSet operator.
- *Solution:* Preflight check for LWS CRD; deploy form disables multinode with explanation if missing. Link to `wide-ep-lws` guide docs.

**8. Two personas, two RBAC profiles**

| Persona | Phase 2 permissions |
|---------|-------------------|
| **Platform admin** | Bootstrap, pool CRUD, EPP config, Gateway |
| **Model owner** | Deploy models, routing objectives for owned models, autoscaling for owned releases |

Implement via K8s Roles — GUI SAR enforces per-request; document Role templates in `manifests/rbac/`.

### Phase 2 Deliverables

- Bootstrap wizard (infra install + preflight)
- Routing manager (objectives, rewrites, HTTPRoute status)
- P/D and autoscaling forms integrated into deploy + detail views
- EPP preset selector
- Batch resource create endpoint
- RBAC manifest templates for admin vs model-owner roles

### Phase 2 Success Criteria

- Fresh cluster bootstrap from GUI (with documented prerequisites)
- Canary traffic split between two model versions on same pool
- P/D deployment with validated port alignment and healthy prefill + decode pools
- HPA or WVA config applied and visible in model detail

### Phase 2 Implementation Tasks

- [x] Build bootstrap wizard with preflight checks and `llm-d-infra` Helm install (API + basic UI)
- [x] Add `InferenceObjective`/`InferenceModelRewrite` CRUD APIs; Routing page + validator endpoint
- [~] Extend deploy/detail forms for P/D, parallelism, WVA/HPA/KEDA autoscaling (APIs present; UI coverage partial)
- [~] Add EPP config get/put, batch resource create, admin vs model-owner RBAC templates (partial polish)

---

## Phase 3: Multi-Cluster, Advanced Tuning, Benchmarks

**Goal:** Enterprise-grade operations — multi-cluster visibility, deep scheduler tuning, multimodal/wide-EP paths, and integrated benchmarking.

### Phase 3 Feature Map

| UI View | User actions | Backend integration |
|---------|-------------|---------------------|
| **Cluster Selector** | Switch between registered clusters | Multi-cluster config via kubeconfig contexts or fleet credentials |
| **Imported Pools** | View `InferencePoolImport` status | Read-only; controller-managed CRs |
| **Advanced EPP Editor** | Full plugin graph, flow control bands | Direct `EndpointPickerConfig` edit with schema validation |
| **Wide EP / Multimodal** | Deploy MoE multi-node, multimodal routing presets | `wide-ep-lws`, `multimodal-serving` preset bundles |
| **DRA Accelerators** | Dynamic Resource Allocation claims | `accelerator.dra`, `resourceClaimTemplates` in values |
| **Benchmark Runner** | Configure and launch llm-d-benchmark runs | Integration with [llm-d-benchmark](https://github.com/llm-d/llm-d-benchmark) CLI or Job CR |
| **YAML Studio** | Full values/CR editor with diff | Monaco editor + server-side dry-run validation |
| **Audit / Drift** | Compare live state vs last-applied preset | Helm release values vs `presets/` snapshot |

### Phase 3 Architecture Additions

```mermaid
flowchart TB
    subgraph phase3 [Phase 3 Additions]
        FleetMgr[Fleet Manager]
        BenchRunner[Benchmark Runner]
        DriftDetector[Drift Detector]
        AdvEPP[Advanced EPP Editor]
    end

    subgraph clusters [Registered Clusters]
        C1[Cluster A]
        C2[Cluster B]
    end

    FleetMgr --> C1
    FleetMgr --> C2
    C2 --> PoolImport[InferencePoolImport]
    BenchRunner --> BenchJob[K8s Job llm-d-benchmark]
    DriftDetector --> HelmHistory[Helm release history]
    AdvEPP --> EPPConfigMap
```

### Phase 3 API Additions

```
# Multi-cluster
GET  /api/clusters
POST /api/clusters                     # register kubeconfig context
GET  /api/clusters/{id}/namespaces/{ns}/...  # all Phase 1/2 routes scoped

# Imported pools (read-only)
GET  /api/clusters/{id}/namespaces/{ns}/pool-imports

# Benchmarks
POST /api/clusters/{id}/namespaces/{ns}/benchmarks
GET  /api/clusters/{id}/namespaces/{ns}/benchmarks/{id}
GET  /api/clusters/{id}/namespaces/{ns}/benchmarks/{id}/results

# Drift
GET  /api/clusters/{id}/namespaces/{ns}/models/{name}/drift

# Dry-run
POST /api/clusters/{id}/namespaces/{ns}/validate
```

### Phase 3 Architectural Considerations and Solutions

**1. Multi-cluster credential management**
- *Problem:* Storing kubeconfigs in GUI is a security risk.
- *Solution (recommended):* One GUI deployment per cluster (simplest, matches Phase 1/2). *Alternative:* Fleet mode with short-lived tokens via OIDC + delegated auth; kubeconfigs stored in K8s Secrets with encryption at rest; never expose credentials to browser.
- *InferencePoolImport:* Read-only dashboard showing imported pool status and parent Gateway attachment — no user write path.

**2. Benchmark integration**
- *Problem:* Benchmarks are CLI-driven and long-running.
- *Solution:* GUI creates a K8s Job from benchmark scenario spec ([`config/specification/guides/`](https://github.com/llm-d/llm-d-benchmark/tree/main/config/specification/guides)); streams Job logs via SSE; parses result artifacts from PVC/ConfigMap on completion. Show comparative charts (TTFT, TPOT, throughput) in UI.

**3. Advanced EPP editing risks**
- *Problem:* Invalid plugin graph can break all routing.
- *Solution:* Schema validation against llm-d `EndpointPickerConfig` spec; dry-run apply; require admin role; offer rollback to last-known-good ConfigMap (store revisions in annotation).

**4. Preset catalog at scale**
- *Problem:* Maintaining presets manually becomes brittle.
- *Solution:* Consume machine-readable `guide.yaml` from [llm-d PR #1988](https://github.com/llm-d/llm-d/pull/1988) when available; until then, CI job syncs from `llm-d-benchmark/config/scenarios/guides/` into `presets/`.

**5. YAML escape hatch**
- *Problem:* Power users need full control.
- *Solution:* Monaco editor with syntax validation, server-side `helm template` dry-run, and diff view against current release values. Clearly label as "unsupported configuration" when deviating from presets.

**6. DRA and hardware diversity**
- *Problem:* DRA, TPU, Gaudi, AMD paths have different values shapes.
- *Solution:* Accelerator-specific preset families; preflight detects available device plugins/resource classes; hide incompatible presets.

### Phase 3 Deliverables

- Multi-cluster registration (or per-cluster deployment docs)
- Benchmark job launcher + results viewer
- Advanced EPP editor with revision history
- Wide-EP and multimodal preset bundles
- Drift detection and YAML studio
- Fleet RBAC and audit logging

### Phase 3 Success Criteria

- View imported remote pool status across two clusters
- Launch benchmark from UI and display results comparison
- Edit EPP flow-control config with rollback on failure
- Detect and display Helm values drift from preset

### Phase 3 Implementation Tasks

- [x] Add multi-cluster registration APIs + Clusters page; pool-imports read endpoint
- [x] Integrate benchmark Job launcher APIs + Benchmarks page (results viewer still basic)
- [~] YAML studio + drift detection + wide-EP preset present; advanced EPP editor / multimodal / DRA still thin

---

## Implementation Sequence

Phases 1–3 scaffolding and primary APIs are largely landed (see status table at
top). Remaining work is mostly UI polish, advanced EPP editing, multimodal/DRA
presets, and production OIDC hardening — not greenfield scaffolding.

Original planned order (for historical context):

```mermaid
gantt
    title llm-d-gui Implementation Order (original plan)
    dateFormat YYYY-MM-DD
    section Phase1
    ProjectScaffold           :p1a, 2026-01-01, 2w
    K8sHelmBackend            :p1b, after p1a, 3w
    PresetEngine              :p1c, after p1a, 2w
    ReactCoreViews            :p1d, after p1b, 3w
    SSEWatchHub               :p1e, after p1b, 2w
    Phase1Hardening           :p1f, after p1d, 2w
    section Phase2
    BootstrapWizard           :p2a, after p1f, 3w
    RoutingCRUD               :p2b, after p1f, 3w
    PDAutoscaleForms          :p2c, after p2b, 3w
    EPPRBAC                   :p2d, after p2a, 2w
    section Phase3
    MultiCluster              :p3a, after p2d, 4w
    BenchmarkIntegration      :p3b, after p2d, 3w
    AdvancedEPP_YAMLStudio    :p3c, after p3a, 4w
```

---

## Key Risks and Mitigations

| Risk | Phase | Mitigation |
|------|-------|------------|
| llm-d API churn | All | Preset abstraction + GVK registry; pin chart versions |
| Helm chart values schema changes | 1–2 | JSON Schema per preset version; CI test `helm template` |
| Auth complexity in production | 1–2 | Start with SA-based standalone; add OIDC in Phase 2 |
| Playground abuse / cost | 1 | Rate limits, token auth, request size caps |
| Bootstrap failures mid-install | 2 | Idempotent Helm; preflight; rollback docs |
| Multi-cluster credential exposure | 3 | Prefer per-cluster deployment; audit logging |

---

## Tech Stack Summary

| Layer | Choice |
|-------|--------|
| Backend | Go 1.22+, `client-go`, `helm.sh/helm/v3` |
| Frontend | React 18 + Vite + TypeScript, TanStack Query, Tailwind |
| Real-time | SSE (Go `http.Flusher` + shared watch hub) |
| Auth | SAR + optional oauth2-proxy; `APP_DISABLE_AUTH` for dev |
| Packaging | Kustomize base + overlay; single Deployment |
| Presets | Versioned YAML/JSON in `presets/v1/` |
