// cosreChartSpec.errRate.test — 2026-12-19: hata oranı grafiği (source 'error_rate')
// spec'inin saf yarısı — gömülü veriden çizgiler, güvenli bağlantı, chartBlocks kapısı.
import { describe, expect, it } from 'vitest';
import { chartBlocks } from '@/lib/chatBlocks';
import type { ChatTypedBlock } from '@/lib/types';
import { errRateChartHref, errRateChartItems, errRateChartScope, type CosreChartSpec } from './cosreChartSpec';

const FROM = 1_761_912_000_000_000_000;
const spec: CosreChartSpec = {
  source: 'error_rate', service: 'svc-a', agg: 'error_rate', fromNs: FROM, toNs: FROM + 3600e9, stepS: 300,
  points: [{ time: FROM, value: 1 }, { time: FROM + 300e9, value: 4 }],
  baseline: [{ time: FROM, value: 0.5 }],
  current: 2.5, baselineValue: 0.5, deltaPt: 2, href: '/service?name=svc-a&range=custom:1-2',
};
const names = { current: 'cur', baseline: 'prev' };

describe('hata oranı grafiği spec', () => {
  it('cari hata rolünde, önceki pencere kesikli + soluk', () => {
    const items = errRateChartItems(spec, names);
    expect(items.map(i => [i.name, i.role, !!i.dashed])).toEqual([['cur', 'error', false], ['prev', 'muted', true]]);
    expect(items[0].series[0].points).toHaveLength(2);
  });
  it('baseline yoksa tek çizgi; cari yok ya da biçimsizse hiç çizgi yok', () => {
    expect(errRateChartItems({ ...spec, baseline: undefined }, names)).toHaveLength(1);
    expect(errRateChartItems({ ...spec, points: [] }, names)).toEqual([]);
    expect(errRateChartItems({ ...spec, points: [{ time: 'x', value: 1 }] as never }, names)).toEqual([]);
  });
  it('bağlantı yalnız uygulama içi yol', () => {
    expect(errRateChartHref(spec)).toBe(spec.href);
    expect(errRateChartHref({ ...spec, href: 'https://evil.example' })).toBeUndefined();
    expect(errRateChartHref({ ...spec, href: '//evil.example' })).toBeUndefined();
    expect(errRateChartHref({ ...spec, href: undefined })).toBeUndefined();
  });
  it('kapsam çipi: span penceresi > ortam > tüm ortamlar > yok', () => {
    expect(errRateChartScope(spec)).toBeNull();
    expect(errRateChartScope({ ...spec, env: 'uat' })).toEqual({ kind: 'env', env: 'uat' });
    expect(errRateChartScope({ ...spec, allEnvs: true })).toEqual({ kind: 'allEnvs' });
    expect(errRateChartScope({ ...spec, env: 'uat', spanHalfS: 900 })).toEqual({ kind: 'span', min: 15 });
    expect(errRateChartScope({ ...spec, spanHalfS: 10 })).toEqual({ kind: 'span', min: 1 });
  });
  it('tipli chart bloğu olarak chartBlocks kapısından geçer', () => {
    const b: ChatTypedBlock = { id: 'b1', type: 'chart', seq: 1, final: true, payload: spec };
    expect(chartBlocks([b])).toHaveLength(1);
  });
});
