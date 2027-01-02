// k5Leftovers.pin.test.ts — v0.10.929 (K5 artıkları, sayfalar N–Z + alt dizinler).
//
// Operatör kararı K5: sağlıklı/normal hâl NÖTR; yeşil yalnız bir GEÇİŞ
// (resolved/completed, kullanıcının az önce yaptığı eylemin geri bildirimi)
// ve VERİ (grafik serisi) için. Renk başka yerde yalnız sapmada (warn/err)
// ve seçimde/vurguda (accent). Bu bir BAĞLANMA pini (kaynak grep'i):
// temizlenen yüzeylere yeşil geri gelmesin, bilerek bırakılan geçiş/veri
// yeşilleri de sessizce kaybolmasın.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (rel: string) => readFileSync(resolve(__dirname, rel), 'utf8');
// Yorumlar eski tonları tarihçe olarak anıyor; pinler yorumsuz kod üzerinde.
const code = (src: string) => src
  .replace(/\/\*[\s\S]*?\*\//g, '')
  .replace(/^\s*\/\/.*$/gm, '');

const GREEN = /\bb-ok\b|var\(--ok\)|tone="success"|'success'/;

describe('v0.10.929 — normal hâl yeşil değil (tamamen temiz dosyalar)', () => {
  const clean = [
    './Service.tsx', './Slos.tsx', './Rollouts.tsx', './Runbooks.tsx', './Users.tsx',
    './TraceKiosk.tsx', './PublicTrace.tsx', './Shift.tsx', './TraceCompare.tsx', './ServiceMap.tsx',
    './pod/PodTracesTable.tsx', './pod/PodIdentityLine.tsx', './pod/PodContextTables.tsx',
    './trace/KioskSpanPanel.tsx', './databases/detailSections.tsx',
    './adminch/traceHealth.ts', './adminch/replicaConsistency.ts',
  ];
  for (const f of clean) {
    it(`${f}: b-ok / var(--ok) / success tonu yok`, () => {
      expect(code(read(f))).not.toMatch(GREEN);
    });
  }
});

describe('v0.10.929 — trace yüzeyleri /trace başlığıyla aynı (sr-only OK)', () => {
  it('TraceKiosk + PublicTrace: ERROR rozeti ya da sr-only OK', () => {
    for (const src of [read('./TraceKiosk.tsx'), read('./PublicTrace.tsx')]) {
      expect(src).toContain('<span className="badge b-err">ERROR</span>');
      expect(src).toContain('<span className="sr-only">OK</span>');
    }
  });
  it('Pod trace tablosu: sağlıklı satır görsel boş, kelime sr-only', () => {
    const src = read('./pod/PodTracesTable.tsx');
    expect(src).toContain('<span className="badge b-err">error</span>');
    expect(src).toContain('<span className="sr-only">ok</span>');
  });
  it('Kiosk span paneli: SpanDetail/TraceKiosk kuralı — ERROR rozeti ya da sr-only durum', () => {
    const src = code(read('./trace/KioskSpanPanel.tsx'));
    expect(src).toContain('<span className="badge b-err">ERROR</span>');
    expect(src).toContain(`<span className="sr-only">{span.statusCode || uiT('ui.m.unset')}</span>`);
    // Sağlıklı span için görünür (gri) rozet kalmadı.
    expect(src).not.toContain("`badge ${err ? 'b-err' : 'b-gray'}`");
  });
});

describe('v0.10.929 — eşikler aynı, yalnız sağlıklı dal nötr', () => {
  it('endpoint "Where the time goes": db kategori rengi seri paletinden, --warn değil', () => {
    const ep = code(read('./endpoints/detailSections.tsx'));
    expect(ep).toContain("import { seriesPalette } from '@/lib/chartFmt';");
    expect(ep).toContain('const dbTone = seriesPalette()[DB_SERIES_SLOT];');
    expect(ep).toContain("e.kind === 'db' ? dbTone : 'var(--accent2)'");
    expect(ep).toContain('<span className="mono" style={{ color: dbTone }}>{b.name}</span>');
    expect(ep).not.toContain("e.kind === 'db' ? 'var(--warn)'");
  });
  it('endpoint + db hata oranı rozetleri', () => {
    const ep = code(read('./endpoints/detailSections.tsx'));
    expect(ep.match(/<ErrRate pct=\{r\.errorRate\}>/g)?.length).toBe(2);
    expect(code(read('./databases/detailSections.tsx')))
      .toContain('<ErrRate pct={c.errorRate}>');
  });
  // v0.10.2488 (entity tutarlılık dilim 4, Karar A2) — başlık noktası tek
  // HealthDot'tan, yalnız açık Problem'den (hata oranı eşiği kalktı). Nötr
  // halka ve metin alternatifi bileşende (.ov-dot.green + aria-label).
  it('/service başlık noktası: tek HealthDot, açık Problem\'den, sağlıklı nötr halka', () => {
    const src = code(read('./Service.tsx'));
    expect(src).toContain('const headHealth = useMemo(() => bundleFailed.includes(\'problems\') ? undefined : healthFromProblems(problems), [problems, bundleFailed]);');
    // 2026-12-19 audit S8 (D4 a) — ipucu metni healthDotTitle'dan (nokta yine yalnız Problem'den).
    expect(src).toContain('{info && <HealthDot level={headHealth} size={12} title={headDotTitle} />}');
    expect(src).not.toContain('serviceHeadDot');
    expect(src).not.toContain("boxShadow: 'inset 0 0 0 1px var(--border-strong)'");
    const css = readFileSync(resolve(__dirname, '../styles/globals.css'), 'utf8');
    expect(css).toMatch(/\.ov-dot\.green \{ background: transparent; box-shadow: inset 0 0 0 1px var\(--border-strong\); \}/);
  });
  it('Rollouts reconciler son koşu: ok + skipped nötr, partial uyarı, gerisi hata', () => {
    expect(code(read('./Rollouts.tsx'))).toContain(
      "lastRun.status === 'ok' || lastRun.status === 'skipped' ? lastRun.status : <span className={`badge ${lastRun.status === 'partial' ? 'b-warn' : 'b-err'}`}>");
  });
  it('SLO: Healthy / güvenli yanma / normal yanma nötr, ihlal kırmızı', () => {
    const slos = code(read('./Slos.tsx'));
    expect(slos).toContain(`<span className="badge b-gray">{uiT('ui.m.healthy')}</span>`);
    expect(slos).toContain("rate > 2 ? 'b-err' : rate > 1 ? 'b-warn' : 'b-gray'");
    expect(slos).toContain("pct > 50 ? 'var(--text3)' : pct > 20 ? 'var(--warn)' : 'var(--err)'");
    const svc = code(read('./Service.tsx'));
    expect(svc).toContain("noData || healthy ? 'b-gray' : 'b-err'");
    expect(svc).toContain("budget > 0.25 ? 'var(--text3)'");
  });
});

describe('v0.10.929 — açık/kapalı, varlık, OPEN: nötr', () => {
  it('Watchers: ON ve OPEN nötr; kaybolan sapma rengi yok', () => {
    const src = code(read('./Watchers.tsx'));
    expect(src).not.toContain('badge b-ok');
    expect(src).not.toMatch(/badge b-err"[^>]*>OPEN/);
    // v0.10.929 (K5) — OPEN tonu tek durum sözlüğünden (features/anomalies/statusTone).
    expect(src.match(/<TriageStatusBadge s="open" label=\{uiT\('ui\.m\.open2'\)\}/g)?.length).toBe(2);
    expect(src).not.toMatch(/className="badge b-\w+"[^>]*>(OPEN|\{uiT\('ui\.m\.open2'\)\})</);
    expect(src).toContain(`<span style={{ color: 'var(--text)' }}>{uiT('ui.m.enabled2')}</span>`);
    expect(src).toContain(`<span style={{ color: 'var(--text3)' }}>{uiT('ui.m.sent2')}</span>`);
  });
  it('Runbook ENABLED ve adımın agent rozeti nötr', () => {
    expect(code(read('./Runbook.tsx'))).toContain('<span className="badge b-gray">\n            {draft.enabled ?');
    expect(code(read('./RunbookExecution.tsx'))).toContain(`<span className="badge b-gray">{uiT('ui.m.agent')}</span>`);
  });
  it('adminstats batch gönderim "etkin" nötr; KAPALI kırmızı', () => {
    expect(code(read('./adminstats/panels.tsx'))).toContain("state.batching.effective ? 'b-gray' : 'b-err'");
  });
  it('Watcher içe aktarma önizlemesi: tam destek nötr', () => {
    expect(code(read('./alerts/WatcherImportModal.tsx'))).toContain("supported:   'b-gray',");
  });
});

describe('v0.10.929 — iyileşme deltası ve "yeni" (lead kararları)', () => {
  it('Shift: iyileşme --text2, eşit değer ok işaretsiz', () => {
    const src = code(read('./Shift.tsx'));
    expect(src).toContain("worse ? 'var(--err)' : 'var(--text2)'");
    expect(src).toContain("cur > base ? ' ↑' : cur < base ? ' ↓' : ''");
  });
  it('TraceCompare: daha hızlı B nötr', () => {
    const src = code(read('./TraceCompare.tsx'));
    expect(src).toContain("deltaNs > 0 ? 'var(--err)' : deltaNs < 0 ? 'var(--text2)' : 'var(--text3)'");
  });
  it('ServiceMap Δ şeridi: iki "+N" çipi vurgu (b-info = --accent2 ailesi), satır içi renk yok', () => {
    const src = code(read('./ServiceMap.tsx'));
    expect(src.match(/className="badge b-info" style=\{\{ marginRight: 6 \}\}>\+\{tf\('smap\.delta\.(svc|edge)'/g)?.length).toBe(2);
    expect(src).not.toContain("color: 'var(--accent2)' }}>+");
  });
});

// Bilerek KALAN yeşiller: geçiş / eylem geri bildirimi / veri serisi.
describe('v0.10.929 — geçiş ve veri yeşilleri korunur', () => {
  it('yaşam döngüsü completed (runbook yürütme/adım) yeşil kalır', () => {
    expect(read('./Runbook.tsx')).toContain("completed: 'b-ok'");
    expect(read('./RunbookExecution.tsx').match(/completed: 'b-ok'/g)?.length).toBe(2);
  });
  it('Watchers geçmişi: resolve noktası yeşil (geçiş)', () => {
    expect(read('./Watchers.tsx')).toContain("e.kind === 'resolve' ? 'var(--ok)'");
  });
  it('içe aktarma sonrası kutu, 2xx veri çubuğu, L1 önbellek serisi', () => {
    expect(read('./alerts/WatcherImportModal.tsx')).toContain("border: '1px solid var(--ok)'");
    // 2xx: ROZET nötr (sağlıklı hâl), ÇUBUK yeşil (veri serisi).
    expect(read('./endpoints/detailSections.tsx')).toContain("{ label: '2xx', n: st.http2xx, cls: 'b-gray', color: 'var(--ok)' }");
    expect(read('./adminstats/panels.tsx')).toContain("'HIT-L1':     'var(--ok)'");
  });
});
