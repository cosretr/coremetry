// Sıçramanın bulunması ve yerini söyleyen cümle (mockup: explore-trace.html).
import { describe, it, expect } from 'vitest';
import type { FilterExpr, SpansContributionResult, SpansContributionRow, SpansContributionSide } from '@/lib/types';
import '@/lib/i18n.tr';
import type { PanelData, PanelSeries } from './PanelStack';
import { blankQuery, type BuilderQuery } from './model';
import { edgeTime, findSpike, spikeAnswer, spikeDrill, spikeMeasure, spikeParams } from './spike';

const eq = (k: string, v: string): FilterExpr => ({ k, op: '=', v: [v] });
const q = (over: Partial<BuilderQuery> = {}): BuilderQuery => ({ ...blankQuery('A'), agg: 'p95', metric: 'duration_ms', ...over });
const MIN = 60e9;
const series = (label: string, v: (number | null)[], over: Partial<PanelSeries> = {}): PanelSeries =>
  ({ key: label, label, points: v.map((value, i) => ({ time: i * MIN, value })), calls: 5000, ...over } as PanelSeries);
const panel = (s: PanelSeries[], over: Partial<PanelData> = {}): PanelData =>
  ({ key: 'A', letter: 'A', desc: '', unit: 'ms', isFormula: false, state: 'ready', series: s, more: 0, ...over });
const flat = [10, 11, 9, 10, 10, 11, 10, 9, 10, 11, 10, 9, 10, 10, 11, 10, 9, 10];
const bump = (at: number, n: number, v = 40) => flat.map((x, i) => (i >= at && i < at + n ? v : x));

describe('findSpike', () => {
  it('kısa süreli yükselişi bulur; bitiş son noktanın diliminin sonudur', () => {
    expect(findSpike([panel([series('east', flat), series('west', bump(6, 3))])], [q()]))
      .toEqual({ letter: 'A', label: 'west', from: 6 * MIN, to: 9 * MIN });
  });
  it('🔴 tek nokta, yeni düzey, düz çizgi, az nokta ve kaydı az seri sıçrama sayılmaz', () => {
    const none = (s: PanelSeries, query = q()) => expect(findSpike([panel([s])], [query]), s.label).toBeNull();
    none(series('tek nokta', bump(6, 1, 400)));
    none(series('yeni düzey', bump(6, 12)));
    none(series('düz', flat));
    none(series('kısa', bump(2, 3).slice(0, 8)));
    none(series('az kayıt', bump(6, 3), { calls: 50 }));
    none(series('Diğer', bump(6, 3), { others: 4 }));
    none(series('metrik', bump(6, 3)), q({ source: 'metric' }));
    none(series('apdex', bump(6, 3)), q({ agg: 'apdex' }));
  });
  it('trafiği çok olan serinin sıçraması öne geçer', () => {
    const s = findSpike([panel([series('küçük', bump(3, 3), { calls: 300 }), series('büyük', bump(9, 3, 30), { calls: 90000 })])], [q()]);
    expect(s?.label).toBe('büyük');
  });
});

describe('edgeTime', () => {
  it('dakika başında saniye yazılmaz, milisaniye hiç yazılmaz', () => {
    const t = new Date(2026, 0, 5, 9, 4, 0).getTime() * 1e6;
    expect([edgeTime(t), edgeTime(t + 30e9), edgeTime(t + 30.4e9)]).toEqual(['09:04', '09:04:30', '09:04:30']);
  });
});

describe('istek', () => {
  it('bölme girmez, öncesiyle karşılaştırılır, ölçü sorgudan gelir', () => {
    const p = spikeParams(q({ splitBy: ['cluster'], filters: [eq('service.name', 'cart')] }), { from: 5, to: 9 })!;
    expect(p).toMatchObject({ from: 5, to: 9, before: 1, measure: 'duration', filters: JSON.stringify([eq('service.name', 'cart')]) });
    expect('groupBy' in p).toBe(false);
    expect((['count', 'error_rate', 'apdex'] as const).map(agg => spikeMeasure(q({ agg, metric: '' })))).toEqual(['count', 'errors', null]);
  });
});

const side = (value: number | null): SpansContributionSide => ({ count: 5000, effective: 5000, share: 1, value });
const row = (value: string, contribution: number): SpansContributionRow => ({ value, contribution, a: side(100), b: side(200), own: contribution, mix: 0 });
const POD = 'resource.k8s.pod.name';
const res = (dims: Record<string, SpansContributionRow[]>, over: Partial<SpansContributionResult> = {}): SpansContributionResult => ({
  mode: 'diff', measure: 'duration', population: 'success', a: side(300), b: side(400), difference: 100, minSamples: 200,
  dims: Object.entries(dims).map(([key, rows]) => ({ key, groups: Math.max(rows.length, 2), common: 2, rows })),
  weight: { mode: 'off', applied: false, rules: 0, coversRange: false }, ...over,
});
const at = { from: 1.7e18, to: 1.7e18 + 30 * MIN };
const say = (r: SpansContributionResult) => spikeAnswer(r, [], at, 'tr');

describe('cümle', () => {
  it('en çok payı olan değer ve payı yazılır; ikinci satır iki aralığın değerini verir', () => {
    const a = say(res({ 'cluster.resolved': [row('west', 81), row('east', 19)], 'service.name': [row('cart', 55), row('auth', 45)] }));
    expect(a.title).toBe('Artışın %81 kadarı tek yerden geliyor: cluster west.');
    expect(a.detail).toContain('başarılı isteklerin ortalama süresi 400 ms');
    expect(a.leads.map(l => l.value)).toEqual(['west', 'cart']);
  });
  it('🔴 dağınık fark tek yere yazılmaz; fark yoksa ve kayıt azsa öyle yazılır', () => {
    const spread = say(res({ 'cluster.resolved': [row('west', 40), row('east', 35)] }));
    expect([spread.lead, spread.title]).toEqual([undefined, 'Artış tek bir yerde toplanmıyor.']);
    const low = say(res({}, { a: { ...side(300), effective: 20 } }));
    expect([low.lead, low.rows, low.title]).toEqual([undefined, [], 'Bu aralıkta ya da öncesinde kayıt az; fark ayrılmadı.']);
  });
  it('aynı pay pod düzeyinde de varsa daha dar olan yazılır', () => {
    const r = (pod: number) => say(res({ 'cluster.resolved': [row('west', 81)], [POD]: [row('cart-1', pod), row('cart-2', 5)] })).lead?.value;
    expect([r(79), r(60)]).toEqual(['cart-1', 'west']);
  });
  it('düşüşte de pay artıdır; sayım ölçüsünde adet yazılır', () => {
    const r = res({ 'service.name': [row('cart', -900), row('auth', -100)] }, { measure: 'count', population: 'all', a: side(3000), b: side(2000), difference: -1000 });
    expect(say(r).title).toBe('Düşüşün %90 kadarı tek yerden geliyor: servis cart.');
    expect(say(r).detail).toContain('istek');
  });
});

describe('daraltma', () => {
  const leads = [{ key: 'cluster.resolved', value: 'west', share: 0.8 }, { key: 'service.name', value: 'cart', share: 0.6 }];
  it('değer süzgeç olur, bölme farkı en çok açıklayan öteki boyuta geçer; gruplu süzgeçte olmaz', () => {
    expect(spikeDrill(q({ splitBy: ['cluster'] }), leads[0], leads)).toMatchObject({ filters: [eq('cluster', 'west')], splitBy: ['service.name'] });
    expect(spikeDrill(q({ splitBy: ['cluster', 'name'] }), leads[0], leads)!.splitBy).toEqual(['name']);
    const grouped = q({ filters: [], filterGroup: { join: 'OR', filters: [eq('name', 'a'), eq('name', 'b')] } as BuilderQuery['filterGroup'] });
    expect(spikeDrill(grouped, leads[0], leads)).toBeNull();
  });
});
