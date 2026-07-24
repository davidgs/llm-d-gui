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

export interface MetricsSample {
  t: number;
  v: number;
}

export interface PodKPI {
  pod: string;
  requestsRunning?: number;
  requestsWaiting?: number;
  kvCacheUsagePerc?: number;
}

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

export interface NamespaceMetricsResponse {
  metrics: NamespaceMetrics;
  grafanaDashboards: Record<string, string>;
  grafanaBaseUrl?: string;
  prometheusUrl?: string;
}

export interface Preset {
  id: string;
  label: string;
  description: string;
  wellLitPath: string;
  accelerator: string;
  requiresGpu: boolean;
  supportsPd: boolean;
  requiredSecrets: string[];
  defaultModel: string;
}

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

export interface HealthReport {
  overall: string;
  namespace: string;
  components: { name: string; status: string; message?: string }[];
  checkedAt: string;
}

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
}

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

export interface TopologyEdge {
  id: string;
  source: string;
  target: string;
  type: string;
}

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

export const api = {
  getConfig: () => request<AppConfig>('/config'),
  getPresets: () => request<Preset[]>('/presets'),
  getHealth: (ns: string) => request<HealthReport>(`/namespaces/${ns}/health`),
  listModels: (ns: string) => request<ModelSummary[]>(`/namespaces/${ns}/models`),
  getModel: (ns: string, name: string) => request<unknown>(`/namespaces/${ns}/models/${name}`),
  deployModel: (ns: string, body: DeployRequest) =>
    request(`/namespaces/${ns}/models`, { method: 'POST', body: JSON.stringify(body) }),
  deleteModel: (ns: string, name: string) =>
    request(`/namespaces/${ns}/models/${name}`, { method: 'DELETE' }),
  listPools: (ns: string) => request<unknown[]>(`/namespaces/${ns}/pools`),
  listRouting: (ns: string) => request<unknown[]>(`/namespaces/${ns}/routing`),
  getTopology: (ns: string) => request<TopologyGraph>(`/namespaces/${ns}/topology`),
  getMetrics: (ns: string, opts?: { pods?: string[] }) => {
    const q = new URLSearchParams();
    if (opts?.pods?.length) q.set('pods', opts.pods.join(','));
    const qs = q.toString();
    return request<NamespaceMetricsResponse>(
      `/namespaces/${ns}/metrics${qs ? `?${qs}` : ''}`,
    );
  },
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
  getModelServerModel: (ns: string, name: string) =>
    request<{
      deployment: string;
      modelUri: string;
      modelLabel: string;
      gpuMemoryUtilization?: number;
      maxModelLen?: number;
      maxNumSeqs?: number;
    }>(`/namespaces/${ns}/model-servers/${encodeURIComponent(name)}/model`),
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
  listInferenceModels: (ns: string) =>
    request<{ object?: string; data?: { id: string }[] }>(`/namespaces/${ns}/inference/models`),
  testInference: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/inference/test`, { method: 'POST', body: JSON.stringify(body) }),
  bootstrapPreflight: (namespace: string) =>
    request('/bootstrap/preflight', { method: 'POST', body: JSON.stringify({ namespace }) }),
  bootstrapInstall: (body: unknown) =>
    request('/bootstrap/install', { method: 'POST', body: JSON.stringify(body) }),
  bootstrapStatus: () => request<{ status: string; message?: string }>('/bootstrap/status'),
  listObjectives: (ns: string) => request<unknown[]>(`/namespaces/${ns}/objectives`),
  listRewrites: (ns: string) => request<unknown[]>(`/namespaces/${ns}/rewrites`),
  listHTTPRoutes: (ns: string) => request<unknown[]>(`/namespaces/${ns}/httproutes`),
  getEPPConfig: (ns: string) => request<unknown>(`/namespaces/${ns}/epp/config`),
  putEPPConfig: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/epp/config`, { method: 'PUT', body: JSON.stringify(body) }),
  getAutoscaling: (ns: string, name: string) =>
    request(`/namespaces/${ns}/models/${name}/autoscaling`),
  putAutoscaling: (ns: string, name: string, body: unknown) =>
    request(`/namespaces/${ns}/models/${name}/autoscaling`, { method: 'PUT', body: JSON.stringify(body) }),
  validate: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/validate`, { method: 'POST', body: JSON.stringify(body) }),
  listClusters: () => request<unknown[]>('/clusters'),
  registerCluster: (body: unknown) =>
    request('/clusters', { method: 'POST', body: JSON.stringify(body) }),
  listPoolImports: (clusterId: string, ns: string) =>
    request<unknown[]>(`/clusters/${clusterId}/namespaces/${ns}/pool-imports`),
  startBenchmark: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/benchmarks`, { method: 'POST', body: JSON.stringify(body) }),
  listBenchmarks: (ns: string) => request<unknown[]>(`/namespaces/${ns}/benchmarks`),
  getBenchmark: (ns: string, id: string) => request(`/namespaces/${ns}/benchmarks/${id}`),
  getDrift: (ns: string, name: string, presetId?: string) =>
    request(`/namespaces/${ns}/models/${name}/drift${presetId ? `?presetId=${presetId}` : ''}`),
  dryRunYAML: (ns: string, body: unknown) =>
    request(`/namespaces/${ns}/validate`, { method: 'POST', body: JSON.stringify(body) }),
};

export function subscribeModels(ns: string, onEvent: (data: unknown) => void): () => void {
  const es = new EventSource(`${API_BASE}/sse/namespaces/${ns}/models`);
  es.addEventListener('INITIAL', (e) => onEvent(JSON.parse(e.data)));
  es.addEventListener('MODIFIED', (e) => onEvent(JSON.parse((e as MessageEvent).data)));
  es.onerror = () => es.close();
  return () => es.close();
}
