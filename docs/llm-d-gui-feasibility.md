# Building a Web Frontend for llm-d Cluster Management

> **Historical document.** This feasibility study predates the implementation.
> The project now lives in this repository. For current behavior, see
> [README.md](../README.md) and [architecture.md](architecture.md). For the
> phased plan and status, see [llm-d-gui-phased-architecture.md](llm-d-gui-phased-architecture.md).

## Summary

Yes — building a web frontend on top of llm-d is very feasible, and there was a
clear gap for one when this note was written. llm-d's Kubernetes-native design
gives solid APIs to build on; **llm-d-gui** is the greenfield console that grew
out of this analysis.

## Ecosystem context (at time of writing)

At the time of this study, llm-d was operated mainly through:

- **Helm charts** ([llm-d-deployer](https://github.com/llm-d/llm-d-deployer)) for the full stack
- **Shell scripts and guides** ([quickstart](https://llm-d.ai/docs/getting-started/quickstart), well-lit paths)
- **`kubectl`** for CRDs, deployments, and status
- **Grafana dashboards** for observability (not lifecycle management)

There is no first-party web UI for deploying or managing clusters in upstream
llm-d itself. Monitoring exists; intuitive deployment and day-2 operations do
not — which is the gap **llm-d-gui** addresses.


## What a GUI Could Manage

llm-d's architecture maps cleanly to UI concepts:

| Layer | What users care about | Underlying APIs |
|-------|----------------------|-----------------|
| **Cluster bootstrap** | Install prerequisites, gateway, router, Redis, monitoring | Helm releases, CRD installs |
| **Models** | Deploy Qwen, Llama, etc. on GPU/TPU/CPU | Deployments, LWS, `ModelService` |
| **Routing** | Model names, traffic splits, LoRA adapters | `InferenceModel`, HTTPRoutes |
| **Pools** | Prefill vs decode, variants, replicas | `InferencePool`, pod labels |
| **Performance patterns** | Disaggregation, prefix-cache routing, wide EP | Router/EPP config, well-lit path presets |
| **Autoscaling** | SLO-aware scaling, queue depth | WVA, HPA/KEDA |
| **Operations** | Health, logs, events, test inference | K8s status, Prometheus, OpenAI-compatible endpoint |

The [architecture docs](https://llm-d.ai/docs/architecture) describe Router, InferencePool, and Model Server as first-class concepts — exactly the kind of thing a UI should expose.

## Two Deployment Models to Support

A GUI needs to account for two overlapping paths in the ecosystem:

### 1. Guide-based deployment (llm-d repo)

Modular: Helm for router + Kustomize/manifests for model servers. Flexible, but expert-oriented.

### 2. Deployer-based deployment (llm-d-deployer)

Opinionated all-in-one Helm chart. Includes a `ModelService` CRD so users can declaratively deploy models:

```yaml
apiVersion: llm-d.ai/v1alpha1
kind: ModelService
metadata:
  name: my-model
spec:
  baseConfigMapRef:
    name: basic-gpu-with-nixl-and-redis-lookup-preset
  routing:
    modelName: Qwen/Qwen3-32B
  modelArtifacts:
    uri: pvc://models/qwen3-32b
  decode:
    replicas: 2
  prefill:
    replicas: 1
```

**Note:** The standalone `llm-d-model-service` operator is deprecated in favor of Helm-based `ModelService`, but the CRD pattern is still a strong backend for a GUI.

A good UI would hide this split and offer workflows like "Deploy optimized baseline on NVIDIA GPUs" that generate the right Helm values or CRs behind the scenes.

## Suggested Architecture

The most proven pattern is what [KServe's models-web-app](https://github.com/kserve/models-web-app) does: a thin web app over the Kubernetes API.

```mermaid
flowchart TB
    subgraph frontend [Web Frontend]
        UI[React/Vue/Svelte UI]
    end

    subgraph backend [Backend API]
        API[REST/GraphQL API]
        K8s[Kubernetes Client]
        Helm[Helm SDK]
        Prom[Prometheus Client]
    end

    subgraph cluster [Kubernetes Cluster]
        CRDs[InferencePool / InferenceModel / ModelService]
        Router[llm-d Router + EPP]
        vLLM[vLLM Model Servers]
        Metrics[Prometheus + Grafana]
    end

    UI --> API
    API --> K8s
    API --> Helm
    API --> Prom
    K8s --> CRDs
    K8s --> Router
    K8s --> vLLM
    Prom --> Metrics
```

### Backend Responsibilities

- **Read path**: List/watch CRDs, Helm releases, pod status, events, logs
- **Write path**: Create/update `ModelService`, `InferenceModel`, `InferencePool`; trigger Helm installs/upgrades
- **Abstraction layer**: Map UI choices ("Qwen3-32B, 8 replicas, disaggregated") → well-lit path presets / values files
- **Auth/RBAC**: Respect Kubernetes RBAC; optionally integrate OIDC

### Frontend Views (Phased)

#### Phase 1 — Highest Value, Lowest Risk

- Cluster health overview (router, EPP, model pods, gateway)
- Model catalog: deploy from presets (hardware + well-lit path)
- Model detail: replicas, status, events, logs
- Test playground: send `/v1/completions` or `/v1/chat/completions`
- Link or embed existing Grafana dashboards

#### Phase 2

- Routing management (traffic splits, model rollouts, LoRA adapters)
- Disaggregated serving UI (prefill/decode pool config)
- Autoscaling configuration (WVA, HPA)
- Bootstrap wizard (prereqs, HF token, namespace, storage class)

#### Phase 3

- Multi-cluster / `InferencePoolImport`
- Advanced tuning (scheduler plugins, KV-cache policies)
- Benchmark runner integration

## Prior Art to Learn From

| Project | Relevance |
|---------|-----------|
| [KServe models-web-app](https://github.com/kserve/models-web-app) | CRD lifecycle UI over K8s API; closest analog |
| [KServe LLMInferenceService](https://kserve.github.io/website/docs/model-serving/generative-inference/llmisvc/llmisvc-overview) | Higher-level CRD built on llm-d patterns; no dedicated UI yet |
| Grafana llm-d dashboards | Metrics only; import via `load-llm-d-dashboards.sh` |
| OpenShift Console / Headlamp | Generic K8s CRD viewers; could be extended with llm-d-specific forms |

KServe is instructive: they have a web app for `InferenceService`, but the newer `LLMInferenceService` (llm-d-based) is still YAML/CLI-first. That is the gap your project could fill.

## Main Challenges

1. **Configuration surface area** — Many Helm values, hardware variants, and well-lit paths. The UI must expose presets, not raw YAML, with an "advanced" escape hatch.

2. **Evolving APIs** — The `ModelService` operator → Helm chart migration shows the ecosystem is still stabilizing. Design for schema versioning and preset abstraction.

3. **Permissions** — Bootstrap needs cluster-admin; day-2 ops can be namespace-scoped. Plan for both personas (platform admin vs model owner).

4. **Validation** — Wrong GPU type, missing HF token, or incompatible disaggregation config should fail clearly in the UI before `helm install` runs.

5. **Long-running operations** — Model pulls and pod startup can take minutes. You will need progress indicators and watch-based status updates.

None of these are blockers; they are design constraints.

## Recommendation

**Start with a "model operations console," not a full cluster installer.**

A focused first version would:

1. Assume llm-d is already installed (or offer a simple "connect to cluster" flow)
2. Let users deploy models from well-lit path presets
3. Show live status of `ModelService` / `InferencePool` / pods
4. Provide a built-in inference test panel
5. Deep-link to Grafana for deep metrics

That delivers immediate value without reimplementing the entire `llmd-installer.sh` bootstrap flow on day one.

Bootstrap automation can come in phase 2 once the core CRUD and status views are solid.

## Bottom Line

A web frontend for llm-d is not only possible — it aligns well with how the project is structured. llm-d is already declarative, CRD-driven, and Helm-packaged. What is missing is a human-friendly layer on top of those primitives. Grafana covers observability; nothing covers deployment, routing, and lifecycle management in one place.

## Suggested Tech Stack

If you want to move forward, a sensible stack would be:

- **Frontend**: React or Svelte + a component library
- **Backend**: Go or Python service using the Kubernetes client-go / kubernetes Python client
- **Helm**: helm-sdk or subprocess calls to `helm upgrade --install`
- **Real-time updates**: Kubernetes watch APIs (same pattern as KServe's polling/watch model)
