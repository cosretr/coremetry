// filterBarSearch.pin — v0.10.1332 (operatör onaylı mockup "Filtre barı ·
// Search son filtrenin arkasında").
//
// Ne çiviliyor (kaynak): üç liste sayfasının filtre barında
//   · Search SON filtrenin hemen arkasında, md boy (size="sm" yok); Services
//     bu kuralın dışında (aşağıdaki ListPage maddesi), Traces'te v0.10.2202'den
//     beri "Enter ↵" ipucu yok;
//   · Services: liste şablonu FAZ 2'den beri coremetry/ListPage'de (onaylı mockup
//     liste-sablonu.html, K1/K3/K9): Search en sağda tek ana düğme, Reset ikincil,
//     kayıtlı görünüm compact; sıra ve hiza ListPage.layout.test.tsx'te mount ile
//     çivili, burada yalnız yuvaların içeriği (v0.10.1332'nin Services sırası kalktı);
//   · Traces: filtre çubuğu FAZ 3'ten beri coremetry/FilterBar (TracesFilterRow):
//     Ara son süzgeçten sonra, data-pc-pin; görünüm anahtarı actions yuvasında;
//   · Logs: v0.10.1498'de Discover taslağıyla değişti (aşağıdaki blok).
import { describe, it, expect } from 'vitest';
import { readLegacyCss } from '@/styles/legacyCss';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (rel: string) => readFileSync(resolve(__dirname, '..', rel), 'utf8');
const stripComments = (s: string) =>
  s.replace(/\{\/\*[\s\S]*?\*\/\}/g, '').replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');

// İlk `<PageControls` açılışından kapanışına kadar.
function bar(src: string): string {
  const a = src.indexOf('<PageControls');
  expect(a, 'PageControls bulunamadı').toBeGreaterThanOrEqual(0);
  const b = src.indexOf('</PageControls>', a);
  expect(b).toBeGreaterThan(a);
  return src.slice(a, b);
}

// `<Button …>Search</Button>` açılış etiketi (tek primary).
function searchTag(seg: string): string {
  // v0.10.1951 — Traces shadcn dilimi: ui `primary` ≡ shadcn `default` (dolu birincil).
  const m = /<Button\b(?:=>|[^>])*?variant="(?:primary|default)"(?:=>|[^>])*?>(?:Search|\{uiT\('ui\.m\.search\w*'\)\}|\{tl\('tracesP\.f\.search', lang\)\})<\/Button>/.exec(seg);
  expect(m, 'Search primary bulunamadı').not.toBeNull();
  return m![0];
}

function at(seg: string, needle: string): number {
  const i = seg.indexOf(needle);
  expect(i, `"${needle}" bulunamadı`).toBeGreaterThanOrEqual(0);
  return i;
}

describe('liste şablonu FAZ 2 — Services yuvaları (coremetry/ListPage)', () => {
  const src = stripComments(read('pages/services/ServicesFilters.tsx'));
  const page = stripComments(read('pages/Services.tsx'));
  const KEYS = ['search:', 'filters:', 'moreFilters:', 'saved:', 'actions:', 'primaryAction:', 'viewOptions:'];
  // Hook'un döndürdüğü nesnede bir yuvanın değeri (bir sonraki yuva anahtarına kadar).
  const slot = (k: string) => {
    const i = at(src, `    ${k}`);
    const next = KEYS.map(n => src.indexOf(`    ${n}`, i + 1)).filter(j => j > i);
    return src.slice(i, next.length ? Math.min(...next) : undefined);
  };

  it('sayfa şablonu kullanır; bar, kabuk ve sıra sayfada yazılmaz', () => {
    expect(page).toMatch(/<ListPage\b/);
    for (const s of [page, src]) {
      expect(s).not.toMatch(/<PageControls\b|<PageShell\b|<MoreFilters\b|data-pc-pin|pc-push|search-go/);
    }
  });

  it('arama: ServicePicker, Enter → apply', () => {
    expect(slot('search:')).toMatch(/<ServicePicker[\s\S]*placeholder=\{uiT\('ui\.m\.filterServices'\)\}/);
    expect(slot('search:')).toMatch(/onEnter=\{apply\}/);
  });

  it('ön süzgeçler (audit §5.1): sahip ekip → teknoloji → Errors only', () => {
    const f = slot('filters:');
    const order = ["uiT('ui.m.allOwnerTeams')", "tn('services.f.tech')", "uiT('ui.m.errorsOnly')"].map(n => at(f, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    expect(f).not.toMatch(/allSreTeams|minSpans|services\.f\.compare/);
  });

  it('Diğer filtreler: Min spans → Min P99 → SRE → cluster → namespace; iki sayı kutusunda Enter → apply', () => {
    const m = slot('moreFilters:');
    const order = ["placeholder={uiT('ui.m.minSpans')}", "placeholder={uiT('ui.m.minP99Ms')}", "uiT('ui.m.allSreTeams')", "uiT('ui.m.allClusters')", "uiT('ui.m.allNamespaces')"].map(n => at(m, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    expect((m.match(/onKeyDown=\{e => \{ if \(e\.key === 'Enter'\) apply\(\); \}\}/g) ?? []).length).toBe(2);
    expect(m).toMatch(/activeCount: \[uf\.minSpans, uf\.minP99, uf\.sreTeam, uf\.cluster, uf\.namespace\]/);
  });

  it('alan boyu tek (32 px): her NativeSelect size="sm", sayı kutuları FIELD_SM', () => {
    const all = (src.match(/<NativeSelect\b/g) ?? []).length;
    expect(all).toBe(4);
    expect((src.match(/<NativeSelect size="sm"/g) ?? []).length).toBe(all);
    expect((slot('moreFilters:').match(/<Input className=\{cn\(FIELD_SM, FIELD_SURFACE\)\}/g) ?? []).length).toBe(2);
  });

  it('kayıtlı görünüm compact (K9), Reset ikincil, Search tek ana düğme md ve ipucusuz (K1)', () => {
    expect(slot('saved:')).toMatch(/<SavedViewsBar page="services" variant="compact" \/>/);
    expect(slot('actions:')).toMatch(/<Button variant="secondary" onClick=\{reset\}>\{uiT\('ui\.m\.reset'\)\}<\/Button>/);
    const pri = slot('primaryAction:');
    expect(searchTag(pri)).not.toMatch(/size="sm"/);
    expect(src).not.toContain('<EnterHint');
    expect(src.match(/variant="primary"/g)?.length).toBe(1);
  });

  it('önceki-pencere kıyası görünüm yuvasında (K3)', () => {
    expect(slot('viewOptions:')).toContain("tn('services.f.compare')");
  });
});

describe('v0.10.1332 — Traces (filtre çubuğu FAZ 3)', () => {
  const src = stripComments(read('pages/Traces.tsx'));
  // FAZ 3 — süzgeç satırı pages/traces/TracesFilterRow. Liste şablonu FAZ 4 — çubuk
  // coremetry/ListPage yuvalarında (LogsQueryBar emsali): search = Servis yuvası,
  // filters = Operasyon → Süre → Yalnız hata → Yalnız kök → çipler / + Süzgeç,
  // saved = Saved ▾, actions = Reset · CSV, primaryAction = uygulanmadı / Ara.
  const row = stripComments(read('pages/traces/TracesFilterRow.tsx'));
  const a0 = row.indexOf('<ListPage');
  const seg = row.slice(a0, row.indexOf('</ListPage>', a0));

  // v0.10.1423 — trace-lookup kutusu kalktı (operatör: "Search'ten zaten
  // aranabiliyor"); operasyon kutusu artık Operasyon yuvasının araması.
  it('trace-lookup yok; Traces.tsx PageControls / eski seçiciler / FilterQueryBox taşımıyor', () => {
    expect(src).not.toMatch(/trace-lookup/);
    expect(src).not.toMatch(/aria-label="Trace ID'yi temizle"/);
    expect(src).not.toMatch(/<PageControls|<ServicePicker|<OperationPicker|<FilterQueryBox/);
    expect(src).toMatch(/<TracesFilterRow\b/);
  });

  it('çubuk sırası: Servis → Operasyon → Süre → Yalnız hata → Yalnız kök → çipler / + Süzgeç → uygulanmadı / Ara (pinli)', () => {
    expect(a0, 'ListPage bulunamadı').toBeGreaterThanOrEqual(0);
    expect(row).not.toMatch(/<FilterBar\b/);
    const order = [
      'header={p.header}', 'search={kd(', "label={tl('tracesP.slot.service', lang)}",
      'filters={kd(', "label={tl('tracesP.slot.op', lang)}", "label={tl('tracesP.slot.duration', lang)}",
      "label={tl('tracesP.f.errorsOnly', lang)}", "label={tl('tracesP.f.rootOnly', lang)}",
      'data-tour="traces-active-chips"', "{tl('fb.add', lang)}",
      'saved={kd(p.saved)}', 'actions={kd(p.actions)}', 'primaryAction={kd(<FilterApply data-pc-pin',
      'belowControls={kd(', 'data-tour="traces-quick-chips"', 'resultInfo={p.resultInfo}', 'viewOptions={kd(p.viewOptions)}',
    ].map(n => at(seg, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    expect(src).not.toMatch(/<EnterHint/);
  });

  it('görünüm anahtarı, Aggregated alanları ve Sütunlar viewOptions yuvasında; satır içi marginLeft boşluğu yok', () => {
    expect(src).not.toContain("<span style={{ marginLeft: 'auto' }} />");
    const a1 = at(src, 'viewOptions={<>');
    const vo = src.slice(a1, src.indexOf('</>}>', a1));
    const order = ["aria-label={tl('trc.viewAria', lang)}", "{view === 'aggregate' && (", '<TracesColumnPicker'].map(n => at(vo, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    expect(vo).not.toContain('pageActions');
  });

  // v0.10.1524 (operatör: "'Saved: (none yet…) + Save current view' satırı
  // kalksın") — ayrı şerit (variant 'bar') yok; tek compact "Saved ▾". Liste
  // şablonu FAZ 4 — Saved ▾ `saved`, Reset + CSV `actions` yuvasında: üç
  // görünümde de filtre satırının sağ kümesi (grafik başlığında değil).
  it('kayıtlı görünümler: tek compact mount, Reset/CSV ile aynı sağ küme, ayrı satır yok', () => {
    const mounts = src.match(/<SavedViewsBar\b[^>]*\/>/g) ?? [];
    expect(mounts).toEqual(['<SavedViewsBar page="traces" variant="compact" size="sm" />']);
    expect(src).not.toMatch(/<SavedViewsBar[^>]*\bright=/);
    expect(at(src, 'const savedNode = <SavedViewsBar')).toBeLessThan(at(src, 'const pageActions = ('));
    const acts = src.slice(at(src, 'const pageActions = ('), at(src, '⬇ CSV'));
    const order = [">{tl('tracesP.reset', lang)}</Button>", '/api/traces/export.csv?'].map(n => at(acts, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    expect(src).toContain('saved={savedNode} actions={pageActions}');
    expect((src.match(/\{pageActions\}/g) ?? []).length).toBe(1);
  });
});

// v0.10.1498 — /logs barı operatör onaylı Kibana-Discover taslağıyla
// (2026-10-24, "Taslağı onaylıyorum") v0.10.1332 mockup'ının YERİNE geçti
// (docs/DECISIONS.md). Çubukta yalnız sorgu: Service · Cluster · KQL ·
// Search/↻ (tek birincil, md, Enter ipucu, telefonda pinli); sağ küme
// PageControls `actions` yuvasında: + Filter ▾ · Live tail · menüler.
// v0.10.1821 (Log Search Faz 1 dilim 1.5) — aynı sıra ve sözleşme, shadcn
// dilimi: çubuk coremetry/FilterBar (PageControls bileşimi), sorgu kutusu
// coremetry/logs/LogQueryInput, birincil = shadcn Button varsayılan varyantı
// (md), Enter ipucu `.kbd`.
// Liste şablonu FAZ 4 — çubuk coremetry/ListPage yuvalarında (audit §5.1 Logs satırı):
// arama = KQL, süzgeç = Service → Cluster → + Filter ▾, saved = Saved ▾, eylem =
// Live tail → menüler, ana düğme = Search/↻/İptal (tek birincil, en sağ, K1).
// 2026-12-31 — saved ve eylemler 2. satırda, süzgeç çiplerinin sağında.
describe('v0.10.1498 / v0.10.1821 / FAZ 4 — Logs sorgu çubuğu (ListPage yuvaları)', () => {
  const src = stripComments(read('pages/logs/LogsQueryBar.tsx'));
  const slot = (name: string, next: string) => src.slice(at(src, `${name}={(`), at(src, `${next}=`));
  const search = slot('search', 'filters');
  const filters = slot('filters', 'primaryAction');
  const primary = src.slice(at(src, 'primaryAction={('), at(src, '<LogQueryErrorLine'));
  const actions = src.slice(at(src, 'data-lp-slot="actions"'));

  it('arama yuvası yalnız KQL; süzgeç sırası Service → Cluster → + Filter', () => {
    expect(src).toContain('<ListPage');
    expect(search).toContain('<LogQueryInput');
    expect(search).not.toContain('<ServicePicker');
    const order = ['<ServicePicker', "'logs.qb.allClusters'", '{p.addFilter}'].map(n => at(filters, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    for (const n of ['Filter logs by trace ID', 'With trace', '>Reset<', '<ShareButton', 'Live tail', 'SavedViewsBar']) {
      expect(filters, n).not.toContain(n);
    }
  });

  it('ana düğme: aynı yerde ve genişlikte İptal / ↻ / Search, hepsi birincil (varyant/boy yazılmaz)', () => {
    // 2026-12-31 (Discover düzeni) — Enter etiketi klavye ipuçlarına, "uygulanmadı" süzgeç satırına.
    expect(primary).toMatch(/p\.longSearch && !p\.dirty \? \(\s*<Button className="w-30" onClick=\{p\.onCancel\}/);
    expect(primary).toMatch(/: refreshMode \? \(\s*<Button className="w-30" aria-label=\{tl\('logs\.qb\.refresh', lang\)\}/);
    expect(primary).toMatch(/: \(\s*<Button className="w-30" onClick=\{p\.onApply\}/);
    expect((primary.match(/<Button\b/g) ?? []).length).toBe(3);
    expect(primary).not.toMatch(/<Button[^>]*\b(variant|size)=/);
  });

  it('sağ küme: Saved ▾ (saved) → Live tail → menüler', () => {
    const order = ['{p.saved}', "'logs.qb.live'", '{p.menus}'].map(n => at(actions, n));
    expect(order).toEqual([...order].sort((x, y) => x - y));
    const page = stripComments(read('pages/Logs.tsx'));
    expect(page).toContain('saved={<SavedViewsBar page="logs" variant="compact" />}');
    // 2026-12-31 — tek maddelik ⋯ menüsü kalktı, Sıfırla açık düğme.
    const menus = page.slice(at(page, 'menus={('));
    const m = ['<LogsNLToggle', '<LogsShareMenu', 'onClick={reset}'].map(n => at(menus, n));
    expect(m).toEqual([...m].sort((x, y) => x - y));
    expect(page).toContain('addFilter={(\n            <LogsAddFilterMenu');
  });

  it('sağa itme tek yerde: barda satır-içi marginLeft: auto yok', () => {
    expect(src).not.toMatch(/marginLeft:\s*'auto'/);
  });
});

describe('v0.10.1332 — CSS', () => {
  const css = readLegacyCss();
  const block = css.slice(css.indexOf('v0.10.1332 BEGIN'), css.indexOf('v0.10.1332 END'));

  it('işaretli tek blok, .kbd token\'larla (10px mono, 1px kenar, 2px alt kenar)', () => {
    expect(block.length).toBeGreaterThan(0);
    const kbd = /\.kbd \{([^}]*)\}/.exec(block)?.[1] ?? '';
    expect(kbd).toMatch(/font-family: var\(--font-mono\)/);
    expect(kbd).toMatch(/font-size: var\(--fs-2xs\)/);
    expect(kbd).toMatch(/border: 1px solid var\(--border-strong\)/);
    expect(kbd).toMatch(/border-bottom-width: 2px/);
    expect(kbd).not.toMatch(/#[0-9a-f]{3,8}\b/i);
  });

  it('.pc-right sağa itiyor; telefonda panelde sıfırlanıyor', () => {
    expect(block).toMatch(/\.pc-right \{[^}]*margin-left: auto/);
    expect(block).toMatch(/\.pc-push \{ margin-left: auto; \}/);
    expect(block).toMatch(/@media \(max-width: 640px\) \{[\s\S]*\.pc-panel \.pc-right,\s*\.pc-panel \.pc-push \{ margin-left: 0; \}/);
  });
});
