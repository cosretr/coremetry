// S5 — boyut sütunlu tablonun saf kuralları (docs/frontend/explore-ab-plan.md).
import { describe, it, expect } from 'vitest';
import type { FilterExpr, SpansCompareResult, SpansCompareSide } from '@/lib/types';
import { t } from '@/lib/i18n';
import '@/lib/i18n.tr';
import { blankQuery, defaultBuilderState, type BuilderQuery, type BuilderState } from './model';
import { decodeBuilder, encodeBuilder } from './urlCodec';
import {
  ENTRY_FILTER, PRIORITY_DIMS, compareErrorText, compareParams, dimRows, dimValue, dimsChartState, dimsCSV, dimsEdit,
  drillQuery, enterDims, entryOnly, excludeQuery, freeDims, latencyAgg, moveLeft, nextDim, readyState, rowShare, shareOf, undoDrill,
  valueFilter,
} from './dims';
import { READY_VIEWS } from './presets';

const [CL, NS, SVC, POD, EP] = PRIORITY_DIMS;
const q = (over: Partial<BuilderQuery> = {}): BuilderQuery => ({ ...blankQuery('A'), agg: 'p95', ...over });
const eq = (k: string, v: string): FilterExpr => ({ k, op: '=', v: [v] });
const side = (over: Partial<SpansCompareSide> = {}): SpansCompareSide => ({
  stored: 1000, count: 1000, effective: 1000, errors: 3, durationMs: 5000, avgMs: 5, p50Ms: 4, p95Ms: 20, p99Ms: 40, ...over,
});
const res = (over: Partial<SpansCompareResult> = {}): SpansCompareResult => ({
  keys: ['cluster.resolved', 'service.name'],
  rows: [
    { key: ['east', 'checkout'], class: 'enough', a: side({ count: 600, stored: 600, errors: 4 }) },
    { key: ['', 'cart'], class: 'low', a: side({ count: 30, stored: 30, errors: 1, p95Ms: null, p99Ms: null }) },
  ],
  others: { groups: 7, a: side({ count: 370, stored: 370, errors: 5 }) },
  total: { groups: 9, a: side({ count: 1000, stored: 1000, errors: 10 }) },
  rankBy: 'duration', minSamples: { p50: 20, p95: 200, p99: 1000 },
  weight: { mode: 'off', applied: false, rules: 0, coversRange: false }, ...over,
});

describe('inme', () => {
  const rows: [string, string[], string, string[]][] = [
    // ad, bölme, basılan boyut, sonraki bölme
    ['tek boyut: sıradaki gelir', [CL], CL, [NS]],
    ['iki boyut: basılan çıkar, kalan durur', [CL, SVC], CL, [SVC]],
    ['servis namespace\'i belirler: ikisi de çıkar, pod gelir', [NS, SVC], SVC, [POD]],
    ['pod: cluster sütunu DURUR (aynı ad iki cluster\'da olabilir), endpoint gelir', [CL, NS, POD], POD, [CL, EP]],
    ['endpoint: sona gelince baştan', [EP], EP, [CL]],
    ['öncelik dışı öznitelik', ['http.method'], 'http.method', [CL]],
  ];
  for (const [name, by, k, want] of rows) {
    it(name, () => {
      const n = drillQuery(q({ splitBy: by }), k, 'x')!;
      expect(n.splitBy).toEqual(want);
      expect(n.filters).toEqual([eq(k, 'x')]);
    });
  }

  it('servisten sonra pod gelir; pod süzgeciyle yalnız endpoint kalır', () => {
    const a = drillQuery(q({ splitBy: [SVC] }), SVC, 'cart')!;
    expect(a.splitBy).toEqual([POD]);
    expect(drillQuery(a, POD, 'cart-1')!.splitBy).toEqual([EP]);
  });

  it('servis alanı ve sayfa kapsamı da sabitlenmiş sayılır', () => {
    expect(drillQuery(q({ scope: 'cart', splitBy: [EP] }), EP, 'GET /')!.splitBy).toEqual([CL]);
    expect(drillQuery(q({ scope: 'cart', splitBy: [EP] }), EP, 'GET /', [eq('cluster', 'east')])!.splitBy).toEqual([POD]);
    expect(freeDims([SVC], [eq('resource.k8s.cluster.name', 'east')])).toEqual([NS, POD, EP]);
  });

  it('gruplu süzgeçte inilmez', () => {
    const g = q({ splitBy: [CL], filterGroup: { join: 'OR', filters: [eq('a', '1'), eq('b', '2')] } });
    expect(drillQuery(g, CL, 'east')).toBeNull();
    expect(excludeQuery(g, CL, 'east')).toBeNull();
  });

  it('boş değer: bilinen boyutta boş kolon, öteki öznitelikte "alan yok"', () => {
    expect(valueFilter(CL, '')).toEqual(eq(CL, ''));
    expect(valueFilter('http.method', '')).toEqual({ k: 'http.method', op: 'NOT EXISTS', v: [] });
    expect(valueFilter('http.method', '', true)).toEqual({ k: 'http.method', op: 'EXISTS', v: [] });
    expect(drillQuery(q({ splitBy: ['http.method'] }), 'http.method', '')!.filters).toEqual([{ k: 'http.method', op: 'NOT EXISTS', v: [] }]);
  });

  it('hariç tutma bölmeyi korur', () => {
    expect(excludeQuery(q({ splitBy: [CL, SVC] }), SVC, 'cart')).toMatchObject({ splitBy: [CL, SVC], filters: [{ k: SVC, op: '!=', v: ['cart'] }] });
  });

  it('nextDim: serbest boyut kalmadıysa yok', () => {
    expect(nextDim(EP, [], [CL, SVC, POD, EP].map(k => eq(k, 'x')))).toBeUndefined();
  });

  it('sıra değişimi', () => {
    expect(moveLeft([CL, NS, SVC], 2)).toEqual([CL, SVC, NS]);
    expect(moveLeft([CL, NS], 0)).toEqual([CL, NS]);
  });
});

describe('geri adım ve düzenleme', () => {
  it('geçmiş yokken Geri: son boyut süzgeci kalkar, boyut başa döner', () => {
    const a = q({ filters: [ENTRY_FILTER, eq(CL, 'east'), eq('http.method', 'GET')], splitBy: [NS] });
    expect(undoDrill(a)).toMatchObject({ filters: [ENTRY_FILTER, eq('http.method', 'GET')], splitBy: [CL, NS] });
    expect(undoDrill(q({ filters: [ENTRY_FILTER] }))).toBeNull();
  });

  it('çipi × ile kaldırmak da boyutu döndürür; en çok 3 boyut', () => {
    const a = q({ filters: [eq(CL, 'east')], splitBy: [NS] });
    expect(dimsEdit(a, { ...a, filters: [] }).splitBy).toEqual([CL, NS]);
    const full = q({ filters: [eq(CL, 'east')], splitBy: [NS, SVC, EP] });
    expect(dimsEdit(full, { ...full, filters: [] }).splitBy).toEqual([NS, SVC, EP]);
    // Değeri değişen çip kalkmış sayılmaz.
    expect(dimsEdit(a, { ...a, filters: [eq(CL, 'west')] }).splitBy).toEqual([NS]);
  });

  it('karar 4: yeni yanıt süresi ölçüsü giriş çipiyle gelir; kaldırılınca geri gelmez', () => {
    const count = q({ agg: 'count' });
    const lat = dimsEdit(count, { ...count, agg: 'p95' });
    expect(lat.filters).toEqual([ENTRY_FILTER]);
    const removed = dimsEdit(lat, { ...lat, filters: [] });
    expect(removed.filters).toEqual([]);
    expect(dimsEdit(removed, { ...removed, agg: 'p99' }).filters).toEqual([]);
    const own = q({ agg: 'count', filters: [eq('kind', 'client')] });
    expect(dimsEdit(own, { ...own, agg: 'p95' }).filters).toEqual([eq('kind', 'client')]);
  });

  it('entryOnly: yalnız server / consumer süzgecinde "istek" yazılır', () => {
    expect(entryOnly([ENTRY_FILTER])).toBe(true);
    expect(entryOnly([eq('kind', 'server')])).toBe(true);
    expect(entryOnly([eq('kind', 'client')])).toBe(false);
    expect(entryOnly([])).toBe(false);
  });
});

describe('görünüme geçiş', () => {
  it('dokunulmamış sorgu yanıt süresi sorusuna döner', () => {
    const s = enterDims(defaultBuilderState());
    expect(s.viz).toBe('dims');
    expect(s.queries[0]).toMatchObject({ agg: 'p95', splitBy: [CL], filters: [ENTRY_FILTER] });
  });

  it('🔴 kurulmuş sorguya süzgeç eklenmez, ölçüsü değişmez', () => {
    const saved: BuilderState = { ...defaultBuilderState(), queries: [q({ agg: 'p99', filters: [eq(SVC, 'cart')] })] };
    const s = enterDims(saved);
    expect(s.queries[0]).toEqual({ ...saved.queries[0], splitBy: [CL] });
    const split: BuilderState = { ...saved, queries: [q({ splitBy: [EP] })] };
    expect(enterDims(split).queries).toBe(split.queries);
  });

  it('🔴 görünüm adreste taşınır; eski görünümlerin kodlaması değişmez', () => {
    const s = enterDims(defaultBuilderState());
    expect(decodeBuilder(encodeBuilder(s))).toEqual(s);
    const old: BuilderState = { ...defaultBuilderState(), viz: 'table', queries: [q({ splitBy: [SVC] })] };
    expect(decodeBuilder(encodeBuilder(old))).toEqual(old);
    expect(encodeBuilder(old)).not.toContain('dims');
  });

  it('grafik: tek sorgu, 5 çizgi, önceki dönem yok; metrik sorgusu atlanır', () => {
    const s: BuilderState = { ...defaultBuilderState(), viz: 'dims', cmp: '24h', formula: 'A/B', queries: [{ ...blankQuery('A', 'metric'), metric: 'm' }, { ...q(), letter: 'B' }] };
    expect(dimsChartState(s)).toMatchObject({ formula: '', cmp: undefined, topN: 5, queries: [{ letter: 'B' }] });
  });
});

describe('yanıt', () => {
  it('🔴 sütunlar ADLA eşlenir: bölme sırası sunucununkinden farklı', () => {
    const r = dimRows(res(), [SVC, CL], 'p95');
    expect(r.map(x => x.values)).toEqual([['checkout', 'east'], ['cart', '']]);
    expect(dimRows(res(), [CL, SVC], 'p95')[0].values).toEqual(['east', 'checkout']);
    expect(dimRows(res(), ['http.route'], 'p95')[0].values).toEqual([undefined]);
  });

  it('az kayıt: null süre 0 olmaz; ortalamada sınıf söyler', () => {
    expect(dimRows(res(), [SVC], 'p95')[1]).toMatchObject({ latency: null, low: true });
    expect(dimRows(res(), [SVC], 'p50')[1]).toMatchObject({ latency: 4, low: false });
    expect(dimRows(res(), [SVC], 'avg')[1]).toMatchObject({ latency: 5, low: true });
  });

  it('boş değerlerin adı', () => {
    expect(dimValue(CL, '', 'tr')).toBe(t('exploreP.clusterUnknown', 'tr'));
    expect(dimValue(SVC, '', 'tr')).toBe('değer yok');
    expect(dimValue(SVC, undefined, 'tr')).toBe('—');
  });

  it('ölçü eşlemesi', () => {
    expect(latencyAgg({ agg: 'p50', metric: 'duration_ms' })).toEqual({ agg: 'p50', replaced: false });
    expect(latencyAgg({ agg: 'count', metric: '' })).toEqual({ agg: 'p95', replaced: false });
    expect(latencyAgg({ agg: 'p999', metric: 'duration_ms' })).toEqual({ agg: 'p95', replaced: true });
    expect(latencyAgg({ agg: 'p95', metric: 'http.status_code' })).toEqual({ agg: 'p95', replaced: true });
  });

  it('istek: süzgeç, cluster kuralı, servis alanı', () => {
    const p = compareParams(q({ scope: 'cart', splitBy: [CL, EP], filters: [ENTRY_FILTER] }), 1, 2);
    expect(p).toMatchObject({ from: 1, to: 2, groupBy: 'cluster,name', clusterRule: 1 });
    expect(JSON.parse(p.filters!)).toEqual([eq('service.name', 'cart'), ENTRY_FILTER]);
    expect(compareParams(q({ splitBy: [EP] }), 1, 2)).toEqual({ from: 1, to: 2, groupBy: 'name' });
  });

  it('hata metni iki dilde; gövde yoksa ham metin', () => {
    const e = new Error('HTTP 413: {"code":"memory","error":"Memory limit exceeded","errorTr":"Bellek sınırı aşıldı"}');
    expect(compareErrorText(e, 'tr')).toBe('Bellek sınırı aşıldı');
    expect(compareErrorText(e, 'en')).toBe('Memory limit exceeded');
    expect(compareErrorText(new Error('HTTP 502: bad gateway'), 'tr')).toContain('Sunucuya ulaşılamadı');
  });

  it('🔴 satırlar + "Diğer" = genel toplam (CSV\'den okunur)', () => {
    const r = res();
    const csv = dimsCSV(r, dimRows(r, [CL, SVC], 'p95'), [CL, SVC], 'p95', 'tr').trim().split('\n');
    expect(csv[0]).toBe('# 2 of 9 combinations; the last row combines the rest');
    const body = csv.filter(l => !l.startsWith('#'));
    expect(body[0]).toBe('cluster,service.name,p95_ms,count,stored,errors,low_sample');
    const sum = (i: number) => body.slice(1).reduce((s, l) => s + Number(l.split(',')[i]), 0);
    expect([sum(3), sum(5)]).toEqual([r.total.a.count, r.total.a.errors]);
    expect(body[2]).toBe(',cart,,30,30,1,1'); // az kayıt: süre boş, 0 değil
    expect(body[3]).toBe('Diğer (7 birleşim),,20,370,370,5,');
  });

  it('düzeltme açıkken CSV hata oranını da yazar', () => {
    const r = res({ weight: { mode: 'on', applied: true, rules: 2, coversRange: true } });
    expect(dimsCSV(r, dimRows(r, [SVC], 'p95'), [SVC], 'p95', 'en')).toContain('error_rate_pct');
  });
});

describe('hazır görünümler ve pay', () => {
  it('her hazır görünüm Boyutlar\'ı açar, servis kalır, eski süzgeç ve formül gider', () => {
    const s0: BuilderState = { ...defaultBuilderState(), formula: 'A * 2', queries: [{ ...blankQuery('A'), scope: 'cart', filters: [{ k: 'x', op: '=', v: ['1'] }] }] };
    for (const v of READY_VIEWS) {
      const s = readyState(s0, v);
      expect(s, v.key).toMatchObject({ viz: 'dims', formula: '', queries: [{ scope: 'cart', agg: v.agg, splitBy: v.splitBy, filters: v.filters }] });
      expect([t(`exploreP.ready.${v.key}`, 'tr'), t(`exploreP.ready.${v.key}Tip`, 'en')].join(), v.key).not.toContain('exploreP.');
    }
  });
  it('🔴 pay seçili ölçününkidir; yüzdelikte istek payı', () => {
    const a = { stored: 1, count: 25, effective: 25, errors: 9, durationMs: 80, avgMs: 1, p50Ms: 1, p95Ms: 1, p99Ms: 1 };
    const all = { ...a, count: 100, errors: 10, durationMs: 160 };
    const of = (agg: 'count' | 'errors' | 'sum' | 'p95') => rowShare(a, all, shareOf({ agg, metric: agg === 'sum' || agg === 'p95' ? 'duration_ms' : '' }));
    expect([of('count'), of('errors'), of('sum'), of('p95')]).toEqual([0.25, 0.9, 0.5, 0.25]);
    expect(rowShare(a, { ...all, errors: 0 }, 'errors')).toBeNull();
  });
  it('sayım ölçülerinde liste o sayıya göre seçilir', () => {
    const rank = (agg: 'count' | 'error_rate' | 'p95') => compareParams({ ...blankQuery('A'), agg, splitBy: ['name'], metric: agg === 'p95' ? 'duration_ms' : '' }, 1, 2).rank;
    expect([rank('count'), rank('error_rate'), rank('p95')]).toEqual(['count', 'errors', undefined]);
  });
});
