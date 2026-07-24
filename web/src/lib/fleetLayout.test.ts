import { describe, expect, it } from 'vitest';
import {
  bezierPath,
  layoutStorageKey,
  linkEndpoints,
  platformRank,
  workloadDisplayRank,
} from './fleetLayout';

describe('platformRank', () => {
  it('orders observability stack for column packing', () => {
    expect(platformRank('prometheus')).toBeLessThan(platformRank('grafana'));
    expect(platformRank('grafana')).toBeLessThan(platformRank('alertmanager'));
    expect(platformRank('operator')).toBeLessThan(platformRank('monitoring'));
  });
});

describe('workloadDisplayRank', () => {
  it('prefers router/server over monitoring accessories', () => {
    expect(workloadDisplayRank('router-epp')).toBeLessThan(workloadDisplayRank('alertmanager'));
    expect(workloadDisplayRank('model-server')).toBeLessThan(workloadDisplayRank('node-exporter'));
  });
});

describe('linkEndpoints', () => {
  it('attaches to nearer edges for reverse scrapes', () => {
    const card = { w: 100, h: 40 };
    const left = linkEndpoints(card, card, { x: 0, y: 0 }, { x: 200, y: 0 });
    expect(left.x1).toBe(100);
    expect(left.x2).toBe(200);

    const right = linkEndpoints(card, card, { x: 200, y: 0 }, { x: 0, y: 0 });
    expect(right.x1).toBe(200);
    expect(right.x2).toBe(100);
  });
});

describe('bezierPath', () => {
  it('builds under-arc paths for observability edges', () => {
    const under = bezierPath(0, 10, 100, 10, 'under');
    expect(under).toContain('C 0 110');
    const forward = bezierPath(0, 10, 100, 10, 'forward');
    expect(forward.startsWith('M 0 10')).toBe(true);
  });
});

describe('layoutStorageKey', () => {
  it('namespaces keys', () => {
    expect(layoutStorageKey('llm-d')).toBe('llm-d-gui:fleet-layout:llm-d');
  });
});
