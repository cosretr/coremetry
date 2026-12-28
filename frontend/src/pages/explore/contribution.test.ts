// S7 — "Fark nereden geliyor?" panelinin saf kuralları (docs/frontend/explore-ab-plan.md).
import { describe, it, expect } from 'vitest';
import type { FilterExpr, SpansContributionResult, SpansContributionRow, SpansContributionSide } from '@/lib/types';
import '@/lib/i18n.tr';
import { blankQuery } from './model';
import { contributionParams, signedValue, whyDrillKey, whyRows, whySentence, whyStatus } from './contribution';

const KEYS = ['cluster.resolved', 'resource.k8s.namespace.name', 'service.name', 'resource.k8s.pod.name', 'op_group'];
const eq = (k: string, v: string): FilterExpr => ({ k, op: '=', v: [v] });
const AB = { a: [eq('cluster', 'east')], b: [eq('cluster', 'west')] };
const side = (value: number | null, effective = 5000, share = 1): SpansContributionSide => ({ count: effective, effective, share, value });
const row = (value: string, contribution: number, over: Partial<SpansContributionRow> = {}): SpansContributionRow =>
  ({ value, contribution, a: side(100, 1000, 0.5), b: side(200, 1000, 0.5), own: contribution - 1, mix: 1, ...over });
const res = (rows: Partial<Record<string, SpansContributionRow[]>>, over: Partial<SpansContributionResult> = {}, common = 2): SpansContributionResult => ({
  mode: 'diff', measure: 'duration', population: 'success', a: side(100), b: side(200), difference: 100, minSamples: 200,
  dims: KEYS.map(key => { const r = rows[key] ?? [row('x', 60), row('y', 40)]; return { key, groups: Math.max(r.length, 2), common, rows: r }; }),
  weight: { mode: 'off', applied: false, rules: 0, coversRange: false }, ...over,
});
const say = (r: SpansContributionResult, f: FilterExpr[] = [], ab: typeof AB | null = AB) => whySentence(r, whyRows(r, f, ab, 'tr'), 'tr');

describe('istek', () => {
  it('bölme girmez, ölçü yalnız A/B varken girer', () => {
    const q = { ...blankQuery('A'), splitBy: ['service.name'], filters: [eq('service.name', 'cart')] };
    expect(contributionParams(q, 1, 2, AB, 'slow')).toMatchObject({ from: 1, to: 2, measure: 'slow', aFilters: JSON.stringify(AB.a) });
    expect(contributionParams(q, 1, 2, AB, 'slow')).toEqual(contributionParams({ ...q, splitBy: [] }, 1, 2, AB, 'slow'));
    expect(contributionParams(q, 1, 2, null, 'slow')).toEqual(contributionParams(q, 1, 2, null, 'duration'));
  });
  it('endpoint sadeleştirilmiş adıyla, cluster kural anahtarıyla süzülür', () => {
    expect(KEYS.map(whyDrillKey)).toEqual(['cluster', 'resource.k8s.namespace.name', 'service.name', 'resource.k8s.pod.name', 'op_group']);
  });
});

describe('boyut satırları', () => {
  it('🔴 süzgeçte olan, tarafları yapan, tek değerli, ortak değersiz ve az istekli boyut adıyla yazılır', () => {
    const r = res({ 'service.name': [], 'resource.k8s.pod.name': [row('p1', 60, { b: undefined }), row('p2', 40, { a: undefined })] });
    r.dims[1] = { key: KEYS[1], groups: 1, common: 1, rows: [row('shop', 100)] };
    r.dims[3].common = 0;
    expect(whyRows(r, [eq('name', 'GET /a')], AB, 'tr')).toEqual([
      { key: KEYS[0], kind: 'sides' }, { key: KEYS[1], kind: 'single', value: 'shop' }, { key: KEYS[2], kind: 'low' },
      { key: KEYS[3], kind: 'noCommon' }, { key: KEYS[4], kind: 'pinned', value: 'GET /a' }]);
    expect(say(r, [eq('name', 'GET /a')]).rest).toContain('ortak değeri yok; fark buradan öteye');
  });
  it('ilk üç değer, farktaki payı, ters yön; renk yalnız farkın beşte birinden sonra', () => {
    const r = res({ 'service.name': [row('a', 90), row('b', 30), row('c', -12), row('d', -8)] });
    const s = whyRows(r, [], AB, 'tr')[2];
    expect(s).toMatchObject({ kind: 'values', share: 1.08, opposite: true });
    expect(s.kind === 'values' && s.values.map(v => [v.value, v.notable])).toEqual([['a', true], ['b', true], ['c', false]]);
    // B daha hızlı: katkılar da fark da negatif; pay yine artı.
    const fast = res({ 'service.name': [row('a', -70), row('b', -30)] }, { difference: -100, b: side(0.5) });
    expect(whyRows(fast, [], AB, 'tr')[2]).toMatchObject({ share: 1, opposite: false });
  });
});

describe('cümle', () => {
  it('🔴 fark tek yerde: ad, kendi süresi ve trafik payı; başarılı istek kaydı', () => {
    const r = res({ 'service.name': [row('checkout', 80), row('cart', 20)] });
    r.dims[1].rows = r.dims[3].rows = r.dims[4].rows = [row('m', 40), row('n', 35)];
    expect(say(r)).toEqual({
      head: "Başarılı isteklerde ortalama süre A'da 100 ms, B'de 200 ms: fark +100 ms.",
      rest: 'Fark tek yerde toplanıyor: servis checkout. checkout için: kendi süresinin değişmesi +79 ms, trafik payının değişmesi +1 ms.' });
    expect(say({ ...r, population: 'all' }).head).toBe("Ortalama süre A'da 100 ms, B'de 200 ms: fark +100 ms.");
  });
  it('az kayıtlı tarafta ayrım yazılmaz; tek taraflı değer adıyla', () => {
    const only = (x: Partial<SpansContributionRow>) => { const r = res({ 'service.name': [row('new', 80, x)] }); r.dims = [r.dims[2]]; return say(r).rest; };
    expect(only({ a: side(5, 3) })).toBe('Fark tek yerde toplanıyor: servis new.');
    expect(only({ a: undefined, own: undefined, mix: undefined })).toBe("Fark tek yerde toplanıyor: servis new (yalnız B'de).");
  });
  it('toplanmıyor; fark yok; az kayıt: fark uydurulmaz', () => {
    const flat = res(Object.fromEntries(KEYS.map(k => [k, [row('a', 30), row('b', 30), row('c', 25)]])));
    expect(say(flat).rest).toMatch(/^Fark tek bir yerde toplanmıyor/);
    const same = res({}, { b: side(100.2), difference: 0.2 });
    expect(whyStatus(same, 'tr')).toBe('same');
    expect(say(same)).toEqual({ head: 'Ortalama süre iki tarafta aynı: 100 ms. Ayrılacak fark yok.', rest: '' });
    expect(whyRows(same, [], AB, 'tr').every(x => x.kind !== 'values' || (x.share === null && x.values.every(v => !v.notable)))).toBe(true);
    for (const low of [res({}, { b: side(900, 12) }), res({}, { dims: [], difference: null })]) {
      expect(whyRows(low, [], AB, 'tr')).toEqual([]);
      expect(say(low)).toEqual({ head: "A ya da B'de istek az; fark parçalara ayrılmadı.", rest: '' });
    }
  });
  it('eşik üstü pay: yüzde ve puan', () => {
    const r = res({ 'service.name': [row('a', 0.1)] }, { measure: 'slow', thresholdMs: 250, a: side(0.05), b: side(0.18), difference: 0.13 });
    r.dims = [r.dims[2]];
    expect(say(r).head).toBe("250 ms üstünde süren isteklerin payı A'da %5, B'de %18: fark +13 puan.");
    expect([signedValue('slow', -0.0123, 'tr'), signedValue('slow', 0.0123, 'en')]).toEqual(['-1,23 puan', '+1.23 points']);
  });
  it('🔴 yoğunlaşma: payı zaten büyük olan değer yoğunlaşma sayılmaz', () => {
    const c = (rows: SpansContributionRow[]) => {
      const r = res({ 'service.name': rows }, { mode: 'concentration', measure: 'slow', thresholdMs: 300, a: side(0.05), b: undefined, difference: null });
      r.dims = [r.dims[2]];
      return r;
    };
    const hot = c([row('pay', 0.6, { slowShare: 0.8, a: side(0.2, 900, 0.2) }), row('cart', -0.6, { slowShare: 0.2, a: side(0, 900, 0.8) })]);
    expect(say(hot, [], null)).toEqual({ head: '300 ms üstünde süren istekler, başarılı isteklerin %5 kadarı.', rest: 'Yavaş isteklerin çoğu tek yerde: servis pay (%80).' });
    expect(whyRows(hot, [], null, 'tr')[0]).toMatchObject({ share: 0.8, values: [{ value: 'pay', slowShare: 0.8, share: 0.2, notable: true }] });
    const big = c([row('pay', 0.01, { slowShare: 0.96, a: side(0.05, 900, 0.95) }), row('cart', -0.01, { slowShare: 0.04, a: side(0.05, 900, 0.05) })]);
    expect(say(big, [], null).rest).toBe('Yavaş istekler tek bir yerde toplanmıyor.');
    expect(whyRows(c([row('a', 0, { slowShare: 0.5 }), row('b', 0, { slowShare: 0.5 })]), [], null, 'tr')).toEqual([{ key: 'service.name', kind: 'flat' }]);
    const none = { ...hot, a: side(0) };
    expect([whyRows(none, [], null, 'tr'), say(none, [], null).head]).toEqual([[], 'Bu seçimde belirgin yavaş istek yok; sürelerin hepsi birbirine yakın.']);
  });
});
