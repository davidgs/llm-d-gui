/**
 * Platform Bootstrap wizard: preflight, Helm values profile, plan, and install.
 */
import { useEffect, useMemo, useState } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { api, DeployRequest } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';

/** Outlet context: active namespace from the sidebar selector. */
interface Ctx { namespace: string }

type ValuesProfile = 'minimal' | 'lab-jetson' | 'cpu-sim' | 'none';

type Step = {
  name: string;
  status: string;
  message?: string;
};

type BootstrapStatus = {
  status: string;
  message?: string;
  namespace?: string;
  steps?: Step[];
};

type Preflight = {
  ready: boolean;
  hasGpu: boolean;
  hasAllocatableGpu: boolean;
  hasLws: boolean;
  crds: { name: string; found: boolean; plural?: string }[];
  storageClasses: string[];
  errors?: string[];
  warnings?: string[];
};

/**
 * Guided platform bootstrap: preflight, Helm install, and optional first-model deploy.
 *
 * Walks through CRD/GPU checks, infra and observability options, install progress,
 * and enterprise Helm presets when bootstrap reaches ready state.
 */
export function BootstrapPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [storageClass, setStorageClass] = useState('');
  const [hfToken, setHfToken] = useState('');
  const [installObservability, setInstallObservability] = useState(true);
  const [installModelServers, setInstallModelServers] = useState(true);
  const [modelUri, setModelUri] = useState('Qwen/Qwen3-0.6B');
  const [simReplicas, setSimReplicas] = useState(1);
  const [valuesProfile, setValuesProfile] = useState<ValuesProfile>('minimal');
  const [infraValuesPath, setInfraValuesPath] = useState('');
  const [infraValuesYaml, setInfraValuesYaml] = useState('');
  const [observabilityValuesPath, setObservabilityValuesPath] = useState('');
  const [observabilityValuesYaml, setObservabilityValuesYaml] = useState('');
  const [phase, setPhase] = useState<'preflight' | 'plan' | 'install' | 'first-model' | 'done'>('preflight');
  const [profileTouched, setProfileTouched] = useState(false);

  const [firstModel, setFirstModel] = useState<DeployRequest>({
    presetId: '',
    releaseName: 'first-model',
    modelName: '',
    modelUri: '',
    authSecretName: 'llm-d-hf-token',
    decodeReplicas: 1,
    enablePrefill: false,
    gatewayName: 'llm-d-gateway',
  });

  const { data: preflight, refetch: runPreflight, isFetching: preflightLoading } = useQuery({
    queryKey: ['preflight', namespace],
    queryFn: () => api.bootstrapPreflight(namespace) as Promise<Preflight>,
    enabled: false,
  });

  const useSim =
    valuesProfile === 'cpu-sim' ||
    (!!preflight && !preflight.hasGpu && valuesProfile !== 'lab-jetson');

  useEffect(() => {
    if (!preflight || profileTouched) return;
    if (!preflight.hasGpu) {
      setValuesProfile('cpu-sim');
      setModelUri('random');
    }
  }, [preflight, profileTouched]);

  useEffect(() => {
    if (valuesProfile === 'cpu-sim' && (modelUri === 'Qwen/Qwen3-0.6B' || modelUri === '')) {
      setModelUri('random');
    }
  }, [valuesProfile, modelUri]);

  const { data: status } = useQuery({
    queryKey: ['bootstrap-status'],
    queryFn: () => api.bootstrapStatus() as Promise<BootstrapStatus>,
    refetchInterval: (q) => {
      const s = q.state.data?.status;
      return s === 'installing' ? 2000 : 5000;
    },
  });

  const { data: presets } = useQuery({ queryKey: ['presets'], queryFn: api.getPresets });

  const planBody = useMemo(() => ({
    namespace,
    releaseName: 'llm-d-infra',
    storageClass: storageClass || undefined,
    hfToken: hfToken || undefined,
    installObservability,
    skipModelServers: !installModelServers,
    modelUri: installModelServers ? (modelUri || undefined) : undefined,
    valuesProfile,
    modelServerMode: useSim ? 'sim' : valuesProfile === 'lab-jetson' ? 'vllm' : undefined,
    simReplicas: useSim && installModelServers ? simReplicas : undefined,
    infraValuesPath: infraValuesPath || undefined,
    infraValuesYaml: infraValuesYaml || undefined,
    observabilityValuesPath: observabilityValuesPath || undefined,
    observabilityValuesYaml: observabilityValuesYaml || undefined,
  }), [
    namespace, storageClass, hfToken, installObservability, installModelServers, modelUri,
    valuesProfile, useSim, simReplicas, infraValuesPath, infraValuesYaml, observabilityValuesPath, observabilityValuesYaml,
  ]);
  const plan = useMutation({
    mutationFn: () => api.bootstrapPlan(planBody),
    onSuccess: () => setPhase('plan'),
  });

  const install = useMutation({
    mutationFn: () => api.bootstrapInstall(planBody),
    onSuccess: () => setPhase('install'),
  });

  const deployFirst = useMutation({
    mutationFn: () => api.deployModel(namespace, firstModel),
    onSuccess: () => setPhase('done'),
  });

  const availablePresets = useMemo(() => {
    if (!presets) return [];
    return presets.map((p) => {
      const needsGpu = p.requiresGpu && preflight && !preflight.hasAllocatableGpu && !preflight.hasGpu;
      const needsLws = (p as { requiresLws?: boolean }).requiresLws && preflight && !preflight.hasLws;
      const disabled = Boolean(needsGpu || needsLws);
      let reason = '';
      if (needsGpu) reason = 'Requires GPU';
      if (needsLws) reason = 'Requires LeaderWorkerSet CRD';
      return { ...p, disabled, reason };
    });
  }, [presets, preflight]);

  const bootstrapReady = status?.status === 'ready';

  return (
    <div className="max-w-3xl">
      <h2 className="text-2xl font-bold mb-2">Platform Bootstrap</h2>
      <p className="text-slate-400 text-sm mb-6">
        Install llm-d on an existing Kubernetes cluster: CRDs, infra, optional observability,
        HF secret, model servers on labeled GPU nodes, then optional Helm presets.
        Nodes must already be joined.
      </p>

      <div className="space-y-6">
        <section className="bg-slate-900 border border-slate-800 rounded p-4 space-y-3">
          <h3 className="font-semibold">1. Preflight</h3>
          <button
            onClick={() => { runPreflight(); setPhase('preflight'); }}
            className="px-4 py-2 bg-slate-800 rounded hover:bg-slate-700 text-sm"
          >
            {preflightLoading ? 'Checking…' : 'Run Preflight Checks'}
          </button>
          {preflight && (
            <div className="space-y-2 text-sm">
              <div className="flex items-center gap-2">
                <span>Ready for Bootstrap:</span>
                <StatusBadge status={preflight.ready ? 'ready' : 'degraded'} />
              </div>
              <div>GPU capacity: {preflight.hasGpu ? 'Yes' : 'No'} · Allocatable: {preflight.hasAllocatableGpu ? 'Yes' : 'No'}</div>
              <div>LeaderWorkerSet: {preflight.hasLws ? 'Yes' : 'No'}</div>
              {preflight.crds?.map((c) => (
                <div key={c.name} className="flex justify-between">
                  <span>{c.name}</span>
                  <StatusBadge status={c.found ? 'ready' : 'missing'} />
                </div>
              ))}
              {preflight.warnings?.map((w) => (
                <div key={w} className="text-amber-400 text-xs">{w}</div>
              ))}
              {preflight.storageClasses?.length > 0 && (
                <div>
                  <label className="text-slate-400">Storage Class</label>
                  <select
                    className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-2 py-1"
                    value={storageClass}
                    onChange={(e) => setStorageClass(e.target.value)}
                  >
                    <option value="">Default</option>
                    {preflight.storageClasses.map((sc) => (
                      <option key={sc} value={sc}>{sc}</option>
                    ))}
                  </select>
                </div>
              )}
            </div>
          )}
        </section>

        <section className="bg-slate-900 border border-slate-800 rounded p-4 space-y-3">
          <h3 className="font-semibold">2. Options</h3>
          <div>
            <label className="text-sm text-slate-400">Helm values profile</label>
            <select
              className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm"
              value={valuesProfile}
              onChange={(e) => {
                setProfileTouched(true);
                setValuesProfile(e.target.value as ValuesProfile);
              }}
            >
              <option value="minimal">Minimal (chart-required keys only)</option>
              <option value="cpu-sim">CPU Simulator (no GPU / Kind)</option>
              <option value="lab-jetson">Lab Jetson / Pi (small resources + guide labels)</option>
              <option value="none">None (chart defaults; supply custom values)</option>
            </select>
            {preflight && !preflight.hasGpu && (
              <p className="text-xs text-amber-400 mt-2">
                No GPU capacity detected — prefer <strong>CPU Simulator</strong> (llm-d-inference-sim).
                Lab Jetson requires GPUs for real vLLM model servers.
              </p>
            )}
          </div>
          <details className="border border-slate-800 rounded p-3">
            <summary className="cursor-pointer text-sm text-slate-300">Infra Helm values (optional)</summary>
            <div className="mt-3 space-y-3">
              <div>
                <label className="text-sm text-slate-400">Server path (allowlisted)</label>
                <input
                  className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
                  value={infraValuesPath}
                  onChange={(e) => setInfraValuesPath(e.target.value)}
                  placeholder="/root/llm-d-router-values.yaml"
                />
              </div>
              <div>
                <label className="text-sm text-slate-400">Inline YAML (merged last)</label>
                <textarea
                  className="w-full mt-1 h-28 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-xs font-mono"
                  value={infraValuesYaml}
                  onChange={(e) => setInfraValuesYaml(e.target.value)}
                  placeholder={"router:\n  epp:\n    replicas: 1"}
                />
              </div>
            </div>
          </details>
          {installObservability && (
            <details className="border border-slate-800 rounded p-3">
              <summary className="cursor-pointer text-sm text-slate-300">Observability Helm values (optional)</summary>
              <div className="mt-3 space-y-3">
                <div>
                  <label className="text-sm text-slate-400">Server path (allowlisted)</label>
                  <input
                    className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
                    value={observabilityValuesPath}
                    onChange={(e) => setObservabilityValuesPath(e.target.value)}
                    placeholder="/root/kube-prometheus-values.yaml"
                  />
                </div>
                <div>
                  <label className="text-sm text-slate-400">Inline YAML (merged last)</label>
                  <textarea
                    className="w-full mt-1 h-28 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-xs font-mono"
                    value={observabilityValuesYaml}
                    onChange={(e) => setObservabilityValuesYaml(e.target.value)}
                    placeholder={"grafana:\n  # set adminPassword via env GRAFANA_PASSWORD or custom values"}
                  />
                </div>
              </div>
            </details>
          )}
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={installObservability}
              onChange={(e) => setInstallObservability(e.target.checked)}
            />
            Install observability (Prometheus / Grafana)
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={installModelServers}
              onChange={(e) => setInstallModelServers(e.target.checked)}
            />
            {useSim ? (
              <>Deploy <code className="text-slate-300">llm-d-inference-sim</code> model servers (no GPU)</>
            ) : (
              <>
                Deploy model servers on nodes labeled{' '}
                <code className="text-slate-300">llm-d.ai/role=model-server</code>
              </>
            )}
          </label>
          {installModelServers && (
            <div>
              <label className="text-sm text-slate-400">
                {useSim ? 'Simulated model name' : 'Model URI (lab-safe default)'}
              </label>
              <input
                className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
                value={modelUri}
                onChange={(e) => setModelUri(e.target.value)}
                placeholder={useSim ? 'random' : 'Qwen/Qwen3-0.6B'}
              />
              {useSim && (
                <div className="mt-3">
                  <label className="text-sm text-slate-400">Simulated model-server replicas</label>
                  <input
                    type="number"
                    min={1}
                    max={16}
                    className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm font-mono"
                    value={simReplicas}
                    onChange={(e) => setSimReplicas(Math.max(1, Math.min(16, Number(e.target.value) || 1)))}
                  />
                  <p className="text-xs text-slate-500 mt-1">
                    Replica count for the <code className="text-slate-400">inference-sim</code> Deployment
                    (InferencePool endpoints). Default 1.
                  </p>
                </div>
              )}
              <p className="text-xs text-slate-500 mt-1">
                {useSim
                  ? 'Deploys ghcr.io/llm-d/llm-d-inference-sim with label llm-d.ai/guide=simulated-accelerators. Use model name “random” for fast startup (no HF download). Dev/CI only — not real performance.'
                  : 'Creates one vLLM Deployment per matching node (matches InferencePool label llm-d.ai/guide). Use a small model on Jetson/Pi.'}
              </p>
            </div>
          )}
          <div>
            <label className="text-sm text-slate-400">
              Hugging Face token {useSim ? '(not required for sim)' : '(optional)'}
            </label>
            <input
              type="password"
              className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-3 py-2 text-sm"
              value={hfToken}
              onChange={(e) => setHfToken(e.target.value)}
              placeholder="hf_… — stored as Secret, never logged"
              autoComplete="off"
            />
          </div>
          <div className="flex gap-2">
            <button
              onClick={() => plan.mutate()}
              disabled={plan.isPending || !preflight}
              className="px-4 py-2 bg-slate-800 rounded hover:bg-slate-700 disabled:opacity-50 text-sm"
            >
              {plan.isPending ? 'Planning…' : 'Dry-run Plan'}
            </button>            <button
              onClick={() => install.mutate()}
              disabled={install.isPending || !preflight}
              className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50 text-sm"
            >
              {install.isPending ? 'Starting…' : 'Install Platform'}
            </button>
          </div>
        </section>

        {(phase === 'plan' || phase === 'install' || status?.steps) && (
          <section className="bg-slate-900 border border-slate-800 rounded p-4 space-y-2">
            <h3 className="font-semibold">3. Steps</h3>
            <div className="text-sm mb-2">
              Status: <StatusBadge status={status?.status || 'idle'} />
              {status?.message && <span className="ml-2 text-slate-400">{status.message}</span>}
            </div>
            {(status?.steps || []).map((st) => (
              <div key={st.name} className="flex justify-between text-sm border-b border-slate-800 py-1">
                <span className="font-mono text-xs">{st.name}</span>
                <span className="flex items-center gap-2">
                  <span className="text-slate-500 text-xs max-w-xs truncate">{st.message}</span>
                  <StatusBadge status={st.status === 'ok' ? 'ready' : st.status === 'failed' ? 'Failed' : st.status} />
                </span>
              </div>
            ))}
          </section>
        )}

        {(bootstrapReady || phase === 'first-model' || phase === 'done') && (
          <section className="bg-slate-900 border border-slate-800 rounded p-4 space-y-3">
            <h3 className="font-semibold">4. Optional: Helm preset model (enterprise)</h3>
            <p className="text-sm text-slate-400">
              Lab Jetson clusters get model servers from step <code className="text-slate-300">model-servers</code> above.
              Use this only for llm-d-modelservice Helm presets on larger GPU clusters.
            </p>
            <div className="grid gap-2">
              {availablePresets.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  disabled={p.disabled}
                  onClick={() => setFirstModel((f) => ({
                    ...f,
                    presetId: p.id,
                    modelName: p.defaultModel,
                    modelUri: `hf://${p.defaultModel}`,
                    enablePrefill: p.supportsPd,
                    releaseName: f.releaseName || 'first-model',
                  }))}
                  className={`text-left p-3 rounded border text-sm ${
                    firstModel.presetId === p.id ? 'border-blue-500 bg-blue-950' : 'border-slate-800'
                  } ${p.disabled ? 'opacity-40 cursor-not-allowed' : 'hover:border-slate-600'}`}
                >
                  <div className="font-medium">{p.label}</div>
                  <div className="text-slate-400">{p.description}</div>
                  {p.disabled && <div className="text-amber-400 text-xs mt-1">{p.reason}</div>}
                </button>
              ))}
            </div>
            <button
              disabled={!firstModel.presetId || deployFirst.isPending}
              onClick={() => deployFirst.mutate()}
              className="px-4 py-2 bg-emerald-700 rounded hover:bg-emerald-600 disabled:opacity-50 text-sm"
            >
              {deployFirst.isPending ? 'Deploying…' : 'Deploy first model'}
            </button>
            {deployFirst.isError && (
              <p className="text-red-400 text-sm">{(deployFirst.error as Error).message}</p>
            )}
          </section>
        )}

        {phase === 'done' && (
          <section className="bg-emerald-950/40 border border-emerald-800 rounded p-4 text-sm space-y-2">
            <p className="font-semibold text-emerald-300">Bootstrap complete</p>
            <p className="text-slate-300">Continue day-2 operations:</p>
            <div className="flex gap-3">
              <Link className="text-blue-400 underline" to={`/topology?ns=${namespace}`}>Topology</Link>
              <Link className="text-blue-400 underline" to={`/playground?ns=${namespace}`}>Playground</Link>
              <Link className="text-blue-400 underline" to={`/models?ns=${namespace}`}>Models</Link>
            </div>
          </section>
        )}
      </div>
    </div>
  );
}
