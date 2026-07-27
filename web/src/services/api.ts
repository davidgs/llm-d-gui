/**
 * HTTP client for the llm-d GUI Go backend (JSON REST and SSE).
 */

/**
 * Resolves the API base URL for browser fetches.
 * Prefers `VITE_API_BASE`, then Vite-dev → `:8080/api`, else same-origin `/api`.
 */
function resolveApiBase(): string {
  const fromEnv = (import.meta as ImportMeta & { env?: Record<string, string> }).env?.VITE_API_BASE;
  if (fromEnv) return fromEnv.replace(/\/$/, '');
  // Vite dev server (:5173) → call Go API on :8080 directly (avoids proxy HTML fallbacks).
  if (typeof window !== 'undefined' && window.location.port === '5173') {
    return `${window.location.protocol}//${window.location.hostname}:8080/api`;
  }
  return '/api';
}

const API_BASE = resolveApiBase();

/**
 * JSON `fetch` helper with HTML-misroute detection and Error throwing on non-2xx.
 *
 * @typeParam T - Expected response body type
 * @param path - Path under the API base (e.g. `/config`)
 * @param options - Standard `fetch` init
 */
async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const url = `${API_BASE}${path}`;
  const res = await fetch(url, {
    headers: { 'Content-Type': 'application/json', ...options?.headers },
    ...options,
  });
  const contentType = res.headers.get('content-type') || '';
  const raw = await res.text();
  const looksHTML = /^\s*<!DOCTYPE|^\s*<html/i.test(raw);
  if (looksHTML || (contentType.includes('text/html') && !contentType.includes('json'))) {
    throw new Error(
      `API returned HTML instead of JSON for ${url} (status ${res.status}). ` +
        `Expected the Go backend on :8080.`,
    );
  }
  let data: any = {};
  if (raw) {
    try {
      data = JSON.parse(raw);
    } catch {
      throw new Error(`Invalid JSON from ${url} (status ${res.status}): ${raw.slice(0, 120)}`);
    }
  }
  if (!res.ok) {
    throw new Error(data.error || res.statusText || `HTTP ${res.status}`);
  }
  return data as T;
}

/** Runtime configuration returned by `GET /config`. */
export interface AppConfig {
  namespaces: string[];
  grafanaBaseUrl: string;
  gatewayEndpoint: string;
  prometheusUrl: string;
  prometheusEnabled?: boolean;
  observabilityEnabled?: boolean;
  disableAuth: boolean;
  grafanaDashboards: Record<string, string>;
}

/** Single time-series sample (Unix seconds, value). */
export interface MetricsSample {
  t: number;
  v: number;
}

/** Per-pod inference metrics from Prometheus. */
export interface PodKPI {
  pod: string;
  requestsRunning?: number;
  requestsWaiting?: number;
  kvCacheUsagePerc?: number;
}

/** Aggregated namespace metrics and optional per-pod breakdown. */
export interface NamespaceMetrics {
  enabled: boolean;
  status: string;
  message?: string;
  namespace: string;
  requestsRunning?: number;
  requestsWaiting?: number;
  kvCacheUsagePerc?: number;
  saturation: string;
  byPod?: PodKPI[];
  series?: {
    requestsRunning?: MetricsSample[];
    requestsWaiting?: MetricsSample[];
    kvCacheUsagePerc?: MetricsSample[];
  };
  queriedAt: string;
}

/** Metrics payload plus Grafana links for the observability panel. */
export interface NamespaceMetricsResponse {
  metrics: NamespaceMetrics;
  grafanaDashboards: Record<string, string>;
  grafanaBaseUrl?: string;
  prometheusUrl?: string;
}

/** Deploy wizard preset (well-lit path, GPU requirements, default model). */
export interface Preset {
  id: string;
  label: string;
  description: string;
  wellLitPath: string;
  accelerator: string;
  requiresGpu: boolean;
  requiresLws?: boolean;
  supportsPd: boolean;
  requiredSecrets: string[];
  defaultModel: string;
}

/** Summary row for a deployed model release in a namespace. */
export interface ModelSummary {
  name: string;
  namespace: string;
  presetId: string;
  modelName: string;
  status: string;
  replicas: number;
  ready: number;
  updatedAt: string;
}

/** Cluster component health for a namespace. */
export interface HealthReport {
  overall: string;
  namespace: string;
  components: { name: string; status: string; message?: string }[];
  checkedAt: string;
}

/** Body for `POST /namespaces/:ns/models` (Helm deploy). */
export interface DeployRequest {
  presetId: string;
  releaseName: string;
  modelName: string;
  modelUri: string;
  authSecretName?: string;
  modelSize?: string;
  decodeReplicas: number;
  prefillReplicas?: number;
  enablePrefill?: boolean;
  gatewayName?: string;
  tensorParallelism?: number;
  dataParallelism?: number;
  multinode?: boolean;
  autoscaling?: {
    enabled: boolean;
    minReplicas: number;
    maxReplicas: number;
  };
  valuesPath?: string;
  valuesYaml?: string;
  overrides?: Record<string, unknown>;
}

/** Node in the fleet / topology graph. */
export interface TopologyNode {
  id: string;
  kind: string;
  role?: string;
  name: string;
  namespace?: string;
  status?: string;
  model?: string;
  nodeName?: string;
  labels?: Record<string, string>;
  ready?: string;
  metadata?: Record<string, unknown>;
}

/** Directed edge between topology nodes. */
export interface TopologyEdge {
  id: string;
  source: string;
  target: string;
  type: string;
}

/** Full topology graph for the fleet map and related views. */
export interface TopologyGraph {
  namespace: string;
  namespaces?: string[];
  generatedAt: string;
  nodes: TopologyNode[];
  edges: TopologyEdge[];
  summary: {
    models: number;
    modelServers: number;
    routers: number;
    monitoring?: number;
    pools: number;
    pods: number;
    nodes: number;
    services: number;
  };
}

/** Typed REST helpers; paths are relative to the resolved API base. */
/**
 * Typed facade over REST endpoints used by React Query hooks and pages.
 * Each method maps to one `/api/...` route on the Go server.
 */
export const api = {
  /** Fetch GUI and cluster configuration. */
  getConfig: () => request<AppConfig>('/config'),
  /** List deploy presets. */
  getPresets: () => request<Preset[]>('/presets'),
  /** Namespace health report for the cluster health bar. */
  getHealth: (ns: string) => request<HealthReport>(`/namespaces/${ns}/health`),
  /** List model releases in a namespace. */
  listModels: (ns: string) => request<ModelSummary[]>(`/namespaces/${ns}/models`),
  /** Fetch one model release by name. */
  getModel: (ns: string, name: string) => request<unknown>(`/namespaces/${ns}/models/${name}`),
  /** Deploy or upgrade a model via Helm. */
  deployModel: (ns: string, body: DeployRequest) =>
    request(`/namespaces/${ns}/models`, { method: 'POST', body: JSON.stringify(body) }),
  /** Delete a model release. */
  deleteModel: (ns: string, name: string) =>
    request(`/namespaces/${ns}/models/${name}`, { method: 'DELETE' }),
  /** List inference pools in a namespace. */
  listPools: (ns: string) => request<unknown[]>(`/namespaces/${ns}/pools`),
  /** List routing resources in a namespace. */
  listRouting: (ns: string) => request<unknown[]>(`/namespaces/${ns}/routing`),
  /** Fleet topology graph for the map view. */
  getTopology: (ns: string) => request<TopologyGraph>(`/namespaces/${ns}/topology`),
  /**
   * Prometheus-backed namespace metrics.
   * @param opts.pods - Optional comma-separated pod filter (server-side).
   */
  getMetrics: (ns: string, opts?: { pods?: string[] }) => {
    const q = new URLSearchParams();
    if (opts?.pods?.length) q.set('pods', opts.pods.join(','));
    const qs = q.toString();
    return request<NamespaceMetricsResponse>(
      `/namespaces/${ns}/metrics${qs ? `?${qs}` : ''}`,
    );
  },
  /** Tail pod logs; supports previous container and line limit. */
  getPodLogs: (ns: string, pod: string, opts?: { container?: string; previous?: boolean; tail?: number }) => {
    const q = new URLSearchParams();
    if (opts?.container) q.set('container', opts.container);
    if (opts?.previous) q.set('previous', 'true');
    if (opts?.tail) q.set('tail', String(opts.tail));
    const qs = q.toString();
    return request<{ logs: string; pod?: string; previous?: boolean; note?: string }>(
      `/namespaces/${ns}/pods/${encodeURIComponent(pod)}/logs${qs ? `?${qs}` : ''}`,
    );
  },
  /** Read model URI and vLLM settings for a model-server deployment. */
  getModelServerModel: (ns: string, name: string) =>
    request<{
      deployment: string;
      modelUri: string;
      modelLabel: string;
      gpuMemoryUtilization?: number;
      maxModelLen?: number;
      maxNumSeqs?: number;
    }>(`/namespaces/${ns}/model-servers/${encodeURIComponent(name)}/model`),
  /** Update model on a model-server deployment (optional HF access check). */
  changeModelServerModel: (
    ns: string,
    name: string,
    body: {
      modelUri: string;
      modelLabel?: string;
      gpuMemoryUtilization?: number;
      maxModelLen?: number;
      maxNumSeqs?: number;
      force?: boolean;
      skipHfCheck?: boolean;
    },
  ) =>
    request<{
      status: string;
      deployment: string;
      modelUri: string;
      modelLabel: string;
      message?: string;
      hfSecret?: string;
      gpuMemoryUtilization?: number;
      maxModelLen?: number;
      maxNumSeqs?: number;
      hfAccess?: { allowed: boolean; gated?: boolean; message: string; repo?: string; secretName?: string };
    }>(
      `/namespaces/${ns}/model-servers/${encodeURIComponent(name)}/model`,
      { method: 'PUT', body: JSON.stringify(body) },
    ),
  /** Verify Hugging Face token can access a model repo. */
  checkHFAccess: (ns: string, modelUri: string) =>
    request<{
      allowed: boolean;
      gated?: boolean;
      skipped?: boolean;
      message: string;
      repo?: string;
      secretName?: string;
      httpStatus?: number;
    }>(`/namespaces/${ns}/hf/access?modelUri=${encodeURIComponent(modelUri)}`),
  /** OpenAI-compatible model list from the gateway. */
  listInferenceModels: (ns: string) =>
    request<{ object?: string; data?: { id: string }[] }>(`/namespaces/${ns}/inference/models`),
  /** Run a playground inference request against the gateway. */
  testInference: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/inference/test`, { method: 'POST', body: JSON.stringify(body) }),
  /** Bootstrap wizard preflight checks for a target namespace. */
  bootstrapPreflight: (namespace: string) =>
    request('/bootstrap/preflight', { method: 'POST', body: JSON.stringify({ namespace }) }),
  /** Compute bootstrap install plan from wizard inputs. */
  bootstrapPlan: (body: unknown) =>
    request('/bootstrap/plan', { method: 'POST', body: JSON.stringify(body) }),
  /** Run bootstrap install steps. */
  bootstrapInstall: (body: unknown) =>
    request('/bootstrap/install', { method: 'POST', body: JSON.stringify(body) }),
  /** Poll bootstrap job status and step messages. */
  bootstrapStatus: () => request<{
    status: string;
    message?: string;
    namespace?: string;
    steps?: { name: string; status: string; message?: string }[];
  }>('/bootstrap/status'),
  /** List bundled Helm values files for the deploy wizard. */
  listHelmValuesFiles: (prefix?: string) => {
    const q = prefix ? `?prefix=${encodeURIComponent(prefix)}` : '';
    return request<{ files: { path: string; name: string; root: string }[] }>(`/helm-values/files${q}`);
  },
  /** Catalog of documentation files under DOCS_DIR. */
  listDocs: () =>
    request<{
      docs: { path: string; title: string; section: string }[];
      defaultPath?: string;
      typedocAvailable?: boolean;
      message?: string;
    }>('/docs'),
  /** Fetch a single documentation file by relative path. */
  getDoc: (path: string) =>
    request<{
      path: string;
      title: string;
      section: string;
      contentType: string;
      content: string;
    }>(`/docs/file?path=${encodeURIComponent(path)}`),
  /** Read settings page state (secrets presence, observability URLs). */
  getSettings: (namespace?: string) => {
    const q = namespace ? `?namespace=${encodeURIComponent(namespace)}` : '';
    return request<{
      namespace: string;
      prometheusUrl: string;
      grafanaBaseUrl: string;
      grafanaUser: string;
      grafanaPasswordSet: boolean;
      hfTokenPresent: boolean;
      hfTokenSecretName?: string;
      monitoringNamespace: string;
      guiNamespace: string;
    }>(`/settings${q}`);
  },
  /** Update Prometheus / Grafana settings (optional live apply). */
  putObservabilitySettings: (body: {
    prometheusUrl?: string;
    grafanaBaseUrl?: string;
    grafanaUser?: string;
    grafanaPassword?: string;
  }) =>
    request<{
      status: string;
      prometheusUrl?: string;
      grafanaBaseUrl?: string;
      grafanaUser?: string;
      liveApplied?: boolean;
      warning?: string;
    }>('/settings/observability', { method: 'PUT', body: JSON.stringify(body) }),
  /** Auto-discover Prometheus and Grafana URLs in the monitoring namespace. */
  discoverObservability: (monitoringNamespace?: string) => {
    const q = monitoringNamespace
      ? `?monitoringNamespace=${encodeURIComponent(monitoringNamespace)}`
      : '';
    return request<{
      found: boolean;
      monitoringNamespace?: string;
      prometheusUrl?: string;
      grafanaBaseUrl?: string;
      grafanaUser?: string;
      message?: string;
    }>(`/settings/observability/discover${q}`, { method: 'POST', body: '{}' });
  },
  /** Store Hugging Face token in a namespace secret. */
  putHFToken: (ns: string, body: { token: string; secretName?: string }) =>
    request<{ status: string; namespace: string; secretName: string }>(
      `/namespaces/${ns}/hf-token`,
      { method: 'PUT', body: JSON.stringify(body) },
    ),
  /** List routing objectives in a namespace. */
  listObjectives: (ns: string) => request<unknown[]>(`/namespaces/${ns}/objectives`),
  /** List URL rewrite rules. */
  listRewrites: (ns: string) => request<unknown[]>(`/namespaces/${ns}/rewrites`),
  /** List Gateway API HTTPRoutes. */
  listHTTPRoutes: (ns: string) => request<unknown[]>(`/namespaces/${ns}/httproutes`),
  /** Read EPP (endpoint picker) configuration. */
  getEPPConfig: (ns: string) => request<unknown>(`/namespaces/${ns}/epp/config`),
  /** Update EPP configuration. */
  putEPPConfig: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/epp/config`, { method: 'PUT', body: JSON.stringify(body) }),
  /** Get HPA / autoscaling settings for a model. */
  getAutoscaling: (ns: string, name: string) =>
    request(`/namespaces/${ns}/models/${name}/autoscaling`),
  /** Update autoscaling for a model release. */
  putAutoscaling: (ns: string, name: string, body: unknown) =>
    request(`/namespaces/${ns}/models/${name}/autoscaling`, { method: 'PUT', body: JSON.stringify(body) }),
  /** Validate deploy or manifest payload before apply. */
  validate: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/validate`, { method: 'POST', body: JSON.stringify(body) }),
  /** List registered remote clusters. */
  listClusters: () => request<unknown[]>('/clusters'),
  /** Register a cluster for multi-cluster pool import. */
  registerCluster: (body: unknown) =>
    request('/clusters', { method: 'POST', body: JSON.stringify(body) }),
  /** List pool imports for a cluster and namespace. */
  listPoolImports: (clusterId: string, ns: string) =>
    request<unknown[]>(`/clusters/${clusterId}/namespaces/${ns}/pool-imports`),
  /** Start a benchmark job. */
  startBenchmark: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/benchmarks`, { method: 'POST', body: JSON.stringify(body) }),
  /** List benchmark runs in a namespace. */
  listBenchmarks: (ns: string) => request<unknown[]>(`/namespaces/${ns}/benchmarks`),
  /** Fetch one benchmark run by id. */
  getBenchmark: (ns: string, id: string) => request(`/namespaces/${ns}/benchmarks/${id}`),
  /** Compare live release values against preset defaults. */
  getDrift: (ns: string, name: string, presetId?: string) =>
    request(`/namespaces/${ns}/models/${name}/drift${presetId ? `?presetId=${presetId}` : ''}`),
  /** Dry-run validate YAML studio manifests (alias of validate). */
  dryRunYAML: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/validate`, { method: 'POST', body: JSON.stringify(body) }),
};

/**
 * Subscribe to model list SSE events for a namespace.
 * @param ns - Kubernetes namespace.
 * @param onEvent - Called with parsed JSON for `INITIAL` and `MODIFIED` events.
 * @returns Unsubscribe function that closes the EventSource.
 */
export function subscribeModels(ns: string, onEvent: (data: unknown) => void): () => void {
  const es = new EventSource(`${API_BASE}/sse/namespaces/${ns}/models`);
  es.addEventListener('INITIAL', (e) => onEvent(JSON.parse(e.data)));
  es.addEventListener('MODIFIED', (e) => onEvent(JSON.parse((e as MessageEvent).data)));
  es.onerror = () => es.close();
  return () => es.close();
}
