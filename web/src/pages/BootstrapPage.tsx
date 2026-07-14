import { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { api } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';

interface Ctx { namespace: string }

export function BootstrapPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [storageClass, setStorageClass] = useState('');

  const { data: preflight, refetch } = useQuery({
    queryKey: ['preflight', namespace],
    queryFn: () => api.bootstrapPreflight(namespace) as Promise<{
      ready: boolean;
      hasGpu: boolean;
      crds: { name: string; found: boolean }[];
      storageClasses: string[];
    }>,
    enabled: false,
  });

  const { data: status } = useQuery({
    queryKey: ['bootstrap-status'],
    queryFn: api.bootstrapStatus,
    refetchInterval: 3000,
  });

  const install = useMutation({
    mutationFn: () => api.bootstrapInstall({
      namespace,
      releaseName: 'llm-d-infra',
      storageClass: storageClass || undefined,
    }),
  });

  return (
    <div className="max-w-2xl">
      <h2 className="text-2xl font-bold mb-4">Bootstrap Wizard</h2>
      <p className="text-slate-400 text-sm mb-6">Install llm-d-infra and verify cluster prerequisites.</p>

      <div className="space-y-4">
        <button onClick={() => refetch()} className="px-4 py-2 bg-slate-800 rounded hover:bg-slate-700 text-sm">
          Run Preflight Checks
        </button>

        {preflight && (
          <div className="bg-slate-900 border border-slate-800 rounded p-4">
            <div className="flex items-center gap-2 mb-3">
              <span>Ready:</span>
              <StatusBadge status={preflight.ready ? 'ready' : 'degraded'} />
            </div>
            {preflight.crds?.map((c: { name: string; found: boolean }) => (
              <div key={c.name} className="flex justify-between text-sm py-1">
                <span>{c.name}</span>
                <StatusBadge status={c.found ? 'ready' : 'missing'} />
              </div>
            ))}
            <div className="text-sm mt-2">GPU nodes: {preflight.hasGpu ? 'Yes' : 'No'}</div>
            {preflight.storageClasses?.length > 0 && (
              <div className="mt-3">
                <label className="text-sm text-slate-400">Storage Class</label>
                <select className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-2 py-1"
                  value={storageClass} onChange={(e) => setStorageClass(e.target.value)}>
                  <option value="">Default</option>
                  {preflight.storageClasses.map((sc: string) => (
                    <option key={sc} value={sc}>{sc}</option>
                  ))}
                </select>
              </div>
            )}
          </div>
        )}

        <button onClick={() => install.mutate()} disabled={install.isPending}
          className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50 text-sm">
          {install.isPending ? 'Installing...' : 'Install llm-d-infra'}
        </button>

        {status && (
          <div className="text-sm">
            Install status: <StatusBadge status={status.status} />
            {status.message && <span className="ml-2 text-slate-400">{status.message}</span>}
          </div>
        )}
      </div>
    </div>
  );
}
