import { useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';

interface Ctx { namespace: string; config?: { grafanaDashboards?: Record<string, string>; grafanaBaseUrl?: string } }

export function OverviewPage() {
  const { namespace, config } = useOutletContext<Ctx>();
  const { data: health, isLoading } = useQuery({
    queryKey: ['health', namespace],
    queryFn: () => api.getHealth(namespace),
    refetchInterval: 10000,
  });

  return (
    <div>
      <h2 className="text-2xl font-bold mb-4">Cluster Overview</h2>
      {isLoading && <p className="text-slate-400">Loading health status...</p>}
      {health && (
        <>
          <div className="mb-6 flex items-center gap-3">
            <span className="text-slate-400">Overall:</span>
            <StatusBadge status={health.overall} />
          </div>
          <div className="grid gap-3">
            {health.components.map((c) => (
              <div key={c.name} className="bg-slate-900 border border-slate-800 rounded-lg p-4 flex justify-between">
                <div>
                  <div className="font-medium">{c.name}</div>
                  {c.message && <div className="text-sm text-slate-400">{c.message}</div>}
                </div>
                <StatusBadge status={c.status} />
              </div>
            ))}
          </div>
        </>
      )}
      {config?.grafanaBaseUrl && (
        <div className="mt-8">
          <h3 className="text-lg font-semibold mb-3">Grafana Dashboards</h3>
          <div className="flex flex-wrap gap-2">
            {Object.entries(config.grafanaDashboards || {}).map(([key, url]) => (
              <a key={key} href={url} target="_blank" rel="noreferrer"
                className="px-3 py-2 bg-slate-800 rounded hover:bg-slate-700 text-sm">
                {key}
              </a>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
