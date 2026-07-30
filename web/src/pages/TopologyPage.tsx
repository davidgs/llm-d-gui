/**
 * Topology fleet map and full-graph views for cluster discovery and host detail.
 *
 * The fleet map supports a draggable canvas, resizable details panel, and
 * per-host observability / model-change controls.
 */
import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import { useMutation, useQuery } from '@tanstack/react-query';
import { api, AppConfig, TopologyEdge, TopologyGraph, TopologyNode } from '../services/api';
import { StatusBadge } from '../components/StatusBadge';
import { ObservabilityPanel } from '../components/ObservabilityPanel';
import {
  COL_IDLE,
  COL_MODEL,
  COL_PLATFORM,
  COL_ROUTER,
  COL_SERVER,
  UNDER_LINK_LABELS,
  bezierPath,
  linkEndpoints,
  platformRank,
  workloadDisplayRank,
  type Pos,
} from '../lib/fleetLayout';

/** Outlet context from {@link Layout}: selected namespace and live app config. */
interface Ctx { namespace: string; config?: AppConfig }

/** Aggregated host card shown on the fleet map and details panel. */
interface HostCard {
  id: string;
  name: string;
  /** Kubernetes node Ready/NotReady */
  nodeStatus?: string;
  /** Serving / workload health shown in the UI */
  status?: string;
  roles: string[];
  internalIP?: string;
  workloads: {
    name: string;
    role: string;
    model?: string;
    podName?: string;
    podReady?: string;
    podStatus?: string;
    reason?: string;
    message?: string;
    restarts?: number;
    namespace?: string;
  }[];
  models: string[];
  primaryRole: 'router' | 'model-server' | 'monitoring' | 'mixed' | 'idle';
}

interface CanvasCard {
  id: string;
  type: 'host' | 'pool' | 'model' | 'platform';
  host?: HostCard;
  pool?: TopologyNode;
  model?: TopologyNode;
  platform?: TopologyNode;
  w: number;
  h: number;
}

interface CanvasLink {
  id: string;
  source: string;
  target: string;
  label: string;
  color: string;
}

const CARD_W = 256;
const HOST_H = 160;
const POOL_H = 104;
const MODEL_H = 120;
const PLATFORM_H = 112;

const LAYOUT_STORAGE_PREFIX = 'llm-d-gui:fleet-layout:';

const ACCESSORY_ROLES = new Set(['node-exporter', 'device-plugin']);
const MONITORING_ROLES = new Set([
  'prometheus', 'grafana', 'alertmanager', 'monitoring', 'operator',
]);
const SERVER_ROLES = new Set(['model-server', 'prefill', 'decode']);

function isMonitoringRole(role: string) {
  return MONITORING_ROLES.has(role);
}
function isServerRole(role: string) {
  return SERVER_ROLES.has(role);
}
function isRouterRole(role: string) {
  return role.includes('router') || role === 'gateway';
}

function layoutStorageKey(namespace: string) {
  return `${LAYOUT_STORAGE_PREFIX}${namespace}`;
}

function loadLayout(namespace: string, cards: CanvasCard[]): Record<string, Pos> {
  const base = defaultLayout(cards);
  try {
    const raw = localStorage.getItem(layoutStorageKey(namespace));
    if (!raw) return base;
    const saved = JSON.parse(raw) as Record<string, Pos>;
    const out = { ...base };
    for (const c of cards) {
      const p = saved[c.id];
      if (p && typeof p.x === 'number' && typeof p.y === 'number') {
        out[c.id] = p;
      }
    }
    return out;
  } catch {
    return base;
  }
}

function saveLayout(namespace: string, positions: Record<string, Pos>) {
  try {
    localStorage.setItem(layoutStorageKey(namespace), JSON.stringify(positions));
  } catch {
    /* ignore quota / private mode */
  }
}

function clearLayout(namespace: string) {
  try {
    localStorage.removeItem(layoutStorageKey(namespace));
  } catch {
    /* ignore */
  }
}

function deriveHosts(graph: TopologyGraph): HostCard[] {
  const byId = new Map(graph.nodes.map((n) => [n.id, n]));
  const edges = graph.edges;

  const podsOnNode = (nodeId: string) =>
    edges
      .filter((e) => e.type === 'runs_on' && e.target === nodeId)
      .map((e) => byId.get(e.source))
      .filter((n): n is TopologyNode => !!n && n.kind === 'Pod');

  const workloadForPod = (pod: TopologyNode) => {
    const owned = edges.find((e) => e.type === 'owned_by' && e.source === pod.id);
    return owned ? byId.get(owned.target) : undefined;
  };

  return graph.nodes
    .filter((n) => n.kind === 'Node')
    .map((node) => {
      const pods = podsOnNode(node.id);
      const workloads = pods.map((pod) => {
        const wl = workloadForPod(pod);
        const role = pod.role || wl?.role || 'unknown';
        const model = pod.model || wl?.model;
        return {
          name: wl?.name || pod.name,
          role,
          model,
          podName: pod.name,
          podReady: pod.ready || wl?.ready,
          podStatus: pod.status || wl?.status,
          reason: typeof pod.metadata?.reason === 'string' ? pod.metadata.reason : undefined,
          message: typeof pod.metadata?.message === 'string' ? pod.metadata.message : undefined,
          restarts: typeof pod.metadata?.restarts === 'number' ? pod.metadata.restarts : undefined,
          namespace: pod.namespace || wl?.namespace,
        };
      });

      workloads.sort(
        (a, b) =>
          workloadDisplayRank(a.role) - workloadDisplayRank(b.role)
          || a.name.localeCompare(b.name),
      );

      const models = [...new Set(workloads.map((w) => w.model).filter(Boolean) as string[])];
      const roleSet = [...new Set(workloads.map((w) => w.role).filter(Boolean))];
      const significant = roleSet.filter((r) => !ACCESSORY_ROLES.has(r));
      const hasRouter = significant.some(isRouterRole);
      const hasServer = significant.some(isServerRole);
      const hasMonitoring = significant.some(isMonitoringRole);

      // Prefer explicit node labels (llm-d.ai/role) over whatever happened to
      // schedule here — e.g. Grafana on a Jetson must not rebrand it Observability.
      const labelRole = (node.labels?.['llm-d.ai/role'] || '').toLowerCase();
      let primaryRole: HostCard['primaryRole'] = 'idle';
      if (labelRole === 'router' || labelRole === 'gateway') {
        primaryRole = hasServer ? 'mixed' : 'router';
      } else if (labelRole === 'model-server' || labelRole === 'prefill' || labelRole === 'decode') {
        // Node purpose is model serving even if monitoring accidentally scheduled here.
        primaryRole = hasRouter ? 'mixed' : 'model-server';
      } else {
        const cats = [hasRouter, hasServer, hasMonitoring].filter(Boolean).length;
        if (cats > 1) primaryRole = 'mixed';
        else if (hasRouter) primaryRole = 'router';
        else if (hasServer) primaryRole = 'model-server';
        else if (hasMonitoring) primaryRole = 'monitoring';
      }

      const nodeRoles = (node.metadata?.roles as string[] | undefined) || [];
      const roles = [...new Set([
        ...roleSet,
        ...nodeRoles,
        ...(labelRole ? [labelRole] : []),
      ])];

      const card: HostCard = {
        id: node.id,
        name: node.name,
        nodeStatus: node.status,
        roles,
        internalIP: node.metadata?.internalIP as string | undefined,
        workloads,
        models,
        primaryRole,
      };
      card.status = hostServingStatus(card);
      return card;
    })
    .sort((a, b) => {
      const order = { router: 0, mixed: 1, 'model-server': 2, monitoring: 3, idle: 4 };
      return order[a.primaryRole] - order[b.primaryRole] || a.name.localeCompare(b.name);
    });
}

function roleLabel(role: string) {
  switch (role) {
    case 'model-server': return 'Model server';
    case 'router-epp': return 'Router (EPP)';
    case 'prefill': return 'Prefill';
    case 'decode': return 'Decode';
    case 'control-plane': return 'Control plane';
    case 'prometheus': return 'Prometheus';
    case 'grafana': return 'Grafana';
    case 'alertmanager': return 'Alertmanager';
    case 'monitoring': return 'Monitoring';
    case 'operator': return 'Operator';
    case 'node-exporter': return 'Node exporter';
    case 'device-plugin': return 'GPU device plugin';
    case 'redis': return 'Redis';
    case 'benchmark': return 'Benchmark';
    default: return role;
  }
}

function parseReady(ready?: string): { ready: number; total: number } {
  if (!ready || !ready.includes('/')) return { ready: 0, total: 0 };
  const [a, b] = ready.split('/').map((n) => Number(n));
  return { ready: Number.isFinite(a) ? a : 0, total: Number.isFinite(b) ? b : 0 };
}

const FAIL_STATUSES = new Set([
  'Error', 'Failed', 'CrashLoopBackOff', 'ImagePullBackOff', 'ErrImagePull',
  'OOMKilled', 'CreateContainerConfigError',
]);

function workloadHealthy(w: HostCard['workloads'][number]): boolean {
  const { ready, total } = parseReady(w.podReady);
  if (w.podStatus && FAIL_STATUSES.has(w.podStatus)) return false;
  if (w.podStatus === 'NotReady' || w.podStatus === 'Unavailable' || w.podStatus === 'Pending') return false;
  if (total > 0 && ready < total) return false;
  if (total > 0 && ready === 0) return false;
  return ready > 0 || (total === 0 && w.podStatus === 'Ready');
}

function significantWorkloads(workloads: HostCard['workloads']) {
  return workloads.filter((w) => w.role && !ACCESSORY_ROLES.has(w.role));
}

function hostServingStatus(host: HostCard): string {
  const sig = significantWorkloads(host.workloads);
  if (sig.length === 0) {
    return host.nodeStatus === 'Ready' ? 'Idle' : (host.nodeStatus || 'Idle');
  }
  if (sig.every(workloadHealthy)) return 'Ready';
  if (sig.some((w) => FAIL_STATUSES.has(w.podStatus || '') || FAIL_STATUSES.has(w.reason || ''))) {
    return 'Failed';
  }
  if (sig.some((w) => {
    const { ready, total } = parseReady(w.podReady);
    return total > 0 && ready === 0;
  })) {
    return 'Unavailable';
  }
  return 'Degraded';
}

function footerTone(host: HostCard): { bg: string; label: string } {
  const sig = significantWorkloads(host.workloads);
  const readyHint = sig.map((w) => w.podReady).filter(Boolean)[0];
  const status = host.status || hostServingStatus(host);

  // Device plugin / node-exporter alone is not an llm-d deployment.
  if (sig.length === 0) {
    if (host.primaryRole === 'model-server') {
      return { bg: 'bg-slate-700', label: 'Capacity · idle (no model server)' };
    }
    if (host.primaryRole === 'router') {
      return { bg: 'bg-slate-700', label: 'Capacity · idle (no router)' };
    }
    return { bg: 'bg-slate-700', label: host.nodeStatus === 'Ready' ? 'Node · Ready' : 'Idle' };
  }

  if (status === 'Failed') {
    const reason = sig.find((w) => FAIL_STATUSES.has(w.podStatus || '') || w.reason)?.podStatus
      || sig.find((w) => w.reason)?.reason
      || 'Error';
    return { bg: 'bg-red-700', label: `Failed · ${reason}${readyHint ? ` · ${readyHint}` : ''}` };
  }
  if (status === 'Unavailable' || status === 'NotReady') {
    return { bg: 'bg-amber-700', label: `Unavailable${readyHint ? ` · ${readyHint}` : ''}` };
  }
  if (status === 'Degraded' || status === 'Pending') {
    return { bg: 'bg-amber-700', label: `Degraded${readyHint ? ` · ${readyHint}` : ''}` };
  }
  if (host.primaryRole === 'router') {
    return { bg: 'bg-violet-700', label: `Router · Ready${readyHint ? ` · ${readyHint}` : ''}` };
  }
  if (host.primaryRole === 'monitoring') {
    return { bg: 'bg-fuchsia-800', label: `Observability · Ready${readyHint ? ` · ${readyHint}` : ''}` };
  }
  if (host.primaryRole === 'mixed') {
    return { bg: 'bg-amber-700', label: `Mixed · Ready${readyHint ? ` · ${readyHint}` : ''}` };
  }
  return { bg: 'bg-emerald-700', label: `Serving · Ready${readyHint ? ` · ${readyHint}` : ''}` };
}

function defaultLayout(cards: CanvasCard[]): Record<string, Pos> {
  const pos: Record<string, Pos> = {};
  let routerY = 72;
  let serverY = 72;
  let modelY = 72;
  let platformY = 72;
  let idleY = 72;

  // Stable column packing: process lanes in visual order, platforms by rank.
  const ordered = [...cards].sort((a, b) => {
    const lane = (c: CanvasCard) => {
      if (c.type === 'pool' || (c.type === 'host' && (c.host!.primaryRole === 'router' || c.host!.primaryRole === 'mixed'))) return 0;
      if (c.type === 'host' && c.host!.primaryRole === 'model-server') return 1;
      if (c.type === 'model') return 2;
      if (c.type === 'platform' || (c.type === 'host' && c.host!.primaryRole === 'monitoring')) return 3;
      return 4;
    };
    const d = lane(a) - lane(b);
    if (d !== 0) return d;
    if (a.type === 'platform' || b.type === 'platform') {
      return platformRank(a.platform?.role) - platformRank(b.platform?.role)
        || (a.platform?.name || a.host?.name || '').localeCompare(b.platform?.name || b.host?.name || '');
    }
    return (a.host?.name || a.pool?.name || a.model?.name || a.id)
      .localeCompare(b.host?.name || b.pool?.name || b.model?.name || b.id);
  });

  for (const c of ordered) {
    if (c.type === 'model') {
      pos[c.id] = { x: COL_MODEL, y: modelY };
      modelY += c.h + 28;
    } else if (c.type === 'platform' || (c.type === 'host' && c.host!.primaryRole === 'monitoring')) {
      pos[c.id] = { x: COL_PLATFORM, y: platformY };
      platformY += c.h + 28;
    } else if (c.type === 'pool' || (c.type === 'host' && (c.host!.primaryRole === 'router' || c.host!.primaryRole === 'mixed'))) {
      pos[c.id] = { x: COL_ROUTER, y: routerY };
      routerY += c.h + 28;
    } else if (c.type === 'host' && c.host!.primaryRole === 'model-server') {
      pos[c.id] = { x: COL_SERVER, y: serverY };
      serverY += c.h + 28;
    } else {
      pos[c.id] = { x: COL_IDLE, y: idleY };
      idleY += c.h + 28;
    }
  }
  return pos;
}

/**
 * Builds fleet-map canvas cards and Bezier links from a topology graph.
 *
 * @param graph - Cluster topology from the API.
 * @param namespace - Active namespace for synthesized model node IDs.
 * @returns Cards, inter-card links, and derived host summaries for the details panel.
 */
function buildCanvas(graph: TopologyGraph, namespace: string) {
  const hosts = deriveHosts(graph);
  const poolNodes = graph.nodes.filter((n) => n.kind === 'InferencePool');

  // Prefer topology Model nodes; also synthesize from host labels so mixed-model fleets work.
  const modelByName = new Map<string, TopologyNode>();
  for (const m of graph.nodes.filter((n) => n.kind === 'Model')) {
    modelByName.set(m.name, m);
  }
  for (const h of hosts) {
    for (const name of h.models) {
      if (!modelByName.has(name)) {
        modelByName.set(name, {
          id: `model/${namespace}/${name}`,
          kind: 'Model',
          name,
          namespace,
          status: 'Ready',
          model: name,
        });
      }
    }
  }

  const modelCards: CanvasCard[] = [...modelByName.values()].map((m) => ({
    id: m.id,
    type: 'model' as const,
    model: m,
    w: CARD_W,
    h: MODEL_H,
  }));

  // Platform / observability workloads (Prometheus, Grafana, …) as their own cards.
  const platformWorkloads = graph.nodes
    .filter(
      (n) =>
        n.kind === 'Workload' &&
        !!n.role &&
        (MONITORING_ROLES.has(n.role) || n.role === 'redis'),
    )
    .sort(
      (a, b) =>
        platformRank(a.role) - platformRank(b.role) || a.name.localeCompare(b.name),
    );
  const platformCards: CanvasCard[] = platformWorkloads.map((w) => ({
    id: w.id,
    type: 'platform' as const,
    platform: w,
    w: CARD_W,
    h: PLATFORM_H,
  }));

  const cards: CanvasCard[] = [
    ...hosts
      .filter((h) => h.primaryRole === 'router' || h.primaryRole === 'mixed')
      .map((h) => ({ id: h.id, type: 'host' as const, host: h, w: CARD_W, h: HOST_H })),
    ...poolNodes.map((p) => ({
      id: p.id,
      type: 'pool' as const,
      pool: p,
      w: CARD_W,
      h: POOL_H,
    })),
    ...hosts
      .filter((h) => h.primaryRole === 'model-server')
      .map((h) => ({ id: h.id, type: 'host' as const, host: h, w: CARD_W, h: HOST_H })),
    ...modelCards,
    ...platformCards,
    ...hosts
      .filter((h) => h.primaryRole === 'monitoring')
      .map((h) => ({ id: h.id, type: 'host' as const, host: h, w: CARD_W, h: HOST_H })),
    ...hosts
      .filter((h) => h.primaryRole === 'idle')
      .map((h) => ({ id: h.id, type: 'host' as const, host: h, w: CARD_W, h: HOST_H })),
  ];

  const routers = cards.filter((c) => c.type === 'host' && (c.host!.primaryRole === 'router' || c.host!.primaryRole === 'mixed'));
  const pools = cards.filter((c) => c.type === 'pool');
  // Kind / single-node fleets often run EPP + inference-sim on one "mixed" host.
  // Count those as servers when they advertise models or model-server workloads.
  const servers = cards.filter((c) => {
    if (c.type !== 'host' || !c.host) return false;
    if (c.host.primaryRole === 'model-server') return true;
    if (c.host.primaryRole !== 'mixed') return false;
    if ((c.host.models || []).length > 0) return true;
    return significantWorkloads(c.host.workloads || []).some(
      (w) => w.role === 'model-server' || w.role === 'decode' || w.role === 'prefill',
    );
  });
  const models = cards.filter((c) => c.type === 'model');
  const platforms = cards.filter((c) => c.type === 'platform');

  const links: CanvasLink[] = [];
  for (const r of routers) {
    for (const p of pools) {
      links.push({ id: `${r.id}->${p.id}`, source: r.id, target: p.id, label: 'fronts', color: '#a78bfa' });
    }
  }
  // Only draw router/pool → server "selects" when an InferencePool exists (or
  // servers actually run model workloads). Labeled empty capacity must not look routed.
  const activeServers = servers.filter(
    (s) => significantWorkloads(s.host?.workloads || []).length > 0,
  );
  if (pools.length > 0) {
    for (const src of pools) {
      for (const s of servers) {
        links.push({
          id: `${src.id}->${s.id}:selects`,
          source: src.id,
          target: s.id,
          label: 'selects',
          color: '#34d399',
        });
      }
    }
  } else if (activeServers.length > 0) {
    for (const r of routers) {
      for (const s of activeServers) {
        links.push({
          id: `${r.id}->${s.id}:selects`,
          source: r.id,
          target: s.id,
          label: 'selects',
          color: '#34d399',
        });
      }
    }
  }
  for (const s of servers) {
    for (const name of s.host?.models || []) {
      const m = models.find((c) => c.model?.name === name);
      if (!m) continue;
      links.push({
        id: `${s.id}->${m.id}:serves`,
        source: s.id,
        target: m.id,
        label: 'serves',
        color: '#38bdf8',
      });
    }
  }

  // Replica count for Model cards: prefer pod-level "serves" edges (one per
  // Running model-server pod). Host→model canvas links collapse multi-replica
  // Deployments onto a single Kind/mixed node and under-count.
  const servesByModel: Record<string, number> = {};
  for (const e of graph.edges) {
    if (e.type !== 'serves' || !e.source.startsWith('pod/')) continue;
    servesByModel[e.target] = (servesByModel[e.target] || 0) + 1;
  }
  for (const l of links) {
    if (l.label !== 'serves') continue;
    if (!servesByModel[l.target]) servesByModel[l.target] = 1;
  }

  // scrapes / visualizes from topology edges onto canvas cards
  const cardIds = new Set(cards.map((c) => c.id));
  const hostByPod = new Map<string, string>();
  for (const h of hosts) {
    for (const w of h.workloads) {
      if (!w.podName) continue;
      hostByPod.set(`pod/${w.namespace || namespace}/${w.podName}`, h.id);
      for (const n of graph.namespaces || [namespace]) {
        hostByPod.set(`pod/${n}/${w.podName}`, h.id);
      }
    }
  }

  const seenLinks = new Set(links.map((l) => l.id));
  const edgeColor = (type: string) => {
    switch (type) {
      case 'scrapes': return '#c084fc';
      case 'visualizes': return '#f472b6';
      case 'notifies': return '#fb923c';
      case 'manages': return '#94a3b8';
      default: return '#94a3b8';
    }
  };
  for (const e of graph.edges) {
    if (
      e.type !== 'scrapes'
      && e.type !== 'visualizes'
      && e.type !== 'notifies'
      && e.type !== 'manages'
    ) {
      continue;
    }
    let src = e.source;
    let tgt = e.target;
    if (hostByPod.has(tgt)) tgt = hostByPod.get(tgt)!;
    if (hostByPod.has(src)) src = hostByPod.get(src)!;
    if (!cardIds.has(src) || !cardIds.has(tgt) || src === tgt) continue;
    const id = `${src}->${tgt}:${e.type}`;
    if (seenLinks.has(id)) continue;
    seenLinks.add(id);
    links.push({
      id,
      source: src,
      target: tgt,
      label: e.type,
      color: edgeColor(e.type),
    });
  }

  return { cards, links, hosts, servesByModel };
}

const DETAILS_WIDTH_KEY = 'llm-d-gui.topology.detailsWidth';
const DETAILS_WIDTH_DEFAULT = 360;
const DETAILS_WIDTH_MIN = 240;
const DETAILS_WIDTH_MAX = 720;

function loadDetailsWidth(): number {
  try {
    const raw = localStorage.getItem(DETAILS_WIDTH_KEY);
    const n = raw ? parseInt(raw, 10) : DETAILS_WIDTH_DEFAULT;
    if (!Number.isFinite(n)) return DETAILS_WIDTH_DEFAULT;
    return Math.min(DETAILS_WIDTH_MAX, Math.max(DETAILS_WIDTH_MIN, n));
  } catch {
    return DETAILS_WIDTH_DEFAULT;
  }
}

/**
 * Topology route: interactive fleet map or full graph view of llm-d workloads.
 *
 * Reads namespace from outlet context, polls topology, and supports host selection,
 * resizable details, serving settings, and persisted drag layout.
 */
export function TopologyPage() {
  const { namespace, config } = useOutletContext<Ctx>();
  const [selected, setSelected] = useState<HostCard | null>(null);
  const [view, setView] = useState<'map' | 'graph'>('map');
  const [layoutEpoch, setLayoutEpoch] = useState(0);
  const [settingsEditing, setSettingsEditing] = useState(false);
  const [detailsWidth, setDetailsWidth] = useState(loadDetailsWidth);
  const splitRef = useRef<HTMLDivElement>(null);
  const resizingRef = useRef(false);

  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['topology', namespace],
    queryFn: () => api.getTopology(namespace),
    // Pause polling while editing serving settings so form fields aren't fighting refreshes.
    refetchInterval: settingsEditing ? false : 10000,
  });

  const canvas = useMemo(
    () => (data ? buildCanvas(data, namespace) : null),
    [data, namespace],
  );

  useEffect(() => {
    if (!selected || !canvas) return;
    const next = canvas.hosts.find((h) => h.id === selected.id);
    if (next) setSelected(next);
  }, [canvas, selected?.id]);

  useEffect(() => {
    try {
      localStorage.setItem(DETAILS_WIDTH_KEY, String(detailsWidth));
    } catch {
      /* ignore */
    }
  }, [detailsWidth]);

  const onSplitPointerDown = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    resizingRef.current = true;
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
  }, []);

  const onSplitPointerMove = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    if (!resizingRef.current || !splitRef.current) return;
    const rect = splitRef.current.getBoundingClientRect();
    const next = Math.round(rect.right - e.clientX);
    setDetailsWidth(Math.min(DETAILS_WIDTH_MAX, Math.max(DETAILS_WIDTH_MIN, next)));
  }, []);

  const onSplitPointerUp = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    if (!resizingRef.current) return;
    resizingRef.current = false;
    try {
      e.currentTarget.releasePointerCapture(e.pointerId);
    } catch {
      /* ignore */
    }
    document.body.style.cursor = '';
    document.body.style.userSelect = '';
  }, []);

  return (
    <div>
      <div className="flex justify-between items-center mb-4">
        <div>
          <h2 className="text-2xl font-bold">Topology</h2>
          <p className="text-sm text-slate-400">
            Drag nodes on the canvas — Bezier links follow.
            {data?.namespaces?.length ? (
              <>
                {' '}Namespaces{' '}
                <code>{data.namespaces.join(', ')}</code>
              </>
            ) : (
              <>
                {' '}Namespace <code>{namespace}</code>
              </>
            )}
          </p>
        </div>
        <div className="flex gap-2 items-center">
          <div className="flex rounded border border-slate-700 overflow-hidden text-sm">
            <button
              className={`px-3 py-1.5 ${view === 'map' ? 'bg-slate-700 text-white' : 'bg-slate-900 text-slate-400'}`}
              onClick={() => setView('map')}
            >
              Fleet map
            </button>
            <button
              className={`px-3 py-1.5 ${view === 'graph' ? 'bg-slate-700 text-white' : 'bg-slate-900 text-slate-400'}`}
              onClick={() => setView('graph')}
            >
              Full graph
            </button>
          </div>
          {view === 'map' && (
            <button
              onClick={() => {
                clearLayout(namespace);
                setLayoutEpoch((n) => n + 1);
              }}
              className="px-3 py-1.5 bg-slate-800 rounded hover:bg-slate-700 text-sm"
            >
              Reset layout
            </button>
          )}
          <button
            onClick={() => refetch()}
            className="px-3 py-1.5 bg-slate-800 rounded hover:bg-slate-700 text-sm"
          >
            {isFetching ? 'Refreshing…' : 'Refresh'}
          </button>
        </div>
      </div>

      {isLoading && <p className="text-slate-400">Discovering cluster topology…</p>}
      {error && <p className="text-red-400">{(error as Error).message}</p>}

      {!isLoading && canvas && (data?.summary?.modelServers ?? 0) === 0 && (data?.summary?.routers ?? 0) === 0 && (
        <div className="mb-4 rounded-lg border border-slate-700 bg-slate-900/80 p-4 text-sm">
          <p className="font-medium text-slate-200">llm-d is not installed in this namespace</p>
          <p className="text-slate-400 mt-1">
            Health is <code className="text-slate-300">not_installed</code>. Cards below are cluster
            nodes (and GPU device plugin) — not a running llm-d fleet. Use Bootstrap to install
            platform + first model, or Deploy if infra already exists.
          </p>
          <div className="mt-3 flex gap-3">
            <Link className="text-blue-400 underline" to={`/bootstrap?ns=${namespace}`}>Bootstrap</Link>
            <Link className="text-blue-400 underline" to={`/deploy?ns=${namespace}`}>Deploy</Link>
          </div>
        </div>
      )}

      {!isLoading && canvas && view === 'map' && (
        <div ref={splitRef} className="flex gap-0 min-h-[480px]">
          <div className="min-w-0 flex-1">
            <FleetCanvas
              key={namespace}
              cards={canvas.cards}
              links={canvas.links}
              servesByModel={canvas.servesByModel}
              selectedId={selected?.id}
              onSelectHost={(h) => setSelected(h)}
              namespace={namespace}
              layoutEpoch={layoutEpoch}
            />
          </div>
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize details panel"
            aria-valuemin={DETAILS_WIDTH_MIN}
            aria-valuemax={DETAILS_WIDTH_MAX}
            aria-valuenow={detailsWidth}
            tabIndex={0}
            className="w-1.5 shrink-0 mx-1 cursor-col-resize rounded-full bg-slate-800 hover:bg-sky-600 active:bg-sky-500 touch-none"
            onPointerDown={onSplitPointerDown}
            onPointerMove={onSplitPointerMove}
            onPointerUp={onSplitPointerUp}
            onPointerCancel={onSplitPointerUp}
            onKeyDown={(e) => {
              if (e.key === 'ArrowLeft') {
                e.preventDefault();
                setDetailsWidth((w) => Math.min(DETAILS_WIDTH_MAX, w + 16));
              } else if (e.key === 'ArrowRight') {
                e.preventDefault();
                setDetailsWidth((w) => Math.max(DETAILS_WIDTH_MIN, w - 16));
              }
            }}
          />
          <aside
            className="bg-slate-900 border border-slate-800 rounded-lg p-4 text-sm shrink-0 overflow-auto"
            style={{ width: detailsWidth }}
          >
            <h3 className="font-semibold mb-3">Host details</h3>
            {!selected && <p className="text-slate-400">Select a node card.</p>}
            {selected && (
              <div className="space-y-3">
                <div className="text-lg font-medium">{selected.name}</div>
                {selected.status && <StatusBadge status={selected.status} />}
                {selected.nodeStatus && selected.nodeStatus !== selected.status && (
                  <Row label="Node" value={selected.nodeStatus} />
                )}
                {selected.internalIP && <Row label="IP" value={selected.internalIP} />}
                <Row label="Role" value={selected.roles.map(roleLabel).join(', ') || '—'} />
                {selected.models.length > 0 && (
                  <Row label="Serving" value={selected.models.join(', ')} />
                )}
                {(selected.primaryRole === 'model-server' ||
                  selected.primaryRole === 'mixed' ||
                  selected.workloads.some((w) =>
                    ['model-server', 'prefill', 'decode'].includes(w.role),
                  )) &&
                  selected.workloads.some((w) => w.podName) && (
                  <div>
                    <div className="text-slate-400 mb-1 text-xs">Host metrics</div>
                    <ObservabilityPanel
                      namespace={namespace}
                      config={config}
                      compact
                      podNames={[
                        ...selected.workloads.map((w) => w.podName).filter(Boolean) as string[],
                        ...selected.workloads.map((w) => w.name).filter(Boolean),
                      ]}
                    />
                  </div>
                )}
                {selected.workloads.some((w) => w.message || w.reason) && (
                  <div className="rounded border border-red-900/60 bg-red-950/40 px-2 py-2 text-xs text-red-200">
                    {selected.workloads.map((w) =>
                      (w.reason || w.message) ? (
                        <div key={w.name + (w.podName || '')}>
                          <div className="font-medium">{w.reason || w.podStatus || 'Error'}</div>
                          {w.message && <div className="mt-1 text-red-300/90 break-words">{w.message}</div>}
                          {typeof w.restarts === 'number' && w.restarts > 0 && (
                            <div className="mt-1 text-red-400">Restarts: {w.restarts}</div>
                          )}
                        </div>
                      ) : null,
                    )}
                  </div>
                )}
                <div>
                  <div className="text-slate-400 mb-1">Workloads</div>
                  {selected.workloads.length === 0 && (
                    <p className="text-slate-500 text-xs">Nothing scheduled on this node.</p>
                  )}
                  <ul className="space-y-2">
                    {selected.workloads.map((w) => (
                      <li key={w.name + (w.podName || '')} className="bg-slate-950 border border-slate-800 rounded p-2 text-xs">
                        <div className="font-medium">{w.name}</div>
                        <div className="text-slate-400">{roleLabel(w.role)}</div>
                        {w.namespace && w.namespace !== namespace && (
                          <div className="text-violet-300 mt-1">ns: {w.namespace}</div>
                        )}
                        {w.model && <div className="text-sky-300 mt-1">Model: {w.model}</div>}
                        {w.podName && (
                          <div className="text-slate-500 mt-1 truncate" title={w.podName}>
                            Pod: {w.podName}
                            {w.podReady ? ` · ${w.podReady}` : ''}
                          </div>
                        )}
                      </li>
                    ))}
                  </ul>
                </div>
                {selected.workloads.some((w) => w.podName) && (
                  <PodLogsPanel namespace={namespace} host={selected} />
                )}
                {(selected.primaryRole === 'model-server' || selected.primaryRole === 'mixed') && (
                  <ChangeModelPanel
                    namespace={namespace}
                    host={selected}
                    onChanged={() => refetch()}
                    onEditingChange={setSettingsEditing}
                  />
                )}
              </div>
            )}
          </aside>
        </div>
      )}

      {!isLoading && data && view === 'graph' && <FullGraph data={data} />}
    </div>
  );
}

/**
 * Draggable fleet-map canvas with SVG Bezier links between topology cards.
 *
 * @param props.cards - Positioned card models (hosts, pools, models, platform).
 * @param props.links - Directed edges drawn between card IDs.
 * @param props.selectedId - Host card ID highlighted in the details panel.
 * @param props.onSelectHost - Called on click (without drag) for host cards.
 * @param props.namespace - Used to persist card positions in localStorage.
 * @param props.layoutEpoch - Increment to reset layout to defaults.
 */
function FleetCanvas({
  cards,
  links,
  servesByModel,
  selectedId,
  onSelectHost,
  namespace,
  layoutEpoch,
}: {
  cards: CanvasCard[];
  links: CanvasLink[];
  servesByModel: Record<string, number>;
  selectedId?: string;
  onSelectHost: (h: HostCard) => void;
  namespace: string;
  layoutEpoch: number;
}) {
  const [positions, setPositions] = useState<Record<string, Pos>>(() => loadLayout(namespace, cards));
  const positionsRef = useRef(positions);
  positionsRef.current = positions;
  const dragRef = useRef<{
    id: string;
    ox: number;
    oy: number;
    moved: boolean;
  } | null>(null);
  const boardRef = useRef<HTMLDivElement>(null);
  const prevEpochRef = useRef(layoutEpoch);

  useEffect(() => {
    if (prevEpochRef.current !== layoutEpoch) {
      prevEpochRef.current = layoutEpoch;
      setPositions(defaultLayout(cards));
      return;
    }
    setPositions((prev) => {
      const defaults = defaultLayout(cards);
      const next = { ...prev };
      let changed = false;
      for (const c of cards) {
        if (!next[c.id]) {
          next[c.id] = defaults[c.id];
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [cards, layoutEpoch]);

  const cardById = useMemo(() => new Map(cards.map((c) => [c.id, c])), [cards]);

  const canvasSize = useMemo(() => {
    let maxX = 900;
    let maxY = 520;
    for (const c of cards) {
      const p = positions[c.id];
      if (!p) continue;
      maxX = Math.max(maxX, p.x + c.w + 80);
      maxY = Math.max(maxY, p.y + c.h + 160);
    }
    for (const l of links) {
      if (!UNDER_LINK_LABELS.has(l.label)) continue;
      const sp = positions[l.source];
      const tp = positions[l.target];
      const src = cardById.get(l.source);
      const tgt = cardById.get(l.target);
      if (!sp || !tp || !src || !tgt) continue;
      maxY = Math.max(maxY, Math.max(sp.y + src.h / 2, tp.y + tgt.h / 2) + 140);
    }
    return { width: maxX, height: maxY };
  }, [cards, positions, links, cardById]);

  const onPointerDown = useCallback((e: ReactPointerEvent, id: string) => {
    if (e.button !== 0) return;
    const p = positions[id];
    if (!p || !boardRef.current) return;
    const rect = boardRef.current.getBoundingClientRect();
    dragRef.current = {
      id,
      ox: e.clientX - rect.left - p.x + boardRef.current.scrollLeft,
      oy: e.clientY - rect.top - p.y + boardRef.current.scrollTop,
      moved: false,
    };
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    e.preventDefault();
  }, [positions]);

  const onPointerMove = useCallback((e: ReactPointerEvent) => {
    const drag = dragRef.current;
    if (!drag || !boardRef.current) return;
    const rect = boardRef.current.getBoundingClientRect();
    const x = Math.max(8, e.clientX - rect.left + boardRef.current.scrollLeft - drag.ox);
    const y = Math.max(8, e.clientY - rect.top + boardRef.current.scrollTop - drag.oy);
    drag.moved = true;
    setPositions((prev) => ({ ...prev, [drag.id]: { x, y } }));
  }, []);

  const onPointerUp = useCallback((e: ReactPointerEvent, card: CanvasCard) => {
    const drag = dragRef.current;
    dragRef.current = null;
    try {
      (e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId);
    } catch {
      /* already released */
    }
    if (drag?.moved) {
      saveLayout(namespace, positionsRef.current);
    }
    if (!drag?.moved && card.type === 'host' && card.host) {
      onSelectHost(card.host);
    }
  }, [onSelectHost, namespace]);

  return (
    <div
      ref={boardRef}
      className="relative rounded-lg border border-slate-800 overflow-auto min-h-[560px]"
      style={{
        backgroundColor: '#0b1220',
        backgroundImage:
          'radial-gradient(circle at 1px 1px, rgba(148,163,184,0.18) 1px, transparent 0)',
        backgroundSize: '20px 20px',
      }}
    >
      <div className="absolute left-4 top-3 z-20 pointer-events-none text-[10px] uppercase tracking-wider text-slate-500">
        Entry / router
      </div>
      <div
        className="absolute top-3 z-20 pointer-events-none text-[10px] uppercase tracking-wider text-slate-500"
        style={{ left: COL_SERVER }}
      >
        Model servers
      </div>
      <div
        className="absolute top-3 z-20 pointer-events-none text-[10px] uppercase tracking-wider text-slate-500"
        style={{ left: COL_MODEL }}
      >
        Models
      </div>
      <div
        className="absolute top-3 z-20 pointer-events-none text-[10px] uppercase tracking-wider text-slate-500"
        style={{ left: COL_PLATFORM }}
      >
        Observability / platform
      </div>

      <div style={{ width: canvasSize.width, height: canvasSize.height, position: 'relative' }}>
        <svg
          className="absolute inset-0 pointer-events-none"
          width={canvasSize.width}
          height={canvasSize.height}
        >
          <defs>
            {links.map((l) => (
              <marker
                key={`m-${l.id}`}
                id={`arrow-${l.id}`}
                markerWidth="8"
                markerHeight="8"
                refX="6"
                refY="3"
                orient="auto"
              >
                <path d="M0,0 L6,3 L0,6 Z" fill={l.color} />
              </marker>
            ))}
          </defs>
          {links.map((l) => {
            const src = cardById.get(l.source);
            const tgt = cardById.get(l.target);
            const sp = positions[l.source];
            const tp = positions[l.target];
            if (!src || !tgt || !sp || !tp) return null;
            const { x1, y1, x2, y2 } = linkEndpoints(src, tgt, sp, tp);
            const under = UNDER_LINK_LABELS.has(l.label);
            const midX = (x1 + x2) / 2;
            const midY = under ? Math.max(y1, y2) + 52 : (y1 + y2) / 2;
            return (
              <g key={l.id}>
                <path
                  d={bezierPath(x1, y1, x2, y2, under ? 'under' : 'forward')}
                  fill="none"
                  stroke={l.color}
                  strokeWidth={2}
                  strokeOpacity={0.85}
                  markerEnd={`url(#arrow-${l.id})`}
                />
                <text
                  x={midX}
                  y={midY - 6}
                  fill={l.color}
                  fontSize={10}
                  textAnchor="middle"
                  opacity={0.9}
                >
                  {l.label}
                </text>
              </g>
            );
          })}
        </svg>

        {cards.map((card) => {
          const p = positions[card.id] || { x: 0, y: 0 };
          return (
            <div
              key={card.id}
              className="absolute z-10 touch-none select-none"
              style={{
                left: p.x,
                top: p.y,
                width: card.w,
                cursor: 'grab',
              }}
              onPointerDown={(e) => onPointerDown(e, card.id)}
              onPointerMove={onPointerMove}
              onPointerUp={(e) => onPointerUp(e, card)}
              onPointerCancel={(e) => onPointerUp(e, card)}
            >
              {card.type === 'host' && card.host && (
                <HostCardView
                  host={card.host}
                  selected={selectedId === card.id}
                  dragging
                />
              )}
              {card.type === 'pool' && card.pool && (
                <PoolCard pool={card.pool} namespace={namespace} />
              )}
              {card.type === 'model' && card.model && (
                <ModelCard
                  model={card.model}
                  serverCount={servesByModel[card.model.id] ?? servesByModel[card.id] ?? 0}
                />
              )}
              {card.type === 'platform' && card.platform && (
                <PlatformCard workload={card.platform} />
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function HostCardView({
  host,
  selected,
  dragging,
}: {
  host: HostCard;
  selected: boolean;
  dragging?: boolean;
}) {
  const tone = footerTone(host);
  const headline =
    host.primaryRole === 'router'
      ? 'Router node'
      : host.primaryRole === 'model-server'
        ? 'Model server node'
        : host.primaryRole === 'monitoring'
          ? 'Observability node'
          : host.primaryRole === 'mixed'
            ? 'Mixed roles'
            : 'Cluster node';

  return (
    <div
      className={`w-full text-left rounded-lg border bg-white text-slate-900 shadow-lg overflow-hidden ${
        selected ? 'border-sky-400 ring-2 ring-sky-400' : 'border-slate-200'
      } ${dragging ? 'active:cursor-grabbing' : ''}`}
    >
      <div className="px-3 pt-3 pb-2">
        <div className="font-semibold text-base leading-tight">{host.name}</div>
        <div className="mt-2 space-y-0.5 text-xs text-slate-600">
          <div>{headline}</div>
          {host.internalIP && <div>IP: {host.internalIP}</div>}
          {host.workloads[0] && significantWorkloads(host.workloads).length > 0 && (
            <div>
              Running:{' '}
              <span className="font-medium text-slate-800">
                {roleLabel(significantWorkloads(host.workloads)[0].role)}
              </span>
              {significantWorkloads(host.workloads).length > 1 && (
                <span className="text-slate-500"> +{significantWorkloads(host.workloads).length - 1}</span>
              )}
            </div>
          )}
          {host.workloads[0] && significantWorkloads(host.workloads).length === 0 && (
            <div className="text-slate-500">
              Only {roleLabel(host.workloads[0].role)}
              {host.workloads.length > 1 ? ` +${host.workloads.length - 1}` : ''}
            </div>
          )}
          {host.models[0] ? (
            <div>
              Model:{' '}
              <span className="font-medium text-sky-700">{host.models.join(', ')}</span>
            </div>
          ) : significantWorkloads(host.workloads).some((w) => w.role?.includes('router') || w.role === 'gateway') ? (
            <div className="text-slate-500">Routes InferencePool traffic</div>
          ) : host.primaryRole === 'model-server' || host.primaryRole === 'router' ? (
            <div className="text-slate-500">No llm-d workload scheduled</div>
          ) : (
            <div className="text-slate-500">No model scheduled</div>
          )}
        </div>
      </div>
      <div className={`px-3 py-1.5 text-xs font-semibold text-white ${tone.bg}`}>
        {tone.label}
        {significantWorkloads(host.workloads)[0]?.podReady
          ? ` · ${significantWorkloads(host.workloads)[0].podReady}`
          : ''}
      </div>
    </div>
  );
}

function PoolCard({ pool, namespace }: { pool: TopologyNode; namespace: string }) {
  return (
    <div className="w-full rounded-lg border border-violet-700/50 bg-slate-900/95 shadow-lg overflow-hidden">
      <div className="px-3 pt-3 pb-2">
        <div className="font-semibold text-violet-100">{pool.name}</div>
        <div className="text-xs text-slate-400 mt-1">InferencePool</div>
        <div className="text-xs text-slate-500 mt-1">Namespace: {pool.namespace || namespace}</div>
      </div>
      <div className="px-3 py-1.5 text-xs font-medium bg-violet-800 text-violet-50">
        Routes → model servers
      </div>
    </div>
  );
}

function ModelCard({ model, serverCount }: { model: TopologyNode; serverCount: number }) {
  return (
    <div className="w-full rounded-lg border border-sky-600/50 bg-white text-slate-900 shadow-lg overflow-hidden">
      <div className="px-3 pt-3 pb-2">
        <div className="text-[10px] uppercase tracking-wide text-sky-700 font-semibold">Model</div>
        <div className="font-semibold text-base leading-tight mt-1 break-all">{model.name}</div>
        <div className="mt-2 space-y-0.5 text-xs text-slate-600">
          <div>Namespace: {model.namespace || '—'}</div>
          <div>
            Served by{' '}
            <span className="font-medium text-slate-800">
              {serverCount} replica{serverCount === 1 ? '' : 's'}
            </span>
          </div>
        </div>
      </div>
      <div className="px-3 py-1.5 text-xs font-semibold text-white bg-sky-700">
        {model.status || 'Ready'}
      </div>
    </div>
  );
}

function PlatformCard({ workload }: { workload: TopologyNode }) {
  const role = workload.role || 'monitoring';
  return (
    <div className="w-full text-left rounded-lg border border-violet-300 bg-violet-50 text-slate-900 shadow-lg overflow-hidden">
      <div className="px-3 pt-3 pb-2">
        <div className="font-semibold text-base leading-tight truncate" title={workload.name}>
          {workload.name}
        </div>
        <div className="mt-2 space-y-0.5 text-xs text-slate-600">
          <div>{roleLabel(role)}</div>
          <div>Namespace: {workload.namespace || '—'}</div>
          {workload.ready && <div>Ready: {workload.ready}</div>}
        </div>
      </div>
      <div className="px-3 py-1.5 text-xs font-semibold text-white bg-violet-700">
        {workload.status || 'Ready'}
      </div>
    </div>
  );
}

function PodLogsPanel({ namespace, host }: { namespace: string; host: HostCard }) {
  const pods = host.workloads.filter((w) => w.podName);
  const [podName, setPodName] = useState(pods[0]?.podName || '');
  const [previous, setPrevious] = useState(
    FAIL_STATUSES.has(host.status || '') ||
      pods.some((w) => FAIL_STATUSES.has(w.podStatus || '')),
  );
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const first = host.workloads.find((w) => w.podName)?.podName || '';
    setPodName(first);
    setOpen(false);
    setPrevious(
      FAIL_STATUSES.has(host.status || '') ||
        host.workloads.some((w) => FAIL_STATUSES.has(w.podStatus || '')),
    );
  }, [host.id]);

  const logNamespace =
    pods.find((w) => w.podName === podName)?.namespace || namespace;

  const logsQuery = useQuery({
    queryKey: ['pod-logs', logNamespace, podName, previous],
    queryFn: () => api.getPodLogs(logNamespace, podName, { previous, tail: 300 }),
    enabled: open && !!podName,
    refetchInterval: open ? 8000 : false,
  });

  if (!pods.length) return null;

  return (
    <div className="border-t border-slate-800 pt-3 space-y-2">
      <div className="flex items-center justify-between gap-2">
        <div className="font-medium text-slate-200">Pod logs</div>
        <button
          type="button"
          className="text-xs text-sky-400 hover:text-sky-300"
          onClick={() => setOpen((v) => !v)}
        >
          {open ? 'Hide' : 'View logs'}
        </button>
      </div>
      {open && (
        <>
          <div className="flex flex-wrap gap-2 items-center">
            {pods.length > 1 && (
              <select
                className="bg-slate-950 border border-slate-700 rounded px-2 py-1 text-xs max-w-full"
                value={podName}
                onChange={(e) => setPodName(e.target.value)}
              >
                {pods.map((w) => (
                  <option key={w.podName} value={w.podName}>
                    {w.podName}
                  </option>
                ))}
              </select>
            )}
            <label className="flex items-center gap-1.5 text-xs text-slate-400">
              <input
                type="checkbox"
                checked={previous}
                onChange={(e) => setPrevious(e.target.checked)}
              />
              Previous instance
            </label>
            <button
              type="button"
              className="text-xs text-slate-400 hover:text-slate-200 ml-auto"
              onClick={() => logsQuery.refetch()}
            >
              {logsQuery.isFetching ? 'Refreshing…' : 'Refresh'}
            </button>
          </div>
          {logsQuery.isLoading && <p className="text-xs text-slate-500">Loading logs…</p>}
          {logsQuery.isError && (
            <p className="text-xs text-red-400">{(logsQuery.error as Error).message}</p>
          )}
          {logsQuery.data?.note && (
            <p className="text-xs text-amber-400">{logsQuery.data.note}</p>
          )}
          {logsQuery.data?.logs != null && (
            <pre className="bg-black/60 border border-slate-800 rounded p-2 text-[11px] leading-relaxed text-slate-300 overflow-auto max-h-72 whitespace-pre-wrap break-words">
              {logsQuery.data.logs || '(empty)'}
            </pre>
          )}
        </>
      )}
    </div>
  );
}

function ChangeModelPanel({
  namespace,
  host,
  onChanged,
  onEditingChange,
}: {
  namespace: string;
  host: HostCard;
  onChanged: () => void;
  onEditingChange?: (editing: boolean) => void;
}) {
  const workloadName =
    host.workloads.find((w) =>
      ['model-server', 'prefill', 'decode'].includes(w.role)
    )?.name || host.name;

  const current = useQuery({
    queryKey: ['model-server-model', namespace, workloadName],
    queryFn: () => api.getModelServerModel(namespace, workloadName),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  });

  const [modelUri, setModelUri] = useState('');
  const [modelLabel, setModelLabel] = useState('');
  const [gpuMem, setGpuMem] = useState('0.55');
  const [maxModelLen, setMaxModelLen] = useState('1024');
  const [maxNumSeqs, setMaxNumSeqs] = useState('1');
  const [message, setMessage] = useState('');
  const [checkUri, setCheckUri] = useState('');
  const [dirty, setDirty] = useState(false);
  const seededFor = useRef('');

  const markDirty = () => {
    setDirty(true);
    onEditingChange?.(true);
  };

  useEffect(() => {
    seededFor.current = '';
    setDirty(false);
    setMessage('');
    onEditingChange?.(false);
  }, [host.id, workloadName, onEditingChange]);

  useEffect(() => {
    const seedKey = `${host.id}:${workloadName}`;
    if (seededFor.current === seedKey || dirty) return;

    if (current.data) {
      seededFor.current = seedKey;
      setModelUri(current.data.modelUri || '');
      setModelLabel(current.data.modelLabel || '');
      setCheckUri(current.data.modelUri || '');
      setGpuMem(
        current.data.gpuMemoryUtilization != null
          ? String(current.data.gpuMemoryUtilization)
          : '0.55',
      );
      setMaxModelLen(
        current.data.maxModelLen != null ? String(current.data.maxModelLen) : '1024',
      );
      setMaxNumSeqs(
        current.data.maxNumSeqs != null ? String(current.data.maxNumSeqs) : '1',
      );
      return;
    }

    if (!current.isLoading && !current.isFetching) {
      seededFor.current = seedKey;
      const fallback = host.models[0] || '';
      const uri = fallback.includes('/') ? fallback : fallback ? `Qwen/${fallback}` : '';
      setModelUri(uri);
      setModelLabel(fallback.includes('/') ? (fallback.split('/').pop() || fallback) : fallback);
      setCheckUri(uri);
    }
  }, [host.id, workloadName, current.data, current.isLoading, current.isFetching, dirty, host.models]);

  const hfAccess = useQuery({
    queryKey: ['hf-access', namespace, checkUri],
    queryFn: () => api.checkHFAccess(namespace, checkUri),
    enabled: !!checkUri.trim() && checkUri.includes('/'),
    retry: false,
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  });

  const change = useMutation({
    mutationFn: () => {
      const gpu = Number(gpuMem);
      const len = Number(maxModelLen);
      const seqs = Number(maxNumSeqs);
      return api.changeModelServerModel(namespace, workloadName, {
        modelUri: modelUri.trim(),
        modelLabel: modelLabel.trim() || undefined,
        gpuMemoryUtilization: Number.isFinite(gpu) ? gpu : undefined,
        maxModelLen: Number.isFinite(len) ? len : undefined,
        maxNumSeqs: Number.isFinite(seqs) ? seqs : undefined,
      });
    },
    onSuccess: (res) => {
      const bits = [res.message || `Updating ${res.deployment} → ${res.modelUri}`];
      if (res.gpuMemoryUtilization != null) bits.push(`GPU mem util ${res.gpuMemoryUtilization}`);
      if (res.hfSecret) bits.push(`secret ${res.hfSecret}`);
      setMessage(bits.join(' · '));
      setDirty(false);
      onEditingChange?.(false);
      seededFor.current = `${host.id}:${workloadName}`;
      if (res.modelUri) setModelUri(res.modelUri);
      if (res.modelLabel) setModelLabel(res.modelLabel);
      if (res.gpuMemoryUtilization != null) setGpuMem(String(res.gpuMemoryUtilization));
      if (res.maxModelLen != null) setMaxModelLen(String(res.maxModelLen));
      if (res.maxNumSeqs != null) setMaxNumSeqs(String(res.maxNumSeqs));
      onChanged();
      current.refetch();
    },
    onError: (err) => setMessage((err as Error).message),
  });

  const suggestions = [
    'Qwen/Qwen3-0.6B',
    'Qwen/Qwen2.5-0.5B-Instruct',
    'TinyLlama/TinyLlama-1.1B-Chat-v1.0',
  ];

  return (
    <div className="border-t border-slate-800 pt-3 space-y-2">
      <div className="flex items-center justify-between gap-2">
        <div className="font-medium text-slate-200">Serving settings</div>
        {dirty && (
          <span className="text-[10px] text-amber-400">Editing — auto-refresh paused</span>
        )}
      </div>
      <p className="text-xs text-slate-500">
        Change the model and vLLM memory flags. Field values stay put while you edit;
        topology auto-refresh pauses until you apply or select another node.
      </p>
      <div>
        <label className="text-xs text-slate-400">Model URI</label>
        <input
          className="w-full mt-1 bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs"
          value={modelUri}
          onChange={(e) => {
            markDirty();
            setModelUri(e.target.value);
            setMessage('');
          }}
          onFocus={() => onEditingChange?.(true)}
          onBlur={() => setCheckUri(modelUri.trim())}
          placeholder="org/model-name"
          list={`model-suggestions-${host.id}`}
        />
        <datalist id={`model-suggestions-${host.id}`}>
          {suggestions.map((s) => (
            <option key={s} value={s} />
          ))}
        </datalist>
      </div>
      <div>
        <label className="text-xs text-slate-400">Short label (optional)</label>
        <input
          className="w-full mt-1 bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs"
          value={modelLabel}
          onChange={(e) => {
            markDirty();
            setModelLabel(e.target.value);
          }}
          onFocus={() => onEditingChange?.(true)}
          placeholder="Qwen3-0.6B"
        />
      </div>
      <div className="grid grid-cols-3 gap-2">
        <div>
          <label className="text-xs text-slate-400">GPU mem util</label>
          <input
            type="number"
            min={0.1}
            max={1}
            step={0.05}
            className="w-full mt-1 bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs"
            value={gpuMem}
            onChange={(e) => {
              markDirty();
              setGpuMem(e.target.value);
            }}
            onFocus={() => onEditingChange?.(true)}
          />
        </div>
        <div>
          <label className="text-xs text-slate-400">Max model len</label>
          <input
            type="number"
            min={128}
            step={128}
            className="w-full mt-1 bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs"
            value={maxModelLen}
            onChange={(e) => {
              markDirty();
              setMaxModelLen(e.target.value);
            }}
            onFocus={() => onEditingChange?.(true)}
          />
        </div>
        <div>
          <label className="text-xs text-slate-400">Max num seqs</label>
          <input
            type="number"
            min={1}
            step={1}
            className="w-full mt-1 bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs"
            value={maxNumSeqs}
            onChange={(e) => {
              markDirty();
              setMaxNumSeqs(e.target.value);
            }}
            onFocus={() => onEditingChange?.(true)}
          />
        </div>
      </div>
      <div className="flex flex-wrap gap-1.5">
        {[0.4, 0.45, 0.5, 0.55].map((v) => (
          <button
            key={v}
            type="button"
            className="px-2 py-0.5 rounded border border-slate-700 text-[10px] text-slate-300 hover:border-sky-600"
            onClick={() => {
              markDirty();
              setGpuMem(String(v));
            }}
          >
            {v}
          </button>
        ))}
      </div>
      {hfAccess.isFetching && (
        <p className="text-xs text-slate-500">Checking Hugging Face access with cluster token…</p>
      )}
      {hfAccess.data && !hfAccess.data.skipped && (
        <p className={`text-xs ${hfAccess.data.allowed ? 'text-emerald-400' : 'text-amber-400'}`}>
          {hfAccess.data.message}
          {hfAccess.data.secretName ? ` (secret: ${hfAccess.data.secretName})` : ''}
        </p>
      )}
      <button
        type="button"
        disabled={change.isPending || !modelUri.trim() || (hfAccess.data?.gated && !hfAccess.data.allowed)}
        onClick={() => {
          setCheckUri(modelUri.trim());
          change.mutate();
        }}
        className="w-full px-3 py-1.5 bg-sky-700 hover:bg-sky-600 disabled:opacity-50 rounded text-xs font-medium"
      >
        {change.isPending ? 'Updating…' : 'Apply serving settings'}
      </button>
      {current.isError && (
        <p className="text-xs text-amber-400">{(current.error as Error).message}</p>
      )}
      {message && (
        <p className={`text-xs ${change.isError ? 'text-red-400' : 'text-emerald-400'}`}>{message}</p>
      )}
    </div>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between gap-2">
      <span className="text-slate-400">{label}</span>
      <span className="text-right break-all">{value}</span>
    </div>
  );
}

const KIND_COLORS: Record<string, string> = {
  Model: '#38bdf8',
  InferencePool: '#a78bfa',
  Workload: '#34d399',
  Pod: '#fbbf24',
  Service: '#fb7185',
  Node: '#94a3b8',
};

function FullGraph({ data }: { data: TopologyGraph }) {
  const nodes = data.nodes.filter((n) => !['Cluster', 'Namespace'].includes(n.kind));
  const ids = new Set(nodes.map((n) => n.id));
  const edges = data.edges.filter(
    (e) => ids.has(e.source) && ids.has(e.target) && e.type !== 'member_of'
  );
  const { positions, height, width } = layout(nodes);

  return (
    <div className="bg-slate-950 border border-slate-800 rounded-lg overflow-auto">
      <svg width={width} height={height} className="min-w-full">
        {edges.map((e: TopologyEdge) => {
          const a = positions[e.source];
          const b = positions[e.target];
          if (!a || !b) return null;
          return (
            <g key={e.id}>
              <path
                d={bezierPath(a.x, a.y, b.x, b.y)}
                fill="none"
                stroke="#334155"
                strokeWidth={1.5}
              />
              <text x={(a.x + b.x) / 2} y={(a.y + b.y) / 2 - 4} fill="#64748b" fontSize={9} textAnchor="middle">
                {e.type}
              </text>
            </g>
          );
        })}
        {nodes.map((n) => {
          const p = positions[n.id];
          if (!p) return null;
          const fill = KIND_COLORS[n.kind] || '#64748b';
          return (
            <g key={n.id} transform={`translate(${p.x},${p.y})`}>
              <circle r={20} fill="#0f172a" stroke={fill} strokeWidth={2} />
              <circle r={12} fill={fill} opacity={0.9} />
              <text y={36} fill="#e2e8f0" fontSize={10} textAnchor="middle">
                {n.name.length > 16 ? n.name.slice(0, 15) + '…' : n.name}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

function layout(nodes: TopologyNode[]) {
  const layers: Record<string, TopologyNode[]> = {
    Model: [], InferencePool: [], Workload: [], Service: [], Pod: [], Node: [],
  };
  for (const n of nodes) {
    if (layers[n.kind]) layers[n.kind].push(n);
  }
  const order = ['Model', 'InferencePool', 'Workload', 'Service', 'Pod', 'Node'];
  const positions: Record<string, { x: number; y: number }> = {};
  const width = 1100;
  const rowH = 100;
  order.forEach((kind, row) => {
    const list = layers[kind] || [];
    list.forEach((n, i) => {
      positions[n.id] = { x: (width / (list.length + 1)) * (i + 1), y: 50 + row * rowH };
    });
  });
  return { positions, height: 50 + order.length * rowH + 40, width };
}
