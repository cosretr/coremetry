import { describe, it, expect } from 'vitest';
import { blankMxQuery, withMetric } from './model';
import { breakdownLabels, breakdownQuery, isHeavy, sharedMax, tileRequest, tileSeries, tileTimes, tileWindow, withValueFilter } from './tiles';

const S = 1e9;
const T0 = 1_700_000_000;

describe('tileWindow', () => {
  it('uçlar adımın katında; yenileme saati aynı adımda pencereyi değiştirmez', () => {
    const a = tileWindow((T0 + 7) * S, (T0 + 3607) * S);
    expect(a.stepSec).toBe(60);
    expect((a.from / S) % 60).toBe(0);
    expect(tileWindow((T0 + 27) * S, (T0 + 3627) * S)).toEqual(a);
    expect(tileTimes(a)).toHaveLength(61);
  });
});

it.each([[99_000, 1, false], [100_000, 0.25, true], [20_000, 24, false], [21_000, 24, true], [2_000, 168, false], [3_000, 168, true]])(
  'isHeavy %s seri, %s saat → %s', (n, h, want) => expect(isHeavy(n, h * 3600)).toBe(want));

describe('tileSeries', () => {
  const w = { from: 0, to: 180 * S, stepSec: 60 };
  it('boş adım null, NaN sayılmaz, değer etiketten okunur', () => {
    const [a, b] = tileSeries([
      { groupKey: ['k8s_cluster_name="acme-1"'], points: [{ time: 0, value: 1 }, { time: 120 * S, value: 3 }, { time: 180 * S, value: NaN }] },
      { groupKey: [], points: [{ time: 60 * S, value: 9 }] },
    ], w, 'k8s_cluster_name');
    expect(a).toEqual({ value: 'acme-1', values: [1, null, 3, null], avg: 2, peak: 3 });
    expect(b.value).toBe(''); // etiketi olmayan seri
    expect(sharedMax([a, b])).toBe(9);
  });
  it('eksi değer varsa ortak ölçek yok; hepsi sıfırsa tavan yok', () => {
    const one = (...v: number[]) => ({ value: '', values: v, avg: 0, peak: 0 });
    expect(sharedMax([one(5), one(-1)])).toBeUndefined();
    expect(sharedMax([one(0, 0)])).toBeUndefined();
  });
});

describe('kırılım', () => {
  const q = withMetric(blankMxQuery('A'), 'http_server_request_duration_seconds_bucket', 'histogram', 's');
  it('sorgu aynı, yalnız etikete bölünür; histogram kovası korunur', () => {
    const r = tileRequest(breakdownQuery({ ...q, filters: [{ k: 'service_name', op: '=', v: 'orders-api' }], by: ['x'] }, 'http_route'), { from: 0, to: 1, stepSec: 60 });
    expect(r).toEqual({
      unit: 's',
      query: 'histogram_quantile(0.95, sum by (le, vmrange, http_route) (rate(http_server_request_duration_seconds_bucket{service_name="orders-api"}[300s])))',
    });
  });
  it('toplamasız sorguda türün toplaması kullanılır', () => {
    const g = { ...withMetric(blankMxQuery('A'), 'queue_depth', 'gauge'), agg: 'none' as const };
    expect(tileRequest(breakdownQuery(g, 'topic'), { from: 0, to: 1, stepSec: 60 }).query).toBe('avg by (topic) (queue_depth)');
  });
  it('Süz eskisinin yerine geçer, Dışla birikir', () => {
    const f = withValueFilter([{ k: 'a', op: '!=', v: '1' }, { k: 'b', op: '=', v: '2' }], 'a', '3', '=');
    expect(f).toEqual([{ k: 'b', op: '=', v: '2' }, { k: 'a', op: '=', v: '3' }]);
    const e = withValueFilter(withValueFilter([], 'a', '1', '!='), 'a', '2', '!=');
    expect(e).toHaveLength(2);
    expect(withValueFilter(e, 'a', '2', '!=')).toBe(e);
  });
  it('etiket sırası: kapsam, bilinenler, ada göre; tek değerli sonda, süzülmüş ve kova etiketi yok', () => {
    const l = [{ name: 'zone' }, { name: 'le' }, { name: 'http_route' }, { name: 'service_name' }, { name: 'env', valueCount: 1 }, { name: 'app' }, { name: 'k8s_cluster_name', valueCount: 1 }, { name: 'host_cluster' }];
    expect(breakdownLabels(l, [{ k: 'service_name', op: '=', v: 'x' }, { k: 'zone', op: '!=', v: 'y' }], 'host_cluster'))
      .toEqual(['host_cluster', 'http_route', 'app', 'zone', 'k8s_cluster_name', 'env']);
    expect(breakdownLabels(l, [], 'host_cluster', true)[0]).toBe('service_name'); // cluster sayfada seçili
  });
});
