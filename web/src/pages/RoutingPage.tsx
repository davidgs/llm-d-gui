/**
 * Read-only overview of routing CRs: InferencePools, objectives, rewrites, and HTTPRoutes.
 */
import { useOutletContext } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../services/api';

interface Ctx { namespace: string }

/**
 * Read-only overview of routing CRs: InferencePools, objectives, rewrites, and HTTPRoutes.
 */
export function RoutingPage() {
  const { namespace } = useOutletContext<Ctx>();
  const { data: objectives } = useQuery({ queryKey: ['objectives', namespace], queryFn: () => api.listObjectives(namespace) });
  const { data: rewrites } = useQuery({ queryKey: ['rewrites', namespace], queryFn: () => api.listRewrites(namespace) });
  const { data: routes } = useQuery({ queryKey: ['httproutes', namespace], queryFn: () => api.listHTTPRoutes(namespace) });
  const { data: pools } = useQuery({ queryKey: ['pools', namespace], queryFn: () => api.listPools(namespace) });

  const Section = ({ title, items }: { title: string; items: unknown[] }) => (
    <section className="mb-6">
      <h3 className="font-semibold mb-2">{title} ({items?.length || 0})</h3>
      <pre className="bg-slate-900 border border-slate-800 rounded p-3 text-xs overflow-auto max-h-64">
        {JSON.stringify(items, null, 2)}
      </pre>
    </section>
  );

  return (
    <div>
      <h2 className="text-2xl font-bold mb-4">Routing Manager</h2>
      <p className="text-slate-400 text-sm mb-6">
        Manage InferenceObjectives, traffic rewrites, HTTPRoutes, and InferencePools.
      </p>
      <Section title="Inference Pools" items={(pools as unknown[]) || []} />
      <Section title="Routing Objectives" items={(objectives as unknown[]) || []} />
      <Section title="Traffic Rewrites" items={(rewrites as unknown[]) || []} />
      <Section title="HTTP Routes" items={(routes as unknown[]) || []} />
    </div>
  );
}
