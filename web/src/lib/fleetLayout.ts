/**
 * Pure helpers for the Topology fleet-map layout.
 *
 * Column constants, ranking, edge geometry, and localStorage keys are kept here
 * so unit tests can exercise layout math without React.
 *
 * @module fleetLayout
 */

/** Canvas position of a card's top-left corner, in pixels. */
export type Pos = { x: number; y: number };

/** X offset for the router / gateway column. */
export const COL_ROUTER = 40;
/** X offset for model-server host cards. */
export const COL_SERVER = 360;
/** X offset for model / workload cards. */
export const COL_MODEL = 700;
/** X offset for platform / observability stack cards. */
export const COL_PLATFORM = 1040;
/** X offset for idle or unclassified host cards. */
export const COL_IDLE = 1380;

/**
 * Edge types drawn as under-arc Bezier paths (observability relationships)
 * rather than forward horizontal curves.
 */
export const UNDER_LINK_LABELS = new Set(['scrapes', 'visualizes', 'notifies', 'manages']);

/**
 * Vertical sort rank for platform / monitoring roles (lower sorts higher).
 *
 * @param role - Workload or pod role label from topology metadata
 * @returns Sort key in `[0, 5]`
 */
export function platformRank(role?: string): number {
  switch (role) {
    case 'prometheus': return 0;
    case 'grafana': return 1;
    case 'alertmanager': return 2;
    case 'operator': return 3;
    case 'monitoring': return 4;
    default: return 5;
  }
}

/**
 * Vertical sort rank for mixed workload stacks on a host card.
 *
 * @param role - Workload role (`router`, `model-server`, `prometheus`, …)
 * @returns Sort key; higher values sink toward the bottom of the card stack
 */
export function workloadDisplayRank(role: string): number {
  if (role.includes('router') || role === 'gateway') return 0;
  if (role === 'model-server' || role === 'prefill' || role === 'decode') return 1;
  if (role === 'prometheus' || role === 'grafana') return 2;
  if (['alertmanager', 'monitoring', 'operator'].includes(role)) return 3;
  if (role === 'node-exporter' || role === 'device-plugin') return 9;
  return 5;
}

/**
 * Computes edge endpoints on the facing sides of two cards so links leave
 * the nearer vertical edge of each box.
 *
 * @param src - Source card width/height
 * @param tgt - Target card width/height
 * @param sp - Source card top-left position
 * @param tp - Target card top-left position
 * @returns Pixel coordinates for the start (`x1`,`y1`) and end (`x2`,`y2`) of the path
 */
export function linkEndpoints(
  src: { w: number; h: number },
  tgt: { w: number; h: number },
  sp: Pos,
  tp: Pos,
) {
  const srcCx = sp.x + src.w / 2;
  const tgtCx = tp.x + tgt.w / 2;
  if (srcCx <= tgtCx) {
    return {
      x1: sp.x + src.w,
      y1: sp.y + src.h / 2,
      x2: tp.x,
      y2: tp.y + tgt.h / 2,
    };
  }
  return {
    x1: sp.x,
    y1: sp.y + src.h / 2,
    x2: tp.x + tgt.w,
    y2: tp.y + tgt.h / 2,
  };
}

/**
 * Builds an SVG cubic Bezier `d` attribute between two points.
 *
 * @param x1 - Start X
 * @param y1 - Start Y
 * @param x2 - End X
 * @param y2 - End Y
 * @param style - `forward` for horizontal S-curves; `under` for arcs below both cards
 * @returns SVG path data string
 */
export function bezierPath(
  x1: number,
  y1: number,
  x2: number,
  y2: number,
  style: 'forward' | 'under' = 'forward',
) {
  if (style === 'under') {
    const base = Math.max(y1, y2) + 100;
    return `M ${x1} ${y1} C ${x1} ${base}, ${x2} ${base}, ${x2} ${y2}`;
  }
  const dx = Math.max(60, Math.abs(x2 - x1) * 0.45);
  const sign = x2 >= x1 ? 1 : -1;
  return `M ${x1} ${y1} C ${x1 + sign * dx} ${y1}, ${x2 - sign * dx} ${y2}, ${x2} ${y2}`;
}

/**
 * localStorage key for persisted per-namespace fleet-map card positions.
 *
 * @param namespace - Kubernetes / GUI namespace selector
 * @returns Storage key string
 */
export function layoutStorageKey(namespace: string) {
  return `llm-d-gui:fleet-layout:${namespace}`;
}
