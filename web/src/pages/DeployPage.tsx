import { useState } from 'react';
import { useNavigate, useOutletContext } from 'react-router-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { api, DeployRequest } from '../services/api';

interface Ctx { namespace: string }

export function DeployPage() {
  const { namespace } = useOutletContext<Ctx>();
  const navigate = useNavigate();
  const { data: presets } = useQuery({ queryKey: ['presets'], queryFn: api.getPresets });

  const [form, setForm] = useState<DeployRequest>({
    presetId: '',
    releaseName: '',
    modelName: '',
    modelUri: '',
    authSecretName: 'llm-d-hf-token',
    modelSize: '80Gi',
    decodeReplicas: 1,
    prefillReplicas: 1,
    enablePrefill: false,
    gatewayName: 'llm-d-gateway',
  });

  const deploy = useMutation({
    mutationFn: () => api.deployModel(namespace, form),
    onSuccess: () => navigate(`/models?ns=${namespace}`),
  });

  const selectPreset = (id: string) => {
    const preset = presets?.find((p) => p.id === id);
    if (!preset) return;
    setForm((f) => ({
      ...f,
      presetId: id,
      modelName: preset.defaultModel,
      modelUri: `hf://${preset.defaultModel}`,
      enablePrefill: preset.supportsPd,
      releaseName: f.releaseName || id.replace(/-/g, ''),
    }));
  };

  return (
    <div className="max-w-2xl">
      <h2 className="text-2xl font-bold mb-4">Deploy Model</h2>

      <div className="mb-6">
        <h3 className="text-sm font-medium text-slate-400 mb-2">Select Preset</h3>
        <div className="grid gap-2">
          {presets?.map((p) => (
            <button
              key={p.id}
              onClick={() => selectPreset(p.id)}
              className={`text-left p-3 rounded border ${form.presetId === p.id ? 'border-blue-500 bg-blue-950' : 'border-slate-800 bg-slate-900 hover:border-slate-600'}`}
            >
              <div className="font-medium">{p.label}</div>
              <div className="text-sm text-slate-400">{p.description}</div>
            </button>
          ))}
        </div>
      </div>

      <form onSubmit={(e) => { e.preventDefault(); deploy.mutate(); }} className="space-y-4">
        {[
          ['releaseName', 'Release Name'],
          ['modelName', 'Model Name'],
          ['modelUri', 'Model URI'],
          ['authSecretName', 'HF Token Secret'],
          ['gatewayName', 'Gateway Name'],
        ].map(([key, label]) => (
          <div key={key}>
            <label className="text-sm text-slate-400">{label}</label>
            <input
              className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
              value={String((form as unknown as Record<string, unknown>)[key] ?? '')}
              onChange={(e) => setForm({ ...form, [key]: e.target.value })}
            />
          </div>
        ))}
        <div className="grid grid-cols-2 gap-4">
          <div>
            <label className="text-sm text-slate-400">Decode Replicas</label>
            <input type="number" min={1} className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
              value={form.decodeReplicas}
              onChange={(e) => setForm({ ...form, decodeReplicas: parseInt(e.target.value) })} />
          </div>
          {form.enablePrefill && (
            <div>
              <label className="text-sm text-slate-400">Prefill Replicas</label>
              <input type="number" min={1} className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
                value={form.prefillReplicas}
                onChange={(e) => setForm({ ...form, prefillReplicas: parseInt(e.target.value) })} />
            </div>
          )}
        </div>
        <details className="border border-slate-800 rounded p-3">
          <summary className="cursor-pointer text-sm text-slate-400">Advanced Options</summary>
          <div className="mt-3 space-y-3">
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={form.multinode} onChange={(e) => setForm({ ...form, multinode: e.target.checked })} />
              <span className="text-sm">Multinode (LWS)</span>
            </label>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="text-sm text-slate-400">Tensor Parallelism</label>
                <input type="number" className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
                  value={form.tensorParallelism || ''}
                  onChange={(e) => setForm({ ...form, tensorParallelism: parseInt(e.target.value) || undefined })} />
              </div>
              <div>
                <label className="text-sm text-slate-400">Data Parallelism</label>
                <input type="number" className="w-full mt-1 bg-slate-900 border border-slate-700 rounded px-3 py-2"
                  value={form.dataParallelism || ''}
                  onChange={(e) => setForm({ ...form, dataParallelism: parseInt(e.target.value) || undefined })} />
              </div>
            </div>
          </div>
        </details>
        {deploy.error && <p className="text-red-400 text-sm">{(deploy.error as Error).message}</p>}
        <button type="submit" disabled={deploy.isPending || !form.presetId}
          className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50">
          {deploy.isPending ? 'Deploying...' : 'Deploy'}
        </button>
      </form>
    </div>
  );
}
