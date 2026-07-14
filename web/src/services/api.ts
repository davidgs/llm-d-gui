const API_BASE = '/api';

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, {
    headers: { 'Content-Type': 'application/json', ...options?.headers },
    ...options,
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(err.error || res.statusText);
  }
  return res.json();
}

export interface AppConfig {
  namespaces: string[];
  grafanaBaseUrl: string;
  gatewayEndpoint: string;
  prometheusUrl: string;
  disableAuth: boolean;
  grafanaDashboards: Record<string, string>;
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
