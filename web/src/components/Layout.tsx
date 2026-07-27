/**
 * Application chrome: sidebar navigation, namespace selector, and main content outlet.
 */
import { Link, Outlet, useLocation, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../services/api';
import { ClusterHealthBar } from './ClusterHealthBar';

const nav = [
  { to: '/topology', label: 'Topology' },
  { to: '/models', label: 'Models' },
  { to: '/deploy', label: 'Deploy' },
  { to: '/routing', label: 'Routing' },
  { to: '/bootstrap', label: 'Bootstrap' },
  { to: '/settings', label: 'Settings' },
  { to: '/clusters', label: 'Clusters' },
  { to: '/benchmarks', label: 'Benchmarks' },
  { to: '/playground', label: 'Playground' },
  { to: '/yaml', label: 'YAML Studio' },
  { to: '/docs', label: 'Docs' },
];

/**
 * Returns true when `pathname` matches a sidebar route (exact or nested under `to`).
 *
 * @param pathname - `location.pathname` from React Router
 * @param to - Nav item path such as `/models`
 */
function isNavActive(pathname: string, to: string): boolean {
  if (to === '/') return pathname === '/';
  return pathname === to || pathname.startsWith(`${to}/`);
}

/**
 * Shell layout with sidebar nav and `?ns=` namespace persisted in the URL.
 * Passes `{ namespace, config }` to nested routes via {@link Outlet} context.
 */
export function Layout() {
  const [params, setParams] = useSearchParams();
  const location = useLocation();
  const ns = params.get('ns') || 'llm-d';
  const { data: config } = useQuery({ queryKey: ['config'], queryFn: api.getConfig });

  return (
    <div className="min-h-screen flex">
      <aside className="w-56 bg-slate-900 border-r border-slate-800 p-4 flex flex-col gap-1">
        <h1 className="text-lg font-bold text-blue-400 mb-4">llm-d GUI</h1>
        {nav.map((item) => {
          const active = isNavActive(location.pathname, item.to);
          return (
            <Link
              key={item.to}
              to={`${item.to}?ns=${ns}`}
              aria-current={active ? 'page' : undefined}
              className={`px-3 py-2 rounded text-sm ${
                active
                  ? 'bg-slate-800 text-blue-300 font-medium'
                  : 'text-slate-300 hover:bg-slate-800 hover:text-slate-100'
              }`}
            >
              {item.label}
            </Link>
          );
        })}
        <div className="mt-auto pt-4">
          <label className="text-xs text-slate-400">Namespace</label>
          <select
            className="w-full mt-1 bg-slate-800 border border-slate-700 rounded px-2 py-1 text-sm"
            value={ns}
            onChange={(e) => setParams({ ns: e.target.value })}
          >
            {(config?.namespaces?.length ? config.namespaces : ['llm-d', 'llm-d-gui']).map((n) => (
              <option key={n} value={n}>{n}</option>
            ))}
          </select>
        </div>
      </aside>
      <main className="flex-1 p-6 overflow-auto">
        <ClusterHealthBar namespace={ns} config={config} />
        <Outlet context={{ namespace: ns, config }} />
      </main>
    </div>
  );
}
