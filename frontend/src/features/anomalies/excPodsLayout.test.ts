// excPodsLayout.test.ts — v0.10.173 → v0.10.734.
// 173 (operatör): «Pods · nodes» en alta (12 pod'luk tablo sayfayı itiyordu),
// tablo taşmasız (fixed + colgroup; ellipsis + title).
// 734 (operatör onaylı mockup a42a0b31, 2026-09-16): panel SAĞ KOLONA, Sample
// traces'in ÜSTÜNE (stack trace adası); 173'ün kaygısı ilk 8 pod + "tümü (N) ▸"
// ile korunur; oluşum çubuğu; uzun stack katlı; first/last seen çipleri kalktı.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { t } from '@/lib/i18n'; // v0.10.2287 — TR katalog değeri

const read = (rel: string) => readFileSync(resolve(__dirname, rel), 'utf8');

describe('exception detayı Pods · nodes (v0.10.173 → v0.10.734)', () => {
  it('panel sağ kolonda: Stack trace kartından SONRA, Sample traces kartından ÖNCE, aynı ızgarada', () => {
    const src = read('./ProblemDetail.tsx');
    const pods = src.indexOf('<ExceptionPodsPanel');
    const samples = src.indexOf("<h3>{tl('probD.samples', lang)}</h3>") // v0.10.2486 — başlık katalogda;
    const stack = src.indexOf("<h3>{tl('probD.stack', lang)}</h3>");
    const grid = src.indexOf('<div className="pd-cols pd-cols-11">');
    expect(grid).toBeGreaterThan(-1);
    expect(pods).toBeGreaterThan(stack);
    expect(pods).toBeLessThan(samples);
    expect(pods).toBeGreaterThan(grid);
    // Tek mount (altta ikinci kopya yok).
    expect(src.indexOf('<ExceptionPodsPanel', pods + 1)).toBe(-1);
  });
  it('ilk 8 pod + tümü; oluşum çubuğu; kısa alt yazı (ayrıntı title\'da)', () => {
    const src = read('./ExceptionPodsPanel.tsx');
    expect(src).toContain('const PODS_SHOW = 8;');
    expect(src).toContain('rows.slice(0, PODS_SHOW)');
    // v0.10.2287 — metin katalogda; kaynak anahtarı okur, TR değeri katalogda aynen.
    expect(src).toContain("tf('pods.all', lang, { n: rows.length })");
    expect(t('pods.all', 'tr')).toBe('tümü ({n}) ▸');
    expect(src).toContain('<div className="exc-share">');
    expect(src).toContain('<span className="ov-sub" title={scanNote}>');
    expect(src).not.toContain('scanned occurrences with pod context');
    const css = read('../../styles/globals.css');
    expect(css).toMatch(/\.exc-share \{ position: relative;/);
  });
  it('tablo sabit yerleşimli, colgroup\'lu; pod/node/tarih hücreleri ellipsis sınıfı + title taşır; namespace/cluster ayrı kolon değil', () => {
    const src = read('./ExceptionPodsPanel.tsx');
    expect(src).toContain('<table className="exc-pods-t">');
    expect(src).toContain('<colgroup>');
    expect((src.match(/className="mono exc-pods-cell" title=/g) ?? []).length).toBe(2);
    // v0.10.2484 — tarih hücresi <Time>: göreli metin, tam damga <time title> içinde.
    expect(src).toContain('<td className="mono exc-pods-cell"><Time ns=');
    expect(src).not.toContain('<th>namespace</th>');
    expect(src).toContain('exc-pods-sub');
    const css = read('../../styles/globals.css');
    expect(css).toMatch(/\.exc-pods-t \{ table-layout: fixed;/);
    expect(css).toMatch(/\.exc-pods-t th, \.exc-pods-t td \{[^}]*text-overflow: ellipsis/);
    // beş sütun (Traces düğmesi kalır — operatör); tarih ve düğme sabit px, pod kalanı alır → taşma yok
    const w = Object.fromEntries([...css.matchAll(/\.exc-pods-c-([a-z]+) \{ width: ([^;]+); \}/g)].map(m => [m[1], m[2]]));
    expect(w).toEqual({ pod: 'auto', node: '22%', n: '21%', t: '100px', a: '80px' });
    expect(src).toContain('<td className="exc-pods-act"><Link to={tracesHref} className="sec" title={t(\'pods.traces.title\', lang)}>{uiT(\'ui.m.traces2\')}</Link></td>');
    expect(t('pods.traces.title', 'tr')).toBe("Bu pod'un hatalı trace'leri");
  });
  it('uzun stack katlı: eşik 20, ilk 12; Copy tamamını kopyalar; first/last seen çipleri yok', () => {
    const src = read('./ProblemDetail.tsx');
    expect(src).toContain('const STACK_FOLD_AT = 20;');
    expect(src).toContain('const STACK_FOLD_SHOW = 12;');
    expect(src).toContain('const shownStackLines = stackFolded ? stackLines.slice(0, STACK_FOLD_SHOW) : stackLines;'); // 735: StackTrace'e join ile gider
    expect(src).toContain('onClick={copyStack} disabled={!stack}');
    expect(src).toContain('<div className="ex-fold">');
    expect(src).not.toContain('<span className="k">first seen</span>');
    expect(src).not.toContain('<span className="k">last seen</span>');
    const css = read('../../styles/globals.css');
    expect(css).toMatch(/\.ex-fold \{ display: flex;/);
  });
});

// v0.10.734 (operatör: "başladığı bitti net gözükebilir, sağdan soldan margin")
describe('Occurrences over time — kenar payı', () => {
  it('x ekseni iki yanda payla mıhlı (%5, en az 2 bucket); TimeChart xRange alır', () => {
    const src = read('./ProblemDetail.tsx');
    expect(src).toContain('const OCC_EDGE_PAD = 0.05;');
    expect(src).toContain('Math.max((to - from) * OCC_EDGE_PAD, (occTimes[1] - occTimes[0]) * 2)');
    expect(src).toContain('xRange={occXRange}');
  });
  it('zaman ekseni: 140 px + her tik tarih+saat (fmtOccTick)', () => {
    const src = read('./ProblemDetail.tsx');
    expect(src).toContain('height={140} regions={probRegions}');
    expect(src).toContain('fmtX={fmtOccTick}');
  });
  it('fmtOccTick saf: gün.ay saat:dakika', async () => {
    const { fmtOccTick } = await import('./occTick');
    const t = new Date(2026, 8, 13, 11, 35, 0).getTime() / 1000; // yerel saat
    expect(fmtOccTick(t)).toBe('13.09 11:35');
  });
});

// v0.10.735 — uygulama/kütüphane frame süsü + DevOps linki (SpanDetail makinesi).
describe('stack frame süsü (v0.10.735)', () => {
  it('StackTrace bileşeni, kanonik metin, fetch-on-open, katlı altküme aynı indeks', () => {
    const src = read('./ProblemDetail.tsx');
    expect(src).toContain("stack.replace(/\\r\\n/g, '\\n').trimEnd()");
    // v0.10.1048 — gösterilen örneğin sürümü de gider (stackSource.test.ts).
    expect(src).toContain('useStackFrameLinks({ service: group.service, stack: stackNorm, version: stackVersion, enabled: !!stackNorm })');
    expect(src).toContain("<StackTrace stack={shownStackLines.join('\\n')}");
    expect(src).toContain('headClass="ex-head-line"');
    expect(src).not.toContain("color: i === 0 ? 'var(--err)'");
    const css = read('../../styles/globals.css');
    expect(css).toContain('.ex-head-line { color: var(--err); }');
  });
});

// v0.10.737 (operatör: "biraz kayma var" — hücre kesilmesi, başlık-değer
// hizası, sağ kolon üst hizası).
describe('Pods · nodes hiza (v0.10.737)', () => {
  it('pod/node linkleri düz metin (pil değil) → ellipsis + başlıkla hizalı; Traces kompakt pil', () => {
    const css = read('../../styles/globals.css');
    expect(css).toContain('.exc-pods-t a.sec { display: inline; padding: 0; border: 0; background: none;');
    expect(css).toMatch(/\.exc-pods-t td\.exc-pods-act a\.sec \{ display: inline-flex; padding: 2px 8px;/);
  });
  it('sağ kolon flex sütun (gap 14); pods kartı dış boşluk taşımaz', () => {
    const detail = read('./ProblemDetail.tsx');
    expect(detail).toContain("<div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 14 }}>");
    const pods = read('./ExceptionPodsPanel.tsx');
    expect(pods).not.toContain('<div className="card" style={{ marginBottom: 16 }}>');
  });
});
