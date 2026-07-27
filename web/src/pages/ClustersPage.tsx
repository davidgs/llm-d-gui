/**
 * Multi-cluster registration: store kubeconfigs and list registered fleet members.
 */
import { useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { useQuery, useMutation } from '@tanstack/react-query';
import { api } from '../services/api';

interface Ctx { namespace: string }

/**
 * Multi-cluster registration and read-only imported pool listing for the first cluster.
 */
export function ClustersPage() {
  const { namespace } = useOutletContext<Ctx>();
  const [name, setName] = useState('');
  const [kubeconfig, setKubeconfig] = useState('');

  const { data: clusters, refetch } = useQuery({ queryKey: ['clusters'], queryFn: api.listClusters });
  const { data: imports } = useQuery({
    queryKey: ['pool-imports', clusters],
    queryFn: async () => {
      const cls = clusters as { id: string }[];
      if (!cls?.length) return [];
      return api.listPoolImports(cls[0].id, namespace);
    },
    enabled: !!(clusters as unknown[])?.length,
  });

  const register = useMutation({
    mutationFn: () => api.registerCluster({ id: name, name, kubeconfig }),
    onSuccess: () => { refetch(); setName(''); setKubeconfig(''); },
  });

  return (
    <div>
      <h2 className="text-2xl font-bold mb-4">Multi-Cluster</h2>
      <section className="mb-8">
        <h3 className="font-semibold mb-2">Registered Clusters</h3>
        {(clusters as { id: string; name: string; description?: string }[])?.map((c) => (
          <div key={c.id} className="bg-slate-900 border border-slate-800 rounded p-3 mb-2">
            {c.name} <span className="text-slate-500 text-sm">({c.id})</span>
          </div>
        )) || <p className="text-slate-400 text-sm">No clusters registered.</p>}
      </section>

      <section className="mb-8 max-w-lg">
        <h3 className="font-semibold mb-2">Register Cluster</h3>
        <input className="w-full mb-2 bg-slate-900 border border-slate-700 rounded px-3 py-2" placeholder="Cluster name"
          value={name} onChange={(e) => setName(e.target.value)} />
        <textarea className="w-full mb-2 bg-slate-900 border border-slate-700 rounded px-3 py-2 h-32 font-mono text-xs" placeholder="Kubeconfig YAML"
          value={kubeconfig} onChange={(e) => setKubeconfig(e.target.value)} />
        <button onClick={() => register.mutate()} disabled={!name || !kubeconfig}
          className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 disabled:opacity-50 text-sm">
          Register
        </button>
      </section>

      <section>
        <h3 className="font-semibold mb-2">Imported Pools (read-only)</h3>
        <pre className="bg-slate-900 border border-slate-800 rounded p-3 text-xs overflow-auto max-h-64">
          {JSON.stringify(imports, null, 2)}
        </pre>
      </section>
    </div>
  );
}
