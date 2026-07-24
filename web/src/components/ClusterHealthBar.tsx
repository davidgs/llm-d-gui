import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, AppConfig, HealthReport } from '../services/api';
import { StatusBadge } from './StatusBadge';
import { ObservabilityPanel } from './ObservabilityPanel';

interface Props {
  namespace: string;
  config?: AppConfig;
}

export function ClusterHealthBar({ namespace, config }: Props) {
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const closeTimer = useRef<number>();

  const { data: health, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['health', namespace],
    queryFn: () => api.getHealth(namespace),
    refetchInterval: 10000,
  });

  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onDoc);
    return () => document.removeEventListener('mousedown', onDoc);
  }, [open]);

  const openNow = () => {
    window.clearTimeout(closeTimer.current);
    setOpen(true);
  };
  const scheduleClose = () => {
    window.clearTimeout(closeTimer.current);
    closeTimer.current = window.setTimeout(() => setOpen(false), 180);
  };

  return (
    <div className="mb-6 space-y-3 border-b border-slate-800 pb-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3 min-w-0">
          <div className="text-sm text-slate-400 shrink-0">
            Cluster · <code className="text-slate-300">{namespace}</code>
          </div>

          <div
            ref={wrapRef}
            className="relative"
            onMouseEnter={openNow}
            onMouseLeave={scheduleClose}
          >
            <button
              type="button"
              className="inline-flex items-center gap-2 rounded-md border border-slate-700 bg-slate-900 px-2.5 py-1 hover:border-slate-500 focus:outline-none focus:ring-1 focus:ring-sky-500"
              aria-expanded={open}
              aria-haspopup="dialog"
              onClick={() => setOpen((v) => !v)}
            >
              <span className="text-xs text-slate-400">Status</span>
              {isLoading && !health ? (
                <span className="text-xs text-slate-500">Checking…</span>
              ) : health ? (
                <StatusBadge status={health.overall} />
              ) : (
                <StatusBadge status="unknown" />
              )}
              <span className="text-slate-500 text-xs" aria-hidden>
                {open ? '▴' : '▾'}
              </span>
            </button>

            {open && health && (
              <div
                role="dialog"
                aria-label="Cluster component health"
                className="absolute left-0 top-full z-40 mt-2 w-[min(100vw-2rem,22rem)] rounded-lg border border-slate-700 bg-slate-900 shadow-xl"
                onMouseEnter={openNow}
                onMouseLeave={scheduleClose}
              >
                <div className="flex items-center justify-between gap-2 border-b border-slate-800 px-3 py-2">
                  <div className="text-xs font-medium text-slate-300">Component health</div>
                  <StatusBadge status={health.overall} />
                </div>
                <ul className="max-h-72 overflow-auto py-1">
                  {health.components.map((c) => (
                    <li
                      key={c.name}
                      className="flex items-start justify-between gap-3 px-3 py-2 hover:bg-slate-800/60"
                    >
                      <div className="min-w-0">
                        <div className="text-sm text-slate-100">{c.name}</div>
                        {c.message && (
                          <div className="text-xs text-slate-400 mt-0.5 leading-snug">{c.message}</div>
                        )}
                      </div>
                      <StatusBadge status={c.status} />
                    </li>
                  ))}
                </ul>
                <div className="border-t border-slate-800 px-3 py-1.5 text-[10px] text-slate-600">
                  Checked {formatCheckedAt(health)}
                  {isFetching ? ' · refreshing…' : ''}
                </div>
              </div>
            )}
          </div>
        </div>

        <button
          type="button"
          onClick={() => refetch()}
          className="text-xs text-slate-500 hover:text-slate-300"
        >
          {isFetching ? 'Refreshing…' : 'Refresh health'}
        </button>
      </div>

      <ObservabilityPanel namespace={namespace} config={config} />
    </div>
  );
}

function formatCheckedAt(health: HealthReport) {
  const raw = (health as HealthReport & { checkedAt?: string }).checkedAt;
  if (!raw) return 'just now';
  try {
    return new Date(raw).toLocaleTimeString();
  } catch {
    return 'recently';
  }
}
