/**
 * Detail view for one model release: status, pods, events, and related resources.
 */
import { useParams, useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';

interface Ctx { namespace: string }

/**
 * Detail view for a single model release (route param `name`).
 *
 * Shows deployments, pods, events, autoscaling config, and preset drift detection.
 */
export function ModelDetailPage() {
  const { name } = useParams<{ name: string }>();
  const { namespace } = useOutletContext<Ctx>();

  const { data, isLoading } = useQuery({
    queryKey: ['model', namespace, name],
    queryFn: () => api.getModel(namespace, name!),
    enabled: !!name,
    refetchInterval: 5000,
  });

  const { data: drift } = useQuery({
    queryKey: ['drift', namespace, name],
    queryFn: () => api.getDrift(namespace, name!),
    enabled: !!name,
  });

  const { data: autoscaling } = useQuery({
    queryKey: ['autoscaling', namespace, name],
    queryFn: () => api.getAutoscaling(namespace, name!),
    enabled: !!name,
  });

  if (isLoading) return <p className="text-slate-400">Loading...</p>;
  const detail = data as {
    summary?: { status: string; modelName: string; presetId: string };
    deployments?: { name: string; replicas: number; ready: number }[];
    pods?: { name: string; phase: string; ready: boolean; restarts: number }[];
    events?: { message: string; reason: string; type: string }[];
    values?: Record<string, unknown>;
  };

  return (
    <div>
      <h2 className="text-2xl font-bold mb-2">{name}</h2>
      {detail?.summary && (
        <div className="flex gap-3 mb-6 text-sm text-slate-400">
          <StatusBadge status={detail.summary.status} />
          <span>{detail.summary.modelName}</span>
          <span>{detail.summary.presetId}</span>
        </div>
      )}

      <div className="grid grid-cols-2 gap-6">
        <section>
          <h3 className="font-semibold mb-2">Deployments</h3>
          {detail?.deployments?.map((d) => (
            <div key={d.name} className="bg-slate-900 border border-slate-800 rounded p-3 mb-2 text-sm">
              {d.name}: {d.ready}/{d.replicas} ready
            </div>
          ))}
        </section>
        <section>
          <h3 className="font-semibold mb-2">Pods</h3>
          {detail?.pods?.map((p) => (
            <div key={p.name} className="bg-slate-900 border border-slate-800 rounded p-3 mb-2 text-sm flex justify-between">
              <span>{p.name}</span>
              <span>{p.phase} {p.ready ? '✓' : '✗'} ({p.restarts} restarts)</span>
            </div>
          ))}
        </section>
      </div>

      {autoscaling != null && (
        <section className="mt-6">
          <h3 className="font-semibold mb-2">Autoscaling</h3>
          <pre className="bg-slate-900 border border-slate-800 rounded p-3 text-xs overflow-auto">
            {JSON.stringify(autoscaling, null, 2)}
          </pre>
        </section>
      )}

      {drift != null && (
        <section className="mt-6">
          <h3 className="font-semibold mb-2">Drift Detection</h3>
          <div className={`p-3 rounded border ${(drift as { hasDrift: boolean }).hasDrift ? 'border-yellow-600 bg-yellow-950' : 'border-green-800 bg-green-950'}`}>
            {(drift as { hasDrift: boolean }).hasDrift ? 'Configuration drift detected' : 'No drift from preset'}
            {(drift as { differences?: string[] }).differences?.map((d) => (
              <div key={d} className="text-xs text-slate-400 mt-1">{d}</div>
            ))}
          </div>
        </section>
      )}

      <section className="mt-6">
        <h3 className="font-semibold mb-2">Recent Events</h3>
        {detail?.events?.slice(0, 10).map((e, i) => (
          <div key={i} className="text-sm text-slate-400 mb-1">
            <span className={e.type === 'Warning' ? 'text-yellow-400' : ''}>{e.reason}</span>: {e.message}
          </div>
        ))}
      </section>
    </div>
  );
}
