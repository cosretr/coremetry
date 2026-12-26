import { describe, expect, it } from 'vitest';
import type { NeighborStat, OperationSummary, ServiceNeighborsResponse } from '@/lib/types';
import { callerSummary, comparedSeconds, topIncrease } from './lineMath';

const op = (name: string, n: number, avg: number, pn?: number, pavg?: number) => ({
  name, spanCount: n, avgDurationMs: avg, ...(pn != null ? { hasPrior: true, priorSpanCount: pn, priorAvgDurationMs: pavg } : {}),
}) as OperationSummary;
const H = { cur: 3600, prior: 3600 };

describe('topIncrease', () => {
  it('artış yoksa cümle yok', () => {
    expect(topIncrease([], H)).toBeNull();
    expect(topIncrease([op('a', 100, 5, 100, 5), op('b', 10, 5, 100, 5)], H)).toBeNull();
    expect(topIncrease([op('a', 102, 5, 100, 5)], H)).toBeNull(); // %5'in altı
  });
  it('çağrı ya da ortalama değil, TOPLAM süre artışı seçer', () => {
    expect(topIncrease([op('sık', 1000, 1, 100, 1), op('ağır', 100, 90, 100, 50)], H)).toEqual({ name: 'ağır', deltaMs: 4000 });
  });
  it('önceki pencere daha kısa okunduysa fark artış sayılmaz', () => {
    expect(topIncrease([op('a', 120, 5, 100, 5)], { cur: 3600, prior: 3000 })).toBeNull();
  });
  it('yeni operasyon sıfırdan artmıştır; tavandaki listede bilinemez', () => {
    const rows = [op('eski', 100, 5, 100, 5), op('yeni', 10, 50)];
    expect(topIncrease(rows, H)?.name).toBe('yeni');
    expect(topIncrease([...rows, ...Array.from({ length: 498 }, (_, i) => op(`x${i}`, 1, 1, 1, 1))], H)).toBeNull();
  });
  it('önceki pencere hiç okunamadıysa ya da pencere çok kısaysa cümle yok', () => {
    expect(topIncrease([op('a', 100, 5)], H)).toBeNull();
    expect(topIncrease([op('a', 100, 9, 100, 5)], { cur: 500, prior: 300 })).toBeNull();
  });
});

it('comparedSeconds: kova yuvarlaması iki tarafta', () => {
  // from 1000 → kova 900; önceki 1000-3600 = -2600 → kova -2700
  expect(comparedSeconds(1000, 4600, 4600, '')).toEqual({ cur: 3700, prior: 3600 });
  expect(comparedSeconds(1000, 4600, 99_999, '')).toEqual({ cur: 3900, prior: 3600 }); // geçmiş: son kova dolu
  expect(comparedSeconds(1000, 4600, 4600, 'prod')).toEqual({ cur: 3600, prior: 3500 });
});

const nb = (name: string, calls: number, kind = 'service') => ({ id: name, name, kind, calls }) as unknown as NeighborStat;
const resp = (upstream: NeighborStat[], upstreamTotal = upstream.length) => ({ upstream, upstreamTotal }) as ServiceNeighborsResponse;
describe('callerSummary', () => {
  it('yalnız başka servisler sayılır', () => {
    const c = callerSummary(resp([nb('orders', 900), nb('topic', 500, 'queue'), nb('web-bff', 62), nb('mobile-bff', 38)]), 'orders');
    expect(c).toMatchObject({ n: 2, top: { name: 'web-bff' }, share: 0.62 });
  });
  it('kesilmiş listede pay söylenmez; çağıran yoksa satır yok', () => {
    expect(callerSummary(resp([nb('web-bff', 62)], 80), 'orders')?.share).toBeNull();
    expect(callerSummary(resp([nb('topic', 5, 'queue')]), 'orders')).toBeNull();
    expect(callerSummary(undefined, 'orders')).toBeNull();
  });
});
