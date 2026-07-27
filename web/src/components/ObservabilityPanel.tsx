/**
 * Prometheus KPI strip and Grafana dashboard deep-links for a namespace or host.
 */
import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api, AppConfig, NamespaceMetrics, NamespaceMetricsResponse, PodKPI } from '../services/api';

/** Props for {@link ObservabilityPanel}. */
export interface ObservabilityPanelProps {
  namespace: string;
  config?: AppConfig;
  /** When set, aggregate KPIs for these pod or workload names (host panel). */
  podNames?: string[];
  /** Reduced padding and single-column KPI grid for embedded panels. */
  compact?: boolean;
}

/**
 * Prometheus-backed inference KPIs, saturation badge, and Grafana dashboard links.
 */
export function ObservabilityPanel({ namespace, config, podNames, compact }: ObservabilityPanelProps) {
  const [menuOpen, setMenuOpen] = useState(false);

  // Always fetch namespace-wide metrics so host panels share one cache and
  // survive pod rename / restart mismatches. Filter client-side.
  const { data, isLoading, isFetching, isError, error } = useQuery({
    queryKey: ['metrics', namespace],
    queryFn: () => api.getMetrics(namespace),
    refetchInterval: 15000,
    retry: 2,
    // Keep last good series so sparklines don't blank while refetching.
    placeholderData: (prev) => prev,
  });

  const metrics = data?.metrics;
  const dashboards = data?.grafanaDashboards || config?.grafanaDashboards || {};
  const hasGrafana = !!(config?.grafanaBaseUrl || data?.grafanaBaseUrl);
  const promEnabled = !!(config?.prometheusEnabled || metrics?.enabled);

  const hostAgg = useMemo(() => {
    if (!podNames?.length || !metrics?.byPod?.length) return null;
    const rows = matchPodRows(metrics.byPod, podNames);
    if (!rows.length) return null;
    return aggregatePods(rows);
  }, [metrics?.byPod, podNames]);

  const display = useMemo(
    () => buildDisplay(metrics, hostAgg, !!podNames?.length),
    [metrics, hostAgg, podNames?.length],
  );

  if (!promEnabled && !hasGrafana) {
    return (
      <div className={compact ? 'text-xs text-slate-500' : 'rounded-lg border border-slate-800 bg-slate-900/60 px-3 py-2 text-xs text-slate-400'}>
        Observability not configured.{' '}
        <Link className="text-blue-400 underline" to={`/settings?ns=${namespace}`}>
          Open Settings
        </Link>{' '}
        to set Prometheus / Grafana URLs (live apply), or see{' '}
        <span className="text-slate-300">docs/observability.md</span>.
      </div>
    );
  }

  return (
    <div
      className={
        compact
          ? 'space-y-2'
          : 'rounded-lg border border-slate-800 bg-slate-900/80 px-3 py-2.5'
      }
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className="text-xs text-slate-400 shrink-0">Inference load</span>
          <SaturationBadge saturation={display.saturation} />
          {isError && (
            <span className="text-[10px] text-amber-400 truncate" title={(error as Error)?.message}>
              {(error as Error)?.message || 'metrics error'}
            </span>
          )}
          {metrics?.status === 'error' && (
            <span className="text-[10px] text-amber-400 truncate" title={metrics.message}>
              {metrics.message}
            </span>
          )}
          {metrics?.status === 'ok' && metrics.message && (
            <span className="text-[10px] text-slate-500 truncate">{metrics.message}</span>
          )}
          {podNames?.length && !hostAgg && metrics?.status === 'ok' && (
            <span className="text-[10px] text-slate-500 truncate" title={podNames.join(', ')}>
              no scrape for this host yet
            </span>
          )}
          {isLoading && !metrics && (
            <span className="text-[10px] text-slate-500">Loading metrics…</span>
          )}
          {isFetching && metrics && (
            <span className="text-[10px] text-slate-600">…</span>
          )}
        </div>

        {hasGrafana && Object.keys(dashboards).length > 0 && (
          <div className="relative">
            <button
              type="button"
              className="text-xs text-sky-400 hover:text-sky-300"
              onClick={() => setMenuOpen((v) => !v)}
            >
              Open in Grafana ▾
            </button>
            {menuOpen && (
              <>
                <button
                  type="button"
                  className="fixed inset-0 z-30 cursor-default"
                  aria-label="Close Grafana menu"
                  onClick={() => setMenuOpen(false)}
                />
                <ul className="absolute right-0 z-40 mt-1 w-56 rounded-md border border-slate-700 bg-slate-900 py-1 shadow-xl text-xs">
                  {dashboardEntries(dashboards).map(([key, href]) => (
                    <li key={key}>
                      <a
                        href={withNamespace(href, namespace)}
                        target="_blank"
                        rel="noreferrer"
                        className="block px-3 py-1.5 text-slate-200 hover:bg-slate-800"
                        onClick={() => setMenuOpen(false)}
                      >
                        {dashboardLabel(key)}
                      </a>
                    </li>
                  ))}
                </ul>
              </>
            )}
          </div>
        )}
      </div>

      {promEnabled && (
        <div className={`grid gap-2 ${compact ? 'grid-cols-1' : 'grid-cols-3'}`}>
          <Kpi
            label="Running"
            value={fmtNum(display.running)}
            series={hostAgg ? undefined : metrics?.series?.requestsRunning}
            hint="vllm:num_requests_running"
            unit="count"
          />
          <Kpi
            label="Waiting"
            value={fmtNum(display.waiting)}
            series={hostAgg ? undefined : metrics?.series?.requestsWaiting}
            hint="vllm:num_requests_waiting"
            unit="count"
            warn={typeof display.waiting === 'number' && display.waiting >= 1}
          />
          <Kpi
            label="KV cache"
            value={fmtPct(display.kv)}
            series={hostAgg ? undefined : metrics?.series?.kvCacheUsagePerc}
            hint="vllm:kv_cache_usage_perc"
            unit="percent"
            warn={typeof display.kv === 'number' && display.kv >= 85}
          />
        </div>
      )}
    </div>
  );
}

function buildDisplay(
  metrics: NamespaceMetrics | undefined,
  hostAgg: PodKPI | null,
  hostScoped: boolean,
) {
  if (hostAgg) {
    return {
      running: hostAgg.requestsRunning ?? 0,
      waiting: hostAgg.requestsWaiting ?? 0,
      kv: hostAgg.kvCacheUsagePerc ?? 0,
      saturation: deriveLocalSaturation({
        pod: hostAgg.pod,
        requestsRunning: hostAgg.requestsRunning ?? 0,
        requestsWaiting: hostAgg.requestsWaiting ?? 0,
        kvCacheUsagePerc: hostAgg.kvCacheUsagePerc ?? 0,
      }),
    };
  }

  if (hostScoped) {
    // Selected host but no matching scrape series yet.
    return {
      running: undefined,
      waiting: undefined,
      kv: undefined,
      saturation: 'unknown',
    };
  }

  if (!metrics || metrics.status === 'disabled') {
    return {
      running: undefined,
      waiting: undefined,
      kv: undefined,
      saturation: 'unknown',
    };
  }

  // Prefer server saturation, but recompute if it stayed "unknown" while values exist.
  const running = metrics.requestsRunning;
  const waiting = metrics.requestsWaiting;
  const kv = metrics.kvCacheUsagePerc;
  let saturation = metrics.saturation || 'unknown';
  if (saturation === 'unknown' && (running != null || waiting != null || kv != null || (metrics.byPod?.length ?? 0) > 0)) {
    saturation = deriveLocalSaturation({
      pod: 'namespace',
      requestsRunning: running ?? 0,
      requestsWaiting: waiting ?? 0,
      kvCacheUsagePerc: kv ?? 0,
    });
  }

  return { running, waiting, kv, saturation };
}

/** Match Prometheus pod series to topology pod / workload names. */
function matchPodRows(byPod: PodKPI[], podNames: string[]): PodKPI[] {
  const names = podNames.map((n) => n.trim()).filter(Boolean);
  if (!names.length) return [];
  return byPod.filter((p) =>
    names.some((name) => {
      if (p.pod === name) return true;
      // deployment name → pod: vllm-llm-d-1 → vllm-llm-d-1-7dcdf645c-28w7l
      if (p.pod.startsWith(`${name}-`)) return true;
      // partial / stale hash: share the app prefix (vllm-llm-d-1)
      const a = podAppPrefix(p.pod);
      const b = podAppPrefix(name);
      return !!a && a === b;
    }),
  );
}

function podAppPrefix(name: string): string {
  // Strip replicaset + pod hash suffixes when present (name-rsHash-podHash).
  const parts = name.split('-');
  if (parts.length >= 3) {
    const last = parts[parts.length - 1];
    const prev = parts[parts.length - 2];
    if (/^[a-z0-9]{4,10}$/i.test(last) && /^[a-z0-9]{4,10}$/i.test(prev)) {
      return parts.slice(0, -2).join('-');
    }
  }
  return name;
}

function Kpi({
  label,
  value,
  series,
  hint,
  warn,
  unit,
}: {
  label: string;
  value: string;
  series?: { t: number; v: number }[];
  hint: string;
  warn?: boolean;
  unit: 'count' | 'percent';
}) {
  return (
    <div
      className={`rounded border px-2.5 py-2 ${
        warn ? 'border-amber-800/80 bg-amber-950/30' : 'border-slate-800 bg-slate-950/50'
      }`}
      title={hint}
    >
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-[10px] uppercase tracking-wide text-slate-500">{label}</span>
        <span className={`text-sm font-semibold tabular-nums ${warn ? 'text-amber-300' : 'text-slate-100'}`}>
          {value}
        </span>
      </div>
      <MiniChart points={series || []} unit={unit} className="mt-1.5" />
    </div>
  );
}

/** Compact 15m chart with explicit y-range and time labels so idle ≠ "empty". */
function MiniChart({
  points,
  unit,
  className,
}: {
  points: { t: number; v: number }[];
  unit: 'count' | 'percent';
  className?: string;
}) {
  const chart = useMemo(() => buildChartGeometry(points, unit), [points, unit]);

  return (
    <div className={className}>
      <div className="flex gap-1">
        <div className="flex flex-col justify-between w-7 shrink-0 text-[9px] leading-none tabular-nums text-slate-500 text-right py-0.5">
          <span>{chart.yMaxLabel}</span>
          <span>{chart.yMinLabel}</span>
        </div>
        <div className="flex-1 min-w-0">
          <svg
            viewBox={`0 0 ${chart.w} ${chart.h}`}
            preserveAspectRatio="none"
            className="h-10 w-full text-sky-400"
            role="img"
            aria-label={`Last 15 minutes, ${chart.yMinLabel} to ${chart.yMaxLabel}`}
          >
            {/* Baseline / mid guides */}
            <line
              x1={0}
              x2={chart.w}
              y1={chart.h - 1}
              y2={chart.h - 1}
              stroke="currentColor"
              strokeOpacity={0.15}
              strokeWidth={1}
              vectorEffect="non-scaling-stroke"
            />
            <line
              x1={0}
              x2={chart.w}
              y1={chart.h / 2}
              y2={chart.h / 2}
              stroke="currentColor"
              strokeOpacity={0.08}
              strokeWidth={1}
              strokeDasharray="2 2"
              vectorEffect="non-scaling-stroke"
            />
            {chart.path && (
              <path
                d={chart.path}
                fill="none"
                stroke="currentColor"
                strokeWidth={1.5}
                vectorEffect="non-scaling-stroke"
              />
            )}
            {/* Current value marker */}
            {chart.last && (
              <circle
                cx={chart.last.x}
                cy={chart.last.y}
                r={1.8}
                fill="currentColor"
              />
            )}
          </svg>
          <div className="flex justify-between text-[9px] leading-none text-slate-600 mt-0.5">
            <span>−15m</span>
            <span>now</span>
          </div>
        </div>
      </div>
    </div>
  );
}

function buildChartGeometry(points: { t: number; v: number }[], unit: 'count' | 'percent') {
  const w = 100;
  const h = 36;
  const padTop = 3;
  const padBottom = 3;

  const vals = points.map((p) => p.v);
  const dataMax = vals.length ? Math.max(...vals) : 0;
  const dataMin = vals.length ? Math.min(...vals) : 0;

  // Always include 0; use a stable floor for the y-max so idle charts aren't
  // auto-scaled into an invisible hairline at the bottom.
  let yMin = Math.min(0, dataMin);
  let yMax = Math.max(dataMax, yMin);
  if (unit === 'percent') {
    yMax = Math.max(yMax, 1); // at least 0–1% visible scale when idle
    if (yMax < 10 && dataMax <= 1) yMax = 10; // small activity still readable
    if (dataMax >= 50) yMax = Math.max(yMax, 100);
  } else {
    yMax = Math.max(yMax, 1); // at least 0–1 requests
  }
  if (yMax === yMin) yMax = yMin + 1;

  const span = yMax - yMin;
  const innerH = h - padTop - padBottom;

  const yAt = (v: number) => padTop + innerH - ((v - yMin) / span) * innerH;

  let path = '';
  let last: { x: number; y: number } | null = null;
  if (points.length >= 2) {
    path = points
      .map((p, i) => {
        const x = (i / (points.length - 1)) * w;
        const y = yAt(p.v);
        return `${i === 0 ? 'M' : 'L'}${x.toFixed(2)},${y.toFixed(2)}`;
      })
      .join(' ');
    const lp = points[points.length - 1];
    last = { x: w, y: yAt(lp.v) };
  } else if (points.length === 1) {
    const y = yAt(points[0].v);
    path = `M0,${y.toFixed(2)} L${w},${y.toFixed(2)}`;
    last = { x: w, y };
  } else {
    // No samples yet — draw idle baseline at 0.
    const y = yAt(0);
    path = `M0,${y.toFixed(2)} L${w},${y.toFixed(2)}`;
    last = { x: w, y };
  }

  const fmtY = (v: number) => {
    if (unit === 'percent') return `${v >= 10 ? Math.round(v) : Number(v.toFixed(1))}%`;
    return Number.isInteger(v) ? String(v) : v.toFixed(1);
  };

  return {
    w,
    h,
    path,
    last,
    yMinLabel: fmtY(yMin),
    yMaxLabel: fmtY(yMax),
  };
}

function SaturationBadge({ saturation }: { saturation: string }) {
  const map: Record<string, string> = {
    ok: 'bg-emerald-900/50 text-emerald-300 border-emerald-800',
    warning: 'bg-amber-900/50 text-amber-300 border-amber-800',
    critical: 'bg-red-900/50 text-red-300 border-red-800',
    unknown: 'bg-slate-800 text-slate-400 border-slate-700',
    disabled: 'bg-slate-800 text-slate-500 border-slate-700',
  };
  const cls = map[saturation] || map.unknown;
  return (
    <span className={`inline-flex items-center rounded border px-1.5 py-0.5 text-[10px] uppercase tracking-wide ${cls}`}>
      {saturation === 'ok' ? 'load ok' : saturation}
    </span>
  );
}

function aggregatePods(rows: PodKPI[]): PodKPI {
  let running = 0;
  let waiting = 0;
  let kvSum = 0;
  let kvN = 0;
  let hasR = false;
  let hasW = false;
  for (const r of rows) {
    if (typeof r.requestsRunning === 'number') {
      running += r.requestsRunning;
      hasR = true;
    }
    if (typeof r.requestsWaiting === 'number') {
      waiting += r.requestsWaiting;
      hasW = true;
    }
    if (typeof r.kvCacheUsagePerc === 'number') {
      kvSum += r.kvCacheUsagePerc;
      kvN++;
    }
  }
  return {
    pod: 'aggregate',
    requestsRunning: hasR ? running : 0,
    requestsWaiting: hasW ? waiting : 0,
    kvCacheUsagePerc: kvN ? kvSum / kvN : 0,
  };
}

function deriveLocalSaturation(p: PodKPI): string {
  const waiting = p.requestsWaiting;
  const kv = p.kvCacheUsagePerc;
  if (waiting == null && kv == null && p.requestsRunning == null) return 'unknown';
  if ((waiting != null && waiting >= 5) || (kv != null && kv >= 95)) return 'critical';
  if ((waiting != null && waiting >= 1) || (kv != null && kv >= 85)) return 'warning';
  return 'ok';
}

function fmtNum(v?: number | null) {
  if (v == null || Number.isNaN(v)) return '—';
  return Number.isInteger(v) ? String(v) : v.toFixed(1);
}

function fmtPct(v?: number | null) {
  if (v == null || Number.isNaN(v)) return '—';
  return `${v.toFixed(1)}%`;
}

function dashboardLabel(key: string) {
  const labels: Record<string, string> = {
    vllmOverview: 'vLLM overview',
    failureSaturation: 'Failure & saturation',
    diagnosticDrilldown: 'Diagnostic drill-down',
    kvCache: 'KV cache / performance',
    inferenceGateway: 'Inference gateway (EPP)',
    pdCoordinator: 'P/D coordinator',
  };
  return labels[key] || key;
}

const PRIMARY_DASHBOARDS = [
  'vllmOverview',
  'failureSaturation',
  'kvCache',
  'inferenceGateway',
  'diagnosticDrilldown',
];

function dashboardEntries(dashboards: Record<string, string>) {
  const entries = Object.entries(dashboards).filter(([, href]) => !!href);
  entries.sort((a, b) => {
    const ia = PRIMARY_DASHBOARDS.indexOf(a[0]);
    const ib = PRIMARY_DASHBOARDS.indexOf(b[0]);
    return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib);
  });
  return entries;
}

function withNamespace(href: string, namespace: string) {
  if (!href || !namespace) return href;
  try {
    const u = new URL(href, window.location.origin);
    if (!u.searchParams.get('var-namespace')) {
      u.searchParams.set('var-namespace', namespace);
    }
    if (!u.searchParams.get('orgId')) {
      u.searchParams.set('orgId', '1');
    }
    if (/^https?:/i.test(href)) return u.toString();
    return u.pathname + u.search;
  } catch {
    return href;
  }
}

/** Re-export of metrics API response type for topology consumers. */
export type { NamespaceMetricsResponse };
