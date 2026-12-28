import { describe, it, expect } from 'vitest';
import { blankMxQuery, withMetric, type MxFilter } from './model';
import { pointPivot, pointWindow } from './pointPivot';
import { compareRows } from './compare';
import type { MxSeriesRow } from './result';

const S = 1e9;
const T = 1_700_000_000;

describe('pointWindow', () => {
  it('hız ve yüzdelik geriye 5 dakika okur; ham değer ve artış bir adım', () => {
    const at = [(T - 30) * S, (T + 30) * S] as const;
    expect(pointWindow(...at, 60, 'p95')).toEqual({ fromNs: (T - 300) * S, toNs: T * S });
    expect(pointWindow(...at, 60, 'raw')).toEqual({ fromNs: (T - 60) * S, toNs: T * S });
    expect(pointWindow(...at, 60, 'increase')).toEqual({ fromNs: (T - 60) * S, toNs: T * S });
    expect(pointWindow(...at, 600, 'rate')).toEqual({ fromNs: (T - 600) * S, toNs: T * S });
  });
});

describe('pointPivot', () => {
  const w = { fromNs: (T - 300) * S, toNs: T * S };
  const q = (...filters: MxFilter[]) => ({ ...withMetric(blankMxQuery('A'), 'http_requests_total', 'counter'), filters });
  it('servis, cluster ve bilinen etiketler bağlantıya; ötekiler söylenir', () => {
    const p = pointPivot(q(
      { k: 'service_name', op: '=', v: 'orders-api' }, { k: 'k8s_cluster_name', op: '=', v: 'acme-1' },
      { k: 'http_route', op: '!=', v: '/health' }, { k: 'zone', op: '=', v: 'a' }, { k: 'http_route', op: '=~', v: '/a.*' },
    ), w, '', 'k8s_cluster_name');
    const sp = new URLSearchParams(p.traces.split('?')[1]);
    expect(p.traces.startsWith('/traces?')).toBe(true);
    expect(sp.get('service')).toBe('orders-api');
    expect(sp.get('cluster')).toBe('acme-1');
    expect(sp.get('range')).toBe(`custom:${(T - 300) * 1000}-${T * 1000}`);
    expect(JSON.parse(sp.get('filters')!)).toEqual([{ k: 'http.route', op: '!=', v: ['/health'] }]);
    const lp = new URLSearchParams(p.logs.split('?')[1]);
    expect([lp.get('service'), lp.get('cluster'), lp.get('range')]).toEqual(['orders-api', 'acme-1', sp.get('range')]);
    expect(p.skipped).toEqual(['zone="a"', 'http_route=~"/a.*"']);
  });
  it('sorgu yoksa yalnız zaman ve sayfa kapsamı', () => {
    const p = pointPivot(undefined, w, 'acme-2', 'cluster');
    expect(p.traces).toContain('cluster=acme-2');
    expect(p.skipped).toEqual([]);
  });
});

describe('compareRows', () => {
  const row = (key: string, avg: number | null) => ({ key, legend: key, avg }) as MxSeriesRow;
  it('oranı en çok değişen seri; eşleşmeyen ve boş seri girmez', () => {
    expect(compareRows([row('a', 110), row('b', 40), row('yeni', 9), row('c', null)], [row('a', 100), row('b', 80), row('c', 1)]))
      .toEqual({ legend: 'b', now: 40, then: 80, pct: -50 });
    expect(compareRows([row('a', 1)], [row('b', 1)])).toBeNull();
  });
  it('önceki 0 ise oran yok, artış yine öne çıkar', () => {
    expect(compareRows([row('a', 5), row('b', 200)], [row('a', 0), row('b', 100)])).toEqual({ legend: 'a', now: 5, then: 0, pct: null });
  });
});
