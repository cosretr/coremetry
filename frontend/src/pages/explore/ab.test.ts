// S6 — A / B farkının saf kuralları (docs/frontend/explore-ab-plan.md).
import { describe, it, expect } from 'vitest';
import type { FilterExpr, SpansCompareResult, SpansCompareSide } from '@/lib/types';
import { readUrlParams, writeUrlParams } from '@/lib/urlSchema';
import '@/lib/i18n.tr';
import { blankQuery, defaultBuilderState, type BuilderQuery } from './model';
import type { PanelData } from './PanelStack';
import {
  AB_URL_SPEC, EMPTY_AB, abCSV, abChartState, abReady, abRows, abSentence, closeAb, diffText, drillAb, mergeAbPanels, pickSides,
  sideName, trustNote, unknownCluster, type Ab,
} from './ab';
import { PRIORITY_DIMS, compareParams, dimRows, isLow } from './dims';

const [CL, NS, SVC, POD, EP] = PRIORITY_DIMS;
const q = (over: Partial<BuilderQuery> = {}): BuilderQuery => ({ ...blankQuery('A'), agg: 'p95', ...over });
const eq = (k: string, v: string): FilterExpr => ({ k, op: '=', v: [v] });
const AB: Ab = { a: [eq(CL, 'east')], b: [eq(CL, 'west')] };
const MIN = { p50: 20, p95: 200, p99: 1000 };
const side = (n: number, ms: number | null, errors = 0): SpansCompareSide => ({
  stored: n, count: n, effective: n, errors, durationMs: n * (ms ?? 0), avgMs: ms, p50Ms: ms, p95Ms: ms, p99Ms: ms,
});
const NONE = side(0, null);
const res = (rows: [string, SpansCompareSide, SpansCompareSide][], over: Partial<SpansCompareResult> = {}): SpansCompareResult => ({
  keys: [SVC], rows: rows.map(([k, a, b]) => ({ key: [k], class: 'enough', a, b })),
  total: { groups: rows.length, a: side(5000, 100, 9), b: side(4000, 160, 3) },
  rankBy: 'contribution', minSamples: MIN, weight: { mode: 'off', applied: false, rules: 0, coversRange: false }, ...over,
});

describe('adres (?ab=)', () => {
  const roundTrip = (ab: Ab | null) => readUrlParams(writeUrlParams(new URLSearchParams('q=1&range=1h'), AB_URL_SPEC, { ab }), AB_URL_SPEC).ab;
  it('🔴 yazılan aynen okunur: değerli, boş değerli, alansız, elle seçimin boş hali', () => {
    for (const ab of [AB, { a: [eq(CL, '')], b: [{ k: 'http.route', op: 'NOT EXISTS', v: [] }] } as Ab, EMPTY_AB,
      { a: [{ k: SVC, op: 'IN', v: ['a,b', 'ç "x"'] }], b: [eq(EP, 'GET /ü?x=1&y=2')] } as Ab]) expect(roundTrip(ab)).toEqual(ab);
    expect(roundTrip(null)).toBeNull();
    expect(writeUrlParams(new URLSearchParams('q=1'), AB_URL_SPEC, { ab: null }).toString()).toBe('q=1');
  });
  it('bozuk ya da sınır dışı değer karşılaştırmayı kapatır, sayfayı kırmaz', () => {
    for (const raw of ['x', '{}', '{"a":[]}', '{"a":[{"k":"","op":"=","v":["1"]}],"b":[]}', '{"a":[{"k":"k","op":"DROP","v":["1"]}],"b":[]}',
      JSON.stringify({ a: [eq(CL, 'x'.repeat(7000))], b: [] })]) {
      expect(readUrlParams(new URLSearchParams({ ab: raw }), AB_URL_SPEC).ab, raw.slice(0, 40)).toBeNull();
    }
  });
  it('iki taraf da dolmadan karşılaştırma başlamaz', () => {
    expect([abReady(null), abReady(EMPTY_AB), abReady({ a: AB.a, b: [] }), abReady(AB)]).toEqual([false, false, false, true]);
  });
});

describe('satırdan seçim', () => {
  it('ortak değer süzgece, farklı olan taraflara geçer; sıradaki boyut gelir', () => {
    const r = pickSides(q({ splitBy: [CL, SVC] }), ['east', 'cart'], ['west', 'cart'])!;
    expect(r.ab).toEqual(AB);
    expect(r.q.filters).toEqual([eq(SVC, 'cart')]);
    expect(r.q.splitBy).toEqual([EP]); // servis sabit: namespace atlanır; pod iki tarafta ortak olmaz
  });
  it('tek boyut; iki boyut da farklı; boş cluster adı bir taraftır', () => {
    expect(pickSides(q({ splitBy: [CL] }), ['east'], [''])).toMatchObject({ ab: { a: [eq(CL, 'east')], b: [eq(CL, '')] }, q: { splitBy: [NS], filters: [] } });
    expect(pickSides(q({ splitBy: [CL, SVC] }), ['east', 'cart'], ['west', 'pay'])!.ab).toEqual({ a: [eq(CL, 'east'), eq(SVC, 'cart')], b: [eq(CL, 'west'), eq(SVC, 'pay')] });
  });
  it('🔴 öncelik dışı öznitelikte boş değer NOT EXISTS olur (süzgeçte de tarafta da)', () => {
    const none: FilterExpr = { k: 'http.route', op: 'NOT EXISTS', v: [] };
    expect(pickSides(q({ splitBy: ['http.route', CL] }), ['', 'east'], ['', 'west'])!.q.filters).toEqual([none]);
    expect(pickSides(q({ splitBy: ['http.route'] }), ['/a'], [''])!.ab.b).toEqual([none]);
  });
  it('aynı satır, eksik değer ve gruplu süzgeç: seçim yok', () => {
    expect(pickSides(q({ splitBy: [CL] }), ['east'], ['east'])).toBeNull();
    expect(pickSides(q({ splitBy: [CL] }), [undefined], ['east'])).toBeNull();
    const g = { join: 'OR' as const, filters: [eq(SVC, 'a'), eq(SVC, 'b')] };
    expect(pickSides(q({ splitBy: [CL], filterGroup: g }), ['east'], ['west'])).toBeNull();
  });
  it('inme tarafın boyutunu geri getirmez; pod en son; kapatınca iki satır geri gelir', () => {
    expect(drillAb(q({ splitBy: [SVC] }), SVC, 'cart', [], AB)!.splitBy).toEqual([EP]);
    expect(drillAb(q({ splitBy: [EP], filters: [eq(SVC, 'cart')] }), EP, 'GET /', [], AB)!.splitBy).toEqual([POD]);
    expect(closeAb(q({ splitBy: [EP] }), AB).splitBy).toEqual([CL]);
    expect(unknownCluster(q({ splitBy: [EP] }))).toMatchObject({ filters: [eq(CL, '')], splitBy: [SVC] });
  });
});

describe('istek', () => {
  it('taraflar gider; cluster yalnız tarafta geçse de cluster kuralı açılır', () => {
    const p = compareParams(q({ splitBy: [SVC] }), 1, 2, AB);
    expect(p).toMatchObject({ aFilters: JSON.stringify(AB.a), bFilters: JSON.stringify(AB.b), clusterRule: 1 });
    expect(compareParams(q({ splitBy: [SVC] }), 1, 2, null)).toEqual(compareParams(q({ splitBy: [SVC] }), 1, 2));
    expect(compareParams(q({ splitBy: [SVC] }), 1, 2).aFilters).toBeUndefined();
  });
  it('grafik: iki sorgu, bölmesiz; gruplu süzgeçte VE ile eklenir', () => {
    const s = { ...defaultBuilderState(), queries: [q({ splitBy: [SVC], filters: [eq(SVC, 'cart')] })] };
    expect(abChartState(s, AB)!.queries.map(x => [x.letter, x.splitBy, x.filters])).toEqual([
      ['A', [], [eq(SVC, 'cart'), ...AB.a]], ['B', [], [eq(SVC, 'cart'), ...AB.b]]]);
    const g = { join: 'OR' as const, filters: [eq(SVC, 'a'), eq(SVC, 'b')] };
    const st = (filterGroup: BuilderQuery['filterGroup']) => ({ ...s, queries: [q({ filterGroup })] });
    expect(abChartState(st(g), AB)!.queries[1].filterGroup).toEqual({ join: 'AND', filters: AB.b, groups: [{ join: 'OR', filters: g.filters }] });
    expect(abChartState(st({ ...g, groups: [{ join: 'AND', filters: [eq(EP, 'x')] }] }), AB)).toBeNull();
  });
  it('panel birleşimi: iki adlı çizgi; biri bitmediyse ya da hata verdiyse çizgi yok', () => {
    const p = (letter: string, state: PanelData['state'] = 'ready') => ({
      key: letter, letter, desc: '', unit: 'ms', isFormula: false, state, more: 0,
      series: [{ label: 'all', color: '#000', points: [{ time: 1, value: 2 }] }],
    }) as unknown as PanelData;
    const names = { a: 'east', b: 'west' };
    const [m] = mergeAbPanels([p('A'), p('B')], 'p95', names);
    expect(m.series.map(s => s.label)).toEqual(['A: east', 'B: west']);
    expect(new Set(m.series.map(s => s.color)).size).toBe(2);
    expect(mergeAbPanels([p('A'), p('B', 'loading')], '', names)).toMatchObject([{ state: 'loading', series: [] }]);
    expect(mergeAbPanels([p('A', 'loading'), p('B', 'error')], '', names)[0].state).toBe('error');
  });
});

describe('satırlar', () => {
  const RES = res([
    ['few', side(5, 4000), side(900, 10)],           // A'da az kayıt: 4 sn'lik "fark" bir bulgu değil
    ['onlyFast', NONE, side(300, 50)],
    ['small', side(900, 100), side(900, 105)],
    ['faster', side(900, 400), side(900, 100)],
    ['onlySlow', side(400, 700), NONE],
    ['onlyFew', NONE, side(3, 9000)],
    ['slower', side(900, 100), side(900, 180)],
  ]);
  it('🔴 sıra: mutlak fark, tek taraflı (yavaş önce), en sonda az kayıtlı', () => {
    const rows = abRows(RES, [SVC], 'p95');
    expect(rows.map(r => [r.values[0], r.kind, r.diff])).toEqual([
      ['faster', 'both', -300], ['slower', 'both', 80], ['small', 'both', 5],
      ['onlySlow', 'onlyA', null], ['onlyFast', 'onlyB', null], ['few', 'low', null], ['onlyFew', 'low', null],
    ]);
    expect(rows.map(r => diffText(r, 'en')).slice(0, 4)).toEqual(['-300 ms · -75%', '+80 ms · +80%', '+5 ms · +5%', '']);
    expect(diffText(rows[1], 'tr')).toBe('+80 ms · +%80');
  });
  it('🔴 eşik ölçüye göre: p50 için 20, p95 ve ortalama için 200, p99 için 1.000 etkin kayıt', () => {
    const kinds = (n: number) => (['p50', 'p95', 'avg', 'p99'] as const).map(a => abRows(res([['x', side(n, 5), side(2000, 5)]]), [SVC], a)[0].kind);
    expect(kinds(19)).toEqual(['low', 'low', 'low', 'low']);
    expect(kinds(20)).toEqual(['both', 'low', 'low', 'low']);
    expect(kinds(200)).toEqual(['both', 'both', 'both', 'low']);
    expect(kinds(1000)).toEqual(['both', 'both', 'both', 'both']);
    // Ölçüt saklanan değil ETKİN kayıttır.
    expect(isLow({ ...side(500, 5), effective: 66 }, 'p95', MIN)).toBe(true);
  });
  it('🔴 tek nüfus tablosu da aynı eşiği uygular: sunucu 5 kayıtta da p95 döndürür', () => {
    const r = res([['x', side(5, 900), NONE], ['y', side(300, 20), NONE]]);
    expect(dimRows(r, [SVC], 'p95').map(x => x.low)).toEqual([true, false]);
    expect(dimRows(r, [SVC], 'p99').map(x => x.low)).toEqual([true, true]);
  });
});

describe('özet cümlesi', () => {
  const names = { a: 'east', b: 'west' };
  const say = (r: SpansCompareResult, lang: 'en' | 'tr' = 'en') => {
    const s = abSentence(r, abRows(r, [SVC], 'p95'), [SVC], 'p95', names, lang);
    return `${s.head} ${s.rest}`.trim();
  };
  it('fark, en büyük satır ve tek taraflı satır', () => {
    const r = res([['cart', side(900, 100), side(900, 180)], ['mail', NONE, side(2000, 40)]]);
    expect(say(r)).toBe('B (west) is 60 ms slower than A (east): A 100 ms, B 160 ms. Largest difference: cart, +80 ms. Only in B: mail, 40 ms.');
    expect(say(r, 'tr')).toBe("B (west), A'dan (east) 60 ms yavaş: A 100 ms, B 160 ms. En büyük fark: cart, +80 ms. Yalnız B'de olan: mail, 40 ms.");
  });
  it('🔴 ortak değer yok, belirgin fark yok, eşit, az kayıt', () => {
    expect(say(res([['p1', side(900, 9), NONE], ['p2', NONE, side(900, 9)]]))).toContain('A and B share no service');
    expect(say(res([['cart', side(900, 100), side(900, 110)]]))).toContain('no notable difference');
    expect(say(res([], { total: { groups: 0, a: side(900, 100), b: side(900, 100.2) } }))).toBe('A (east) and B (west) are the same: 100 ms.');
    expect(say(res([], { total: { groups: 0, a: side(900, 100), b: side(7, 900) } }))).toBe('A or B has too few records; no duration difference is calculated.');
    // Küçük bir tek taraflı satır cümleye girmez (taraf kayıtlarının %10'undan az).
    expect(say(res([['cart', side(900, 100), side(900, 180)], ['mail', NONE, side(300, 40)]]))).not.toContain('Only in');
  });
  it('taraf adı: değerler; başka işleçte süzgecin kendisi', () => {
    expect(sideName([eq(CL, ''), eq(SVC, 'cart')], 'tr')).toMatch(/ · cart$/);
    expect(sideName([{ k: 'resource.k8s.pod.name', op: 'IN', v: ['p1', 'p2'] }], 'en')).toMatch(/pod.*p1.*p2/);
  });
  it('güven uyarısı: kapalı, kural yok, aralık açılıştan önce başlıyor', () => {
    const w = { mode: 'on', applied: true, rules: 2, coversRange: true };
    expect([trustNote({ ...w, applied: false, mode: 'shadow' }), trustNote({ ...w, rules: 0 }), trustNote({ ...w, coversRange: false }), trustNote(w)])
      .toEqual(['off', 'noRules', 'partial', null]);
  });
});

it('CSV: iki taraf, fark ve sınıf; "Diğer" son satırda', () => {
  const r = res([['a,b', side(900, 100, 4), side(900, 180, 2)], ['mail', NONE, side(3, 40, 1)]], { others: { groups: 7, a: side(700, 10, 1), b: side(800, 20, 0) } });
  const csv = abCSV(r, abRows(r, [SVC], 'p95'), [SVC], 'p95', { a: 'east', b: 'west' }, 'en').trim().split('\n');
  expect(csv).toEqual([
    '# A: east', '# B: west', '# 2 of 2 combinations; the last row combines the rest', '# counts are stored spans, not corrected for sampling',
    'service.name,a_p95_ms,b_p95_ms,diff_ms,diff_pct,a_count,b_count,a_errors,b_errors,kind',
    '"a,b",100,180,80,80,900,900,4,2,both', 'mail,,40,,,0,3,0,1,low', 'Other (7 combinations),10,20,10,100,700,800,1,0,both',
  ]);
});
