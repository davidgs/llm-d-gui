/**
 * Lists Helm-managed model releases in the selected namespace.
 */
import { useEffect, useState } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, ModelSummary } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';

interface Ctx { namespace: string }

/**
 * Lists Helm-deployed model releases in the namespace with status and delete actions.
 */
export function ModelsPage() {
  const { namespace } = useOutletContext<Ctx>();
  const qc = useQueryClient();
  const [models, setModels] = useState<ModelSummary[]>([]);

  const { data, isLoading } = useQuery({
    queryKey: ['models', namespace],
    queryFn: () => api.listModels(namespace),
    refetchInterval: 5000,
  });

  useEffect(() => {
    if (data) setModels(data);
  }, [data]);

  const deleteMut = useMutation({
    mutationFn: (name: string) => api.deleteModel(namespace, name),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['models', namespace] }),
  });

  return (
    <div>
      <div className="flex justify-between items-center mb-4">
        <h2 className="text-2xl font-bold">Models</h2>
        <Link to={`/deploy?ns=${namespace}`} className="px-4 py-2 bg-blue-600 rounded hover:bg-blue-500 text-sm">
          Deploy Model
        </Link>
      </div>
      {isLoading && <p className="text-slate-400">Loading models...</p>}
      <div className="grid gap-3">
        {models.map((m) => (
          <div key={m.name} className="bg-slate-900 border border-slate-800 rounded-lg p-4 flex justify-between items-center">
            <div>
              <Link to={`/models/${m.name}?ns=${namespace}`} className="font-medium text-blue-400 hover:underline">
                {m.name}
              </Link>
              <div className="text-sm text-slate-400">{m.modelName} · {m.presetId}</div>
            </div>
            <div className="flex items-center gap-3">
              <StatusBadge status={m.status} />
              <button
                onClick={() => deleteMut.mutate(m.name)}
                className="text-red-400 hover:text-red-300 text-sm"
              >
                Delete
              </button>
            </div>
          </div>
        ))}
        {!isLoading && models.length === 0 && (
          <p className="text-slate-400">No models deployed. <Link to={`/deploy?ns=${namespace}`} className="text-blue-400">Deploy one</Link>.</p>
        )}
      </div>
    </div>
  );
}
