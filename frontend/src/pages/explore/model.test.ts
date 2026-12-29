import { describe, it, expect, vi } from 'vitest';
import {
  blankQuery, exemplarDescriptor, pinnedService, pinnedOperation, operationOf, withOperation, durationOf, withDuration, effectiveFilterGroup, narrowGroup, querySignature, serviceContext, serviceOfFilters,
  seriesGroupLabel, dimensionLabels, queryDesc, queryUnit, compareOffsetNs, compareLabel,
  duplicateQueryAt, MAX_QUERIES,
  type BuilderQuery, type ExploreCompare, vizDisabledFor } from './model';
import type { FilterExpr, FilterGroup } from '@/lib/types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

// explore-v2 Phase-3 — pins the exemplar-eligibility gate and the SLO/deploy
// service-pin extraction. exemplarDescriptor mirrors the backend planner
// (chstore/metricresolve.go tierDimColumn + spanmetricStateAgg): a query the
// rollups can't serve MUST return null, or the panel fires a resolveMetric
// that falls back to the raw-spans path and returns no exemplars anyway —
// a wasted billion-row-window query per render cycle.

const f = (k: string, v: string, op: FilterExpr['op'] = '='): FilterExpr =>
  ({ k, op, v: [v] });

const q = (over: Partial<BuilderQuery>): BuilderQuery =>
  ({ ...blankQuery('A'), ...over });

describe('exemplarDescriptor', () => {
  it('accepts a plain p95 duration query and maps it onto spanmetrics', () => {
    const d = exemplarDescriptor(q({
      agg: 'p95', metric: 'duration_ms', scope: 'checkout',
      splitBy: ['name'], filters: [f('kind', 'server')],
    }));
    expect(d).not.toBeNull();
    expect(d!.source).toBe('spanmetrics');
    expect(d!.metric).toBe('duration_milliseconds_bucket');
    expect(d!.agg).toBe('p95');
    expect(d!.filters).toEqual({ 'service.name': 'checkout', kind: 'server' });
    expect(d!.groupBy).toEqual(['name']);
  });

  it('maps count-shaped aggs onto calls_total with no groupBy when splitBy empty', () => {
    const d = exemplarDescriptor(q({ agg: 'rate' }));
    expect(d).not.toBeNull();
    expect(d!.metric).toBe('calls_total');
    expect(d!.groupBy).toBeUndefined();
  });

  // Table of rejections — every row is a query the rollups cannot serve.
  const rejects: Array<[string, Partial<BuilderQuery>]> = [
    ['metric source',            { source: 'metric', metric: 'jvm.gc.pause', agg: 'avg' }],
    ['DSL present',              { dsl: 'duration > 500ms' }],
    ['p999 (not on rollups)',    { agg: 'p999', metric: 'duration_ms' }],
    ['min (not on rollups)',     { agg: 'min', metric: 'duration_ms' }],
    ['non-duration field',       { agg: 'p95', metric: 'http.response_size' }],
    ['off-dim filter',           { filters: [f('db.system', 'postgresql')] }],
    ['non-eq operator',          { filters: [{ k: 'kind', op: 'IN', v: ['server', 'client'] }] }],
    ['off-dim splitBy',          { splitBy: ['db.system'] }],
    ['contradictory dup filter', { filters: [f('kind', 'server'), f('kind', 'client')] }],
    // gap-2 → Explore: a genuine OR / nested group can't be expressed as the
    // resolver's equality-only filter map, so it must fall to raw spanMetric.
    ['grouped OR filter', {
      filterGroup: { join: 'OR', filters: [f('kind', 'server'), f('kind', 'client')] },
    }],
  ];
  for (const [name, over] of rejects) {
    it(`rejects: ${name}`, () => {
      expect(exemplarDescriptor(q(over))).toBeNull();
    });
  }

  it('accepts a duplicate filter that agrees (no information lost in the map)', () => {
    const d = exemplarDescriptor(q({ filters: [f('kind', 'server'), f('kind', 'server')] }));
    expect(d).not.toBeNull();
  });

  // A flat-AND group is inert (byte-identical to the flat chip path), so it
  // must NOT disqualify the resolver — exemplars keep working for it.
  it('accepts a flat-AND filterGroup (inert; exemplars still resolve)', () => {
    const d = exemplarDescriptor(q({
      agg: 'p95', metric: 'duration_ms',
      filterGroup: { join: 'AND', filters: [f('kind', 'server')] },
    }));
    expect(d).not.toBeNull();
  });
});

describe('pinnedService / pinnedOperation', () => {
  it('scope slot wins', () => {
    expect(pinnedService(q({ scope: 'checkout' }))).toBe('checkout');
  });
  it('single service.name = chip pins', () => {
    expect(pinnedService(q({ filters: [f('service.name', 'cart')] }))).toBe('cart');
  });
  it('two service chips = ambiguous = no pin', () => {
    expect(pinnedService(q({
      filters: [f('service.name', 'cart'), f('service.name', 'checkout')],
    }))).toBe('');
  });
  it('non-eq service chip does not pin', () => {
    expect(pinnedService(q({ filters: [f('service.name', 'cart', 'LIKE')] }))).toBe('');
  });
  it('operation pin from a single name = chip', () => {
    expect(pinnedOperation(q({ filters: [f('name', 'GET /cart')] }))).toBe('GET /cart');
    expect(pinnedOperation(q({}))).toBe('');
  });
});

describe('serviceOfFilters / serviceContext — önerilerin servisi', () => {
  const kind = f('kind', 'server');
  it('tek "=" servis çipi; birden çok ya da başka işleçte yok', () => {
    expect(serviceOfFilters([f('resource.service.name', 'cart'), kind])).toBe('cart');
    expect(serviceOfFilters([f('service.name', 'cart'), f('service.name', 'pay')])).toBe('');
    expect(serviceOfFilters([f('service.name', 'cart', '!=')])).toBe('');
  });
  it('servis süzgeçlerin başına bir kez eklenir', () => {
    expect(serviceContext('cart', [kind])).toEqual([f('service.name', 'cart'), kind]);
    expect(serviceContext('cart', [f('service.name', 'cart')])).toEqual([f('service.name', 'cart')]);
    expect(serviceContext('', [kind])).toEqual([kind]);
  });
});

describe('durationOf / withDuration — Süre alanı', () => {
  const kind = f('kind', 'server');
  it('duration_ms sınırlarını yazar, değiştirir, kaldırır; öteki süzgeçler durur', () => {
    const next = withDuration(q({ filters: [kind] }), { min: '500', max: '' });
    expect(next.filters).toEqual([f('duration_ms', '500', '>='), kind]);
    expect(durationOf(next)).toEqual({ min: '500', max: '' });
    expect(withDuration(next, { min: '100', max: '900' }).filters).toEqual([f('duration_ms', '100', '>='), f('duration_ms', '900', '<='), kind]);
    expect(withDuration(next, { min: '', max: '' }).filters).toEqual([kind]);
  });
  it('özet tablo süreye göre süzemez: sorgu ham kayda iner', () => {
    expect(exemplarDescriptor(withDuration(q({ agg: 'p95', scope: 'cart' }), { min: '500', max: '' }))).toBeNull();
  });
  it('kökü VEYA olan grupta alan çizilmez', () => {
    expect(durationOf(q({ filterGroup: { join: 'OR', filters: [kind] } }))).toBeNull();
  });
});

describe('operationOf / withOperation — Operasyon alanı', () => {
  const kind = f('kind', 'server');
  it('seçim `name =` süzgecidir; özet tablo yolu ve SLO eşleşmesi sürer', () => {
    const next = withOperation(q({ agg: 'p95', scope: 'cart', filters: [kind] }), 'GET /cart');
    expect(next.filters).toEqual([f('name', 'GET /cart'), kind]);
    expect(operationOf(next)).toBe('GET /cart');
    expect(pinnedOperation(next)).toBe('GET /cart');
    expect(exemplarDescriptor(next)!.filters).toEqual({ 'service.name': 'cart', name: 'GET /cart', kind: 'server' });
  });
  it('yeni seçim eskisinin yerine geçer, boş seçim kaldırır; diğer süzgeçler durur', () => {
    const one = q({ filters: [f('operation', 'GET /a'), kind] });
    expect(operationOf(one)).toBe('GET /a');
    expect(withOperation(one, 'GET /b').filters).toEqual([f('name', 'GET /b'), kind]);
    expect(withOperation(one, '').filters).toEqual([kind]);
  });
  it('eşitlik dışı ya da birden çok ad alanda görünmez', () => {
    expect(operationOf(q({ filters: [f('name', 'GET', 'LIKE')] }))).toBe('');
    expect(operationOf(q({ filters: [f('name', 'a'), f('name', 'b')] }))).toBe('');
  });
  it('AND grupta gruba da yazılır; kökü OR olan grupta alan yok', () => {
    const nested = q({ filterGroup: { join: 'AND', filters: [kind], groups: [{ join: 'OR', filters: [f('http.route', '/a'), f('http.route', '/b')] }] } });
    const next = withOperation(nested, 'GET /cart');
    expect(next.filterGroup!.filters).toEqual([f('name', 'GET /cart'), kind]);
    expect(next.filterGroup!.groups).toEqual(nested.filterGroup!.groups);
    expect(querySignature(next, 0)).not.toBe(querySignature(nested, 0));
    expect(operationOf(q({ filterGroup: { join: 'OR', filters: [kind] } }))).toBeNull();
  });
});

describe('dimensionLabels / queryDesc (S2: Y3, Y4)', () => {
  it('servis ve cluster ayrı, okunur ad alır', () => {
    expect(dimensionLabels(['service.name', 'k8s.cluster.name', 'resource.k8s.pod.name', 'k8s.namespace.name', 'name', 'deployment.environment.name', 'http.route']))
      .toEqual(['service', 'cluster', 'pod', 'namespace', 'operation', 'env', 'route']);
  });
  it('kısa adı çakışan alanlar tam adla yazılır', () => {
    expect(dimensionLabels(['db.system', 'messaging.system'])).toEqual(['db.system', 'messaging.system']);
    expect(dimensionLabels(['resource.app.tier', 'span.app.tier'])).toEqual(['resource.app.tier', 'span.app.tier']);
  });
  it('🔴 süzgeci farklı A ve B aynı başlığı almaz', () => {
    const a = queryDesc(q({ agg: 'p95', metric: 'duration_ms', filters: [f('cluster', 'east')] }));
    const b = queryDesc(q({ agg: 'p95', metric: 'duration_ms', filters: [f('cluster', 'west')] }));
    expect(a).toBe('p95 of duration_ms · cluster=east');
    expect(b).toBe('p95 of duration_ms · cluster=west');
  });
  it('işleç, çok değer, varlık, grup ve DSL başlıkta', () => {
    expect(queryDesc(q({ agg: 'rate', scope: 'cart', splitBy: ['service.name'], filters: [
      { k: 'http.status_code', op: '>=', v: ['500'] }, { k: 'k8s.pod.name', op: 'IN', v: ['a', 'b'] }, { k: 'db.system', op: 'EXISTS', v: [] },
    ] }))).toBe('rate · cart · http.status_code >= 500 · pod IN (a, b) · db.system EXISTS by service');
    expect(queryDesc(q({ agg: 'rate', dsl: 'duration > 1s\nkind = server', filterGroup: { join: 'OR', filters: [f('cluster', 'a')], groups: [{ join: 'AND', filters: [f('name', 'x'), f('kind', 'server')] }] } })))
      .toBe('rate · (cluster=a OR (operation=x AND kind=server)) · duration > 1s; kind = server');
  });
});

describe('seriesGroupLabel', () => {
  it('matches the PanelStack label derivation (key tail + value, comma-joined)', () => {
    const query = q({ splitBy: ['service.name', 'name'] });
    expect(seriesGroupLabel(query, ['cart', 'GET /cart'], 'desc'))
      .toBe('service=cart, operation=GET /cart');
  });
  it('falls back to the query desc when there is no group', () => {
    expect(seriesGroupLabel(q({}), [], 'count')).toBe('count');
  });
  // v0.8.411 — agg=band folds the quantile into the LAST groupKey
  // element (one more than splitBy); it must name the line, not be
  // mislabeled as a split dimension.
  it('band: bare quantile names the line', () => {
    expect(seriesGroupLabel(q({ agg: 'band' }), ['p95'], 'desc')).toBe('p95');
  });
  it('band: grouped key keeps split labels aligned + appends the quantile', () => {
    const query = q({ agg: 'band', splitBy: ['service.name'] });
    expect(seriesGroupLabel(query, ['checkout', 'p99'], 'desc'))
      .toBe('service=checkout \u00b7 p99');
  });
  it('band: non-band queries are untouched by the peel', () => {
    const query = q({ agg: 'p95', splitBy: ['service.name'] });
    expect(seriesGroupLabel(query, ['checkout'], 'desc')).toBe('service=checkout');
  });
});

// ---------------------------------------------------------------------------
// queryUnit — v0.9.801. Panelin GÖRÜNTÜ birimini çözen tek fonksiyon.
//
// Operatör raporu (Explore süre metrikleri çıplak saniye basıyordu) iki ayrı
// kusur ortaya çıkardı ve ikisi de buradan geçer:
//   1. tohum yolları q.unit'i hiç doldurmuyordu → '' → birimsiz panel
//      (doldurma tarafı metricUnits.test.ts'te),
//   2. dolan birim HAM OTLP'ydi ve Grafana kimliğine çevrilmiyordu —
//      's'/'ms' iki alfabede aynı yazıldığı için o dal KAZARA doğruydu,
//      'By'/'1' ise bilinmeyen kimlik olarak iniyordu.
//
// SPAN DALI PİNLİ: bu değişiklik span sorgularının birimine dokunmaz.
// ---------------------------------------------------------------------------
describe('queryUnit', () => {
  const metricQ = (over: Partial<BuilderQuery>): BuilderQuery =>
    ({ ...blankQuery('A', 'metric'), ...over });

  const metricCases: [string, string][] = [
    ['s', 's'],           // prod semconv süre metriği → alt-saniye "348 ms" olur
    ['ms', 'ms'],         // lokal demo süre metriği
    ['ns', 'ns'],
    ['By', 'bytes'],      // UCUM → Grafana kimliği (eskiden ham geçiyordu)
    ['%', 'percent'],
    ['1', ''],            // boyutsuz = birim YOK
    ['', ''],             // katalogda birim yok → dürüstçe birimsiz
    ['{request}', ''],    // UCUM annotation → ham sayı
    ['furlong', ''],      // bilinmeyen → sessizce ms DEĞİL
  ];
  for (const [raw, want] of metricCases) {
    it(`metric source: katalog '${raw}' → panel '${want}'`, () => {
      expect(queryUnit(metricQ({ metric: 'm', unit: raw }))).toBe(want);
    });
  }

  // v0.9.1201 — metrik-kaynak rate birimi SANİYELİK: bytes→Bps,
  // birimsiz→/s; süre counter'ının hızı oran-benzeri, birim UYDURULMAZ.
  // increase pencere-toplamı: taban birim aynen kalır.
  const rateCases: [string, string, string][] = [
    ['rate', 'By', 'Bps'],
    ['rate', '1', '/s'],
    ['rate', '', '/s'],
    ['rate', 's', ''],
    ['rate', 'ms', ''],
    ['increase', 'By', 'bytes'],
    ['increase', '1', ''],
  ];
  for (const [agg, raw, want] of rateCases) {
    it(`metric source: ${agg} + katalog '${raw}' → panel '${want}'`, () => {
      expect(queryUnit(metricQ({ metric: 'm', unit: raw, agg }))).toBe(want);
    });
  }

  // spanAggUnit sözleşmesi DEĞİŞMEDİ — bu satırlar regresyon çapası.
  const spanCases: [string, string][] = [
    ['count', ''], ['rate', '/s'], ['per_min', '/min'], ['error_rate', '%'],
    ['apdex', ''], ['avg', 'ms'], ['p95', 'ms'], ['p999', 'ms'], ['band', 'ms'],
  ];
  for (const [agg, want] of spanCases) {
    it(`span source: ${agg} → '${want}'`, () => {
      expect(queryUnit(q({ agg }))).toBe(want);
    });
  }

  it('span sorgusunun q.unit alanı GÖRMEZDEN gelinir (birim agg\'den)', () => {
    expect(queryUnit(q({ agg: 'p95', unit: 'By' }))).toBe('ms');
  });
});

// ── v0.9.824 — önceki döneme karşılaştırma penceresi ────────────────────────
//
// compareOffsetNs, hayaletin bugünün eksenine BİREBİR bindirilmesini sağlayan
// tek sayı. Yanlış olursa grafik yine çizilir — yalnız yanlış yerde, ve bunu
// gösteren hiçbir şey yoktur. Bu yüzden üç kip de, DST sınırı da tabloda.

describe('compareOffsetNs (v0.9.824)', () => {
  // 2026-08-08 10:00Z → 11:00Z, unix ns.
  const from = Date.UTC(2026, 7, 8, 10, 0, 0) * 1e6;
  const to = Date.UTC(2026, 7, 8, 11, 0, 0) * 1e6;

  const cases: Array<{ cmp: ExploreCompare | undefined; want: number; why: string }> = [
    { cmp: undefined, want: 0, why: 'kapalı — ikinci fan-out HİÇ koşmaz' },
    { cmp: '24h', want: 24 * 3600 * 1e9, why: 'tam 24 saat' },
    { cmp: '7d', want: 7 * 24 * 3600 * 1e9, why: 'tam 7 gün' },
    { cmp: 'prev', want: 3600 * 1e9, why: 'pencerenin kendi genişliği (1 saat)' },
  ];
  for (const c of cases) {
    it(`${c.cmp ?? '(kapalı)'} → ${c.why}`, () => {
      expect(compareOffsetNs(c.cmp, from, to)).toBe(c.want);
    });
  }

  it('prev: 7 günlük pencerede offset de 7 gün', () => {
    const f = Date.UTC(2026, 7, 1) * 1e6;
    const t = Date.UTC(2026, 7, 8) * 1e6;
    expect(compareOffsetNs('prev', f, t)).toBe(7 * 24 * 3600 * 1e9);
  });

  it('ters / sıfır pencerede prev = 0 (hayalet KAPANIR, uydurulmuş kaydırma yok)', () => {
    expect(compareOffsetNs('prev', to, from)).toBe(0);
    expect(compareOffsetNs('prev', from, from)).toBe(0);
  });

  // DST — asıl mesele. 2026'da Avrupa'da saatler 25 Ekim'de geri alınıyor.
  // O sınırı KAPSAYAN bir pencerede bile offset TAM 24 saattir: hesap UTC
  // nanosaniye aritmetiği, takvim değil. Takvim-duyarlı bir offset kullansaydık
  // hayalet kovaları bir saat kayar ve çizgi güncelin YANINA değil ARASINA
  // düşerdi — operatör bunu "veri kaymış" diye okur.
  it('DST sınırını geçen pencerede bile 24h TAM 24 saat (UTC ns aritmetiği)', () => {
    const dstFrom = Date.UTC(2026, 9, 25, 0, 30, 0) * 1e6;   // 25 Ekim 00:30Z
    const dstTo = Date.UTC(2026, 9, 25, 3, 30, 0) * 1e6;
    expect(compareOffsetNs('24h', dstFrom, dstTo)).toBe(24 * 3600 * 1e9);
    // prev de saf fark — 3 saat, 4 değil.
    expect(compareOffsetNs('prev', dstFrom, dstTo)).toBe(3 * 3600 * 1e9);
  });

  it('offset pencereden BAĞIMSIZ (24h/7d) — aralık değişimi kaydırmayı oynatmaz', () => {
    const wide = compareOffsetNs('24h', from, from + 30 * 24 * 3600 * 1e9);
    expect(wide).toBe(compareOffsetNs('24h', from, to));
  });
});

describe('compareLabel', () => {
  it.each([
    ['24h', '24 saat önce'],
    ['7d', '7 gün önce'],
    ['prev', 'önceki pencere'],
  ] as const)('%s → %s', (cmp, want) => {
    expect(compareLabel(cmp)).toBe(want);
  });

  it('kapalı kip boş metin (şerit başlığı hiç çizilmez)', () => {
    expect(compareLabel(undefined)).toBe('');
  });
});

// ── v0.9.847 — sorgu çoğaltma ───────────────────────────────────────────────
//
// Çoğaltmanın TEK gerçek riski SIĞ kopyadır: filters / splitBy / filterGroup
// referans tiplerdir ve `{...src}` iki sorguyu aynı dizilere bağlar. Bunun
// belirtisi sessizdir — kopyaya bir çip eklenir, ORİJİNAL panel de değişir,
// hiçbir hata mesajı çıkmaz. Bu blok o sızıntıyı her alan için ayrı ayrı
// zorlar; hepsi tek bir "deep clone" iddiasına dayandığı için biri kaçarsa
// diğerleri de kaçardı.

describe('duplicateQueryAt (v0.9.847)', () => {
  const src = (): BuilderQuery => q({
    agg: 'p95', metric: 'duration_ms', scope: 'checkout',
    splitBy: ['name'], filters: [f('kind', 'server')], dsl: 'duration > 500ms',
    filterGroup: { join: 'OR', filters: [f('status_code', 'error')] },
  });

  it('kopyayı KAYNAĞIN HEMEN ALTINA, sıradaki harfle ekler', () => {
    const before = [q({ letter: 'A' }), q({ letter: 'B' })];
    const after = duplicateQueryAt(before, 0);
    // A çoğaltıldı → boş harf C; kopya A'nın altında, B aşağı kaydı.
    expect(after.map(x => x.letter)).toEqual(['A', 'C', 'B']);
  });

  it('kopya, kaynağın HER alanını aynen taşır (harf hariç)', () => {
    const [orig] = [src()];
    const after = duplicateQueryAt([orig], 0);
    const copy = after[1];
    expect(copy.letter).toBe('B');
    expect({ ...copy, letter: orig.letter }).toEqual(orig);
  });

  it('DERİN kopya: kopyanın çipini değiştirmek orijinali ETKİLEMEZ', () => {
    const orig = src();
    const after = duplicateQueryAt([orig], 0);
    const copy = after[1];
    copy.filters.push(f('http.method', 'POST'));
    copy.splitBy.push('service.name');
    copy.filterGroup!.filters!.push(f('kind', 'client'));
    expect(orig.filters).toHaveLength(1);
    expect(orig.splitBy).toEqual(['name']);
    expect(orig.filterGroup!.filters).toHaveLength(1);
  });

  it('DERİN kopya, ters yönde de: orijinali değiştirmek kopyaya sızmaz', () => {
    const orig = src();
    const after = duplicateQueryAt([orig], 0);
    orig.filters.push(f('http.method', 'GET'));
    expect(after[1].filters).toHaveLength(1);
  });

  it('dolu builder (MAX_QUERIES) GİRDİYİ AYNEN döner — yeni dizi bile yok', () => {
    const full = ['A', 'B', 'C', 'D'].map(l => q({ letter: l }));
    expect(full).toHaveLength(MAX_QUERIES);
    expect(duplicateQueryAt(full, 0)).toBe(full);
  });

  it('geçersiz indekste GİRDİ AYNEN döner', () => {
    const one = [q({ letter: 'A' })];
    expect(duplicateQueryAt(one, 7)).toBe(one);
    expect(duplicateQueryAt(one, -1)).toBe(one);
  });

  it('girdi dizisini MUTASYONA uğratmaz (yeni dizi döner)', () => {
    const before = [q({ letter: 'A' })];
    const after = duplicateQueryAt(before, 0);
    expect(before).toHaveLength(1);
    expect(after).not.toBe(before);
    expect(after).toHaveLength(2);
  });
});

// v0.10.393 — dış skill denetimi A10: pay/yığın toplanamaz birimde kapalı.
describe('vizDisabledFor', () => {
  it('toplanabilir birimlerde hiçbir şey kapanmaz', () => {
    expect(vizDisabledFor(['', 'rps', 'By'])).toEqual({});
  });
  it('ms ya da % varsa pie ve stacked sebebiyle kapanır', () => {
    const d = vizDisabledFor(['rps', 'ms']);
    expect(Object.keys(d).sort()).toEqual(['pie', 'stacked']);
    expect(d.pie).toContain('ms');
    expect(vizDisabledFor(['%']).stacked).toContain('%');
  });
});

describe('exemplarDescriptor — apdex özet yoluna gitmez (Y8)', () => {
  it('apdex → null, per_min → özet', () => {
    expect(exemplarDescriptor(q({ agg: 'apdex', metric: '' }))).toBeNull();
    expect(exemplarDescriptor(q({ agg: 'per_min', metric: '' }))).not.toBeNull();
  });
});

// Kök VEYA: servis çipi yan yana yazılınca bütün servisler sayıya giriyordu.
// Tarif değil ANLAM sınanır: grup küçük bir kayıt kümesinde değerlendirilir.
describe('narrowGroup — daraltma her zaman VE', () => {
  type Rec = Record<string, string>;
  const leaf = (r: Rec, x: FilterExpr) => r[x.k] === x.v[0];
  // Sunucudaki kural: tek seviye alt grup, kendi alt grupları okunmaz.
  const sub = (r: Rec, g: FilterGroup) => (g.join === 'OR' ? g.filters.some(x => leaf(r, x)) : g.filters.every(x => leaf(r, x)));
  const hit = (r: Rec, g: FilterGroup) => {
    const parts = [...g.filters.map(x => leaf(r, x)), ...(g.groups ?? []).filter(s => s.filters.length).map(s => sub(r, s))];
    return g.join === 'OR' ? parts.some(Boolean) : parts.every(Boolean);
  };
  const bits = ['0', '1'];
  const recs: Rec[] = ['cart', 'pay'].flatMap(s => bits.flatMap(p => bits.flatMap(x => bits.map(y => ({ 'service.name': s, p, x, y })))));
  const P = f('p', '1'), X = f('x', '1'), Y = f('y', '1');
  const groups: [string, FilterGroup][] = [
    ['VEYA', { join: 'OR', filters: [P, X] }],
    ['VEYA + VE alt grubu', { join: 'OR', filters: [P], groups: [{ join: 'AND', filters: [X, Y] }] }],
    ['VEYA + VEYA alt grubu', { join: 'OR', filters: [], groups: [{ join: 'OR', filters: [X, Y] }, { join: 'AND', filters: [P, Y] }] }],
    ['VE + VEYA alt grubu', { join: 'AND', filters: [P], groups: [{ join: 'OR', filters: [X, Y] }] }],
  ];
  it.each(groups)('%s: yalnız seçili servis, grubun kendi koşulu aynen', (_n, g) => {
    const out = effectiveFilterGroup(q({ scope: 'cart', filterGroup: g }))!;
    for (const r of recs) expect(hit(r, out), JSON.stringify(r)).toBe(r['service.name'] === 'cart' && hit(r, g));
  });

  it('boş kurucu satırı seçeneği genişletmez; boş grupta yalnız servis kalır', () => {
    const blank = f('', '');
    const out = narrowGroup({ join: 'OR', filters: [blank], groups: [{ join: 'AND', filters: [X, blank] }] }, [f('service.name', 'cart')]);
    expect(out.groups).toEqual([{ join: 'AND', filters: [f('service.name', 'cart'), X] }]);
    expect(narrowGroup({ join: 'OR', filters: [blank] }, [f('service.name', 'cart')]).filters).toEqual([f('service.name', 'cart')]);
  });
});
