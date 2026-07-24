/** Pure helpers for fleet-map layout — kept separate for unit testing. */

export type Pos = { x: number; y: number };

export const COL_ROUTER = 40;
export const COL_SERVER = 360;
export const COL_MODEL = 700;
export const COL_PLATFORM = 1040;
export const COL_IDLE = 1380;

export const UNDER_LINK_LABELS = new Set(['scrapes', 'visualizes', 'notifies', 'manages']);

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

export function workloadDisplayRank(role: string): number {
  if (role.includes('router') || role === 'gateway') return 0;
  if (role === 'model-server' || role === 'prefill' || role === 'decode') return 1;
  if (role === 'prometheus' || role === 'grafana') return 2;
  if (['alertmanager', 'monitoring', 'operator'].includes(role)) return 3;
  if (role === 'node-exporter' || role === 'device-plugin') return 9;
  return 5;
}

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

export function layoutStorageKey(namespace: string) {
  return `llm-d-gui:fleet-layout:${namespace}`;
}
