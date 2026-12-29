import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { buildTypedFitInputs, fitTypedColumnWidths, visibleColumns, type TypedFitInput } from './dataTable';
import { FALLBACK_METRICS, setTextMeasurer } from './columnType';
import { serviceColumns } from './servicesTable';

// Liste şablonu FAZ 3 — tür tabanlı sığdırma. Yedek metrikler (Inter 12 px,
// comfortable dolgu 12) deterministik; tarayıcıda canvas ölçer.
beforeEach(() => setTextMeasurer(null));
afterEach(() => setTextMeasurer(undefined));

const M = { ...FALLBACK_METRICS, family: 'Inter', monoFamily: 'Mono' };
const HIDDEN_AFFORD = 76;
// Sidebar açık /services kapları (FAZ 1 ölçümü: 1280/1440/1920/2560 → tablo genişliği).
const WIDTHS: [number, number][] = [[1280, 1018], [1440, 1178], [1920, 1658], [2560, 2298]];

// Varsayılan gizli kolon sığdırmaya girmez (DataTable fitCols dışlar). 2026-12-29'dan
// beri /services'te yok: Team ve Last seen açık gelir.
function servicesFit(showDelta: boolean, px: number, dragged: Record<string, number> = {}) {
  const vis = visibleColumns(serviceColumns(showDelta), false).filter(c => !c.defaultHidden);
  const inputs = buildTypedFitInputs(vis, dragged, new Set(), M, 120);
  return { inputs, fit: fitTypedColumnWidths(inputs, 0, px, HIDDEN_AFFORD)! };
}
const drawn = (fit: ReturnType<typeof fitTypedColumnWidths>, inputs: TypedFitInput[], px: number) => {
  const shown = inputs.filter(c => !fit!.hidden.includes(c.id));
  const fixed = shown.reduce((s, c) => s + (c.id === fit!.auto ? 0 : fit!.widths[c.id]), 0);
  return Object.fromEntries(shown.map(c => [c.id, c.id === fit!.auto ? px - fixed : fit!.widths[c.id]]));
};

// Pin güncellemesi (2026-12-18): P50 (HEAD 2cfe5b465, bu pini güncellememişti)
// + onaylı mockup'ın Problem ve Son deploy sütunları varsayılan görünüme girdi,
// Last seen çıktı (2026-12-29: Team ile birlikte geri geldi, dar ekranda ilk düşenler). Sonuç: 1280'de (kap 1018) tabanlar sığmıyor → öncelik-3
// sütunlardan Son deploy ve Apdex "+N sütun"a düşer (mockup'ın açık kararı:
// "dar ekranda ilk düşecek sütunlar: Takım, Apdex, Son deploy"). 1440 ve
// üstünde gizlenen yok; artan genişlik yine yalnız ada gider.
describe('Services — dört genişlik', () => {
  it('tabanlar beklenen', () => {
    const { inputs } = servicesFit(true, 1018);
    const f = Object.fromEntries(inputs.map(c => [c.id, c.floor]));
    expect(f).toEqual({ name: 269, problems: 85, spanCount: 81, errorRate: 176, avg: 95, p50: 95, p99: 95, p99Delta: 74, apdex: 68, lastDeploy: 146, team: expect.any(Number), lastSeen: expect.any(Number) });
    expect(inputs.find(c => c.id === 'name')!.pref).toBe(345); // prefPx; taban (269) yükselmez, sütun düşürmez
  });

  for (const [vw, px] of WIDTHS.slice(1)) {
    it(`${vw} (kap ${px}), Δ kapalı: 1440'ta yalnız Team + Last seen düşer, ad otomatik`, () => {
      const { inputs, fit } = servicesFit(false, px);
      expect(fit.hidden).toEqual(vw === 1440 ? ['lastSeen', 'team'] : []);
      expect(fit.auto).toBe('name');
      const d = drawn(fit, inputs, px);
      expect(Object.values(d).reduce((s, w) => s + w, 0)).toBe(px);
      for (const c of inputs) if (c.id in d) expect(d[c.id]).toBeGreaterThanOrEqual(c.floor);
    });
    it(`${vw} (kap ${px}), Δ açık: 1440'ta Team, Last seen ve Last deploy düşer`, () => {
      const { inputs, fit } = servicesFit(true, px);
      expect(fit.hidden).toEqual(vw === 1440 ? ['lastSeen', 'team', 'lastDeploy'] : []);
      const d = drawn(fit, inputs, px);
      for (const c of inputs) if (c.id in d) expect(d[c.id]).toBeGreaterThanOrEqual(c.floor);
    });
  }

  it('1920: sayılar pref\'te, artan ada', () => {
    const { inputs, fit } = servicesFit(false, 1658);
    for (const c of inputs) if (c.id !== 'name') expect(fit.widths[c.id]).toBe(c.pref);
  });
  // Operatör 2026-12-29: "çok boşluk kalıyor" — ad 460'ta durur, kalan eşit dağılır.
  it('2560: ad 460 px\'te durur, artan diğer sütunlara eşit dağılır', () => {
    const { inputs, fit } = servicesFit(false, 2298);
    const d = drawn(fit, inputs, 2298);
    expect(Object.values(d).reduce((s, w) => s + w, 0)).toBe(2298);
    expect(d.name).toBeGreaterThanOrEqual(460);
    expect(d.name).toBeLessThan(460 + inputs.length); // yalnız yuvarlama artığı
    const shares = new Set(inputs.filter(c => c.id !== 'name').map(c => d[c.id] - c.pref));
    expect(shares.size).toBe(1);
    expect([...shares][0]).toBeGreaterThan(0);
  });

  // İnceleme bulgusu (2026-12-18): Δ açıkken P99 Δ gizlenmez (operatör onu
  // açıkça istedi; serviceColumns(true) önceliğini 2 yapar) — yerine P50 düşer.
  // Son deploy + Apdex'in 1280'de düşmesi onaylı mockup'ın açık kararı.
  it('1280 (kap 1018): önce Son deploy, sonra Apdex gizlenir; Δ açıkken P99 Δ kalır, P50 düşer', () => {
    expect(servicesFit(false, 1018).fit.hidden).toEqual(['lastSeen', 'team', 'lastDeploy', 'apdex']);
    const on = servicesFit(true, 1018).fit.hidden;
    expect(on).not.toContain('p99Delta');
    expect(on).toEqual(['lastSeen', 'team', 'lastDeploy', 'apdex', 'p50']);
  });

  it('~840 px: Son deploy, Apdex, P50, Avg gizlenir', () => {
    expect(servicesFit(false, 840).fit.hidden).toEqual(['lastSeen', 'team', 'lastDeploy', 'apdex', 'p50', 'avg']);
  });
});

describe('sıra: boşluk → metin tabana → sürüklenen küçülür → gizle → kaydır', () => {
  const base = (over: Partial<Record<string, Partial<TypedFitInput>>> = {}): TypedFitInput[] => [
    { id: 'name', pref: 400, floor: 200, text: true, pinned: true, priority: 1, forceShow: false, identity: true },
    { id: 'a', pref: 116, floor: 100, text: false, pinned: false, priority: 2, forceShow: false, identity: false },
    { id: 'b', pref: 116, floor: 100, text: false, pinned: false, priority: 3, forceShow: false, identity: false },
    { id: 'msg', pref: 300, floor: 250, text: true, pinned: false, priority: 1, forceShow: false, identity: false },
  ].map(c => ({ ...c, ...(over[c.id] ?? {}) }));

  it('sığıyor: herkes pref, serbest metin auto', () => {
    expect(fitTypedColumnWidths(base(), 0, 932)).toEqual({ widths: { name: 400, a: 116, b: 116 }, hidden: [], auto: 'msg' });
  });
  it('1 — önce metin dışı boşluk', () => {
    expect(fitTypedColumnWidths(base(), 0, 900)!.widths).toEqual({ name: 400, a: 100, b: 100 });
  });
  it('2 — sonra metin tabana, sürüklenen aynen', () => {
    const r = fitTypedColumnWidths(base(), 0, 850)!;
    expect(r.widths).toEqual({ name: 400, a: 100, b: 100 });
    expect(r.auto).toBe('msg'); // 850 − 600 = 250 = taban
  });
  it('2b — sonra sürüklenen küçülür', () => {
    expect(fitTypedColumnWidths(base(), 0, 800)!.widths).toEqual({ name: 350, a: 100, b: 100 });
  });
  it('3 — tabanlar sığmıyorsa öncelik 3 en sağdan gizlenir', () => {
    const r = fitTypedColumnWidths(base(), 0, 600)!;
    expect(r.hidden).toEqual(['b']);
    expect(r.widths.name).toBe(250);
  });
  it('kimlik açık priority > 1 olsa da, forceShow da gizlenmez', () => {
    const r = fitTypedColumnWidths(base({ name: { priority: 9 }, b: { forceShow: true } }), 0, 600)!;
    expect(r.hidden).toEqual(['a']);
  });
  it('4 — gizlenecek aday kalmazsa hepsi tabanda, Σ > bütçe (kaydırma)', () => {
    const r = fitTypedColumnWidths(base(), 0, 400)!;
    expect(r.hidden).toEqual(['b', 'a']);
    expect(r).toEqual({ widths: { name: 200, msg: 250 }, hidden: ['b', 'a'], auto: null });
  });
  it('gizlemeden sonra boşalan alan metne döner', () => {
    const cols: TypedFitInput[] = [
      { id: 'name', pref: 300, floor: 200, text: true, pinned: false, priority: 1, forceShow: false, identity: true },
      { id: 'x', pref: 416, floor: 400, text: false, pinned: false, priority: 3, forceShow: false, identity: false },
    ];
    expect(fitTypedColumnWidths(cols, 0, 550, HIDDEN_AFFORD)).toEqual({ widths: {}, hidden: ['x'], auto: 'name' });
  });
  it('ölçüm yoksa null (fail-open)', () => {
    expect(fitTypedColumnWidths(base(), 0, 0)).toBeNull();
  });
});

describe('açık minWidth önceliği', () => {
  it('türlü kolonda minWidth tabanı ezer', () => {
    const vis = [{ id: 'n', label: 'N', type: 'number' as const, minWidth: 140 }];
    expect(buildTypedFitInputs(vis, {}, new Set(), M, 120)[0].floor).toBe(140);
  });
});
