import { describe, it, expect } from 'vitest';
import { isPodRef, isTraceOnly, knownPods, mergePods, traceOnlyCounts, workloadOf } from './podsMerge';
import type { ClusterPodRow, ServicePodRow } from '@/lib/types';

// v0.10.720 — Pods dilimi: entity ∪ Thanos birleştirme saf çekirdeği.
// Sentetik adlar; gerçek kurum verisi yok.
const ent = (p: Partial<ServicePodRow> & { pod: string }): ServicePodRow => ({
  cluster: 'prod-eu', namespace: 'shop', service: 'shop-payment', spans: 10, errors: 1, avgMs: 5,
  firstSeen: '2026-09-13T10:00:00Z', lastSeen: '2026-09-13T10:05:00Z', ...p,
});
const th = (p: Partial<ClusterPodRow> & { pod: string }): ClusterPodRow => ({
  cluster: 'prod-eu', namespace: 'shop', cpuCores: 0.5, memBytes: 100, ...p,
});
const nameOf = (cid: string) => (cid === 'c-eu' ? 'prod-eu' : cid);

describe('mergePods', () => {
  it('aynı cluster adı + pod → tek satır, alanlar birleşir (both)', () => {
    const out = mergePods(
      [ent({ pod: 'a', clusterId: 'c-eu', cluster: 'eu-raw', statusKnown: false, entity: { parentId: 'wl:c-eu/shop/deployment/shop-payment' } as ServicePodRow['entity'] })],
      [th({ pod: 'a', phase: 'Running', restarts: 3, netInBps: 7 })],
      nameOf,
    );
    expect(out).toHaveLength(1);
    expect(out[0]).toMatchObject({ source: 'both', cluster: 'prod-eu', phase: 'Running', statusKnown: true, restarts: 3, restartsUnknown: false, cpuCores: 0.5, netInBps: 7, spans: 10 });
    expect(out[0].workload).toEqual({ id: 'wl:c-eu/shop/deployment/shop-payment', clusterId: 'c-eu', namespace: 'shop', kind: 'deployment', name: 'shop-payment' });
  });
  it('yalnız entity: durum bilinmiyor → faz/restart/CPU undefined (0 değil); yalnız Thanos: spans undefined', () => {
    const out = mergePods([ent({ pod: 'e', statusKnown: false, restarts: 0, cpuCores: 0 })], [th({ pod: 't', phase: 'Pending' })], nameOf);
    const e = out.find(r => r.pod === 'e')!; const t = out.find(r => r.pod === 't')!;
    expect(e).toMatchObject({ source: 'entity', statusKnown: false, restartsUnknown: true });
    expect(e.phase).toBeUndefined(); expect(e.cpuCores).toBeUndefined();
    expect(t).toMatchObject({ source: 'thanos', phase: 'Pending', statusKnown: true });
    expect(t.spans).toBeUndefined();
  });
  it('eşlenmemiş cluster (clusterId yok) ham cluster adıyla kalır, Thanos ile birleşmez', () => {
    const out = mergePods([ent({ pod: 'a', cluster: 'unmapped-x' })], [th({ pod: 'a' })], nameOf);
    expect(out.map(r => `${r.cluster}|${r.source}`).sort()).toEqual(['prod-eu|thanos', 'unmapped-x|entity']);
  });
});

describe('aynı cluster, iki namespace, aynı pod adı', () => {
  const a = th({ pod: 'orders-0', namespace: 'ns-a', phase: 'Running', cpuCores: 1 });
  const b = th({ pod: 'orders-0', namespace: 'ns-b', phase: 'Pending', cpuCores: 2 });
  it('iki pod ayrı satır; toplam ve faz karışmaz', () => {
    const k = knownPods(mergePods([], [a, b], nameOf));
    expect(k.map(p => [p.namespace, p.phase, p.cpuCores])).toEqual([['ns-a', 'Running', 1], ['ns-b', 'Pending', 2]]);
  });
  it('entity satırı kendi namespace\'iyle birleşir', () => {
    const out = mergePods([ent({ pod: 'orders-0', namespace: 'ns-b', spans: 7 }), ent({ pod: 'orders-0', namespace: 'ns-a', spans: 3 })], [a, b], nameOf);
    expect(out.map(r => [r.namespace, r.source, r.spans, r.phase]).sort()).toEqual([['ns-a', 'both', 3, 'Running'], ['ns-b', 'both', 7, 'Pending']]);
  });
  it('namespace\'i boş entity satırı: tek adaya birleşir, iki adayda ayrı kalır', () => {
    expect(mergePods([ent({ pod: 'orders-0', namespace: '' })], [a], nameOf).map(r => [r.namespace, r.source])).toEqual([['ns-a', 'both']]);
    const two = mergePods([ent({ pod: 'orders-0', namespace: '' })], [a, b], nameOf);
    expect(two.map(r => r.source)).toEqual(['entity', 'thanos', 'thanos']);
    expect(two.filter(isTraceOnly)).toHaveLength(1);
  });
  it('aynı pod\'un namespace\'li ve namespace\'siz kovası tek satır, span\'ler toplanır', () => {
    const out = mergePods([ent({ pod: 'x', namespace: '', spans: 4 }), ent({ pod: 'x', namespace: 'shop', spans: 6, statusKnown: true, phase: 'Running', cpuCores: 1 })], [], nameOf);
    expect(out).toHaveLength(1);
    expect(out[0]).toMatchObject({ namespace: 'shop', spans: 10, errors: 2, phase: 'Running', statusKnown: true });
  });
  it('?jpod= ad ya da namespace/ad', () => {
    expect([isPodRef(a, 'orders-0'), isPodRef(a, 'ns-a/orders-0'), isPodRef(a, 'ns-b/orders-0'), isPodRef(a, '')]).toEqual([true, true, false, false]);
  });
});

describe('traceOnlyCounts', () => {
  it('cluster\'ı eşlenmemiş aynı adlı pod "daha" sayılmaz; eşlenmiş cluster\'daki ve adı bilinmeyen sayılır', () => {
    const merged = mergePods([
      ent({ pod: 'orders-0', cluster: 'eu-raw' }), ent({ pod: 'orders-9', cluster: 'eu-raw' }),
      ent({ pod: 'orders-0', cluster: 'x', clusterId: 'c-us' }), ent({ pod: 'orders-0', cluster: 'eu-raw2', namespace: 'other' }),
    ], [th({ pod: 'orders-0', phase: 'Running' })], nameOf);
    expect(traceOnlyCounts(merged)).toEqual({ more: 3, unmapped: 1 });
  });
});

// v0.10.2145 (S6) — ?psrc / ?pview kodekleri, kaynak süzgeci ve cluster
// gruplaması kalktı (operatör onaylı mockup 2026-11-13): tek görünüm.
describe('workloadOf', () => {
  it('ns: öneki workload değil', () => {
    expect(workloadOf('ns:c/shop')).toBeNull();
    expect(workloadOf(undefined)).toBeNull();
  });
});
