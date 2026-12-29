import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// v0.10.1347 — operatör (prod /trace ekran görüntüsü): "Üstteki ms cinsinden
// süre ve tarih sağa dayalı olabilir." Özet şeridinde kimlik/durum (servis
// rozeti · trace id + kopyala · ERROR · hatalı span sayısı) SOLDA kalır;
// ölçüler (⏱ süre · span/servis sayısı · başlangıç) margin-left:auto
// kümesinde (.trace-summary__measures) SAĞA dayalı. ≤640px'te küme sol
// kümenin altına, sola dayalı iner. Kiosk ve public trace başlığı aynı kümeyi
// kullanır. Pin: ölçüler kümenin İÇİNDE, kimlik öğeleri kümeden ÖNCE.
const read = (p: string) => readFileSync(resolve(__dirname, p), 'utf8');
const trace = read('Trace.tsx');
const kiosk = read('TraceKiosk.tsx');
const pub = read('PublicTrace.tsx');
const css = read('../styles/globals.css');

const OPEN = '<span className="trace-summary__measures">';

/** Ölçü kümesinin [başlangıç, bitiş) aralığı — iç içe <span> sayılarak. */
function clusterRange(src: string): [number, number] {
  const start = src.indexOf(OPEN);
  expect(start, 'ölçü kümesi yok').toBeGreaterThan(-1);
  expect(src.indexOf(OPEN, start + 1), 'tek küme olmalı').toBe(-1);
  const re = /<span\b|<\/span>/g;
  re.lastIndex = start;
  let depth = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(src)) !== null) {
    if (m[0] === '</span>') {
      depth--;
      if (depth === 0) return [start, m.index];
    } else if (!src.slice(m.index, src.indexOf('>', m.index) + 1).endsWith('/>')) {
      depth++;
    }
  }
  throw new Error('ölçü kümesi kapanmıyor');
}

function expectInside(src: string, needle: string, [a, b]: [number, number]) {
  const i = src.indexOf(needle, a);
  expect(i, `${needle} kümede değil`).toBeGreaterThan(a);
  expect(i, `${needle} kümede değil`).toBeLessThan(b);
}

function expectBefore(src: string, needle: string, [a]: [number, number]) {
  const i = src.indexOf(needle);
  expect(i, `${needle} yok`).toBeGreaterThan(-1);
  expect(i, `${needle} ölçü kümesinden önce (solda) olmalı`).toBeLessThan(a);
}

describe('trace başlığı: ölçüler sağa dayalı kümede (v0.10.1347)', () => {
  // 2026-12-30 (onaylı mockup legacy-grafik-trace): tek başlık kartı. Satır 1 geri bağlantısı +
  // saran başlık, sağda ölçüler; satır 2 servis, TAM trace id + kopyala, durum; kimlik satırı;
  // sırası sabit eylem satırı. v0.10.1514-1528 yerleşimi (üstte gri satır, sağa dayalı dış
  // linkler, altta bağlı trace şeridi) geçmiştir.
  const sec = trace.slice(trace.indexOf('<section className="trace-summary trace-hdr"'));
  const card = sec.slice(0, sec.indexOf('</section>'));
  const inOrder = (needles: string[]) => {
    const at = needles.map(n => card.indexOf(n));
    at.forEach((x, k) => expect(x, needles[k]).toBeGreaterThan(-1));
    for (let k = 1; k < at.length; k++) expect(at[k], needles[k]).toBeGreaterThan(at[k - 1]);
  };

  it('/trace — geri bağlantısı → başlık → ölçüler → servis → tam id + kopyala → durum → kimlik satırı → eylemler', () => {
    inOrder(['className="trace-hdr__row1"', 'traceBackHref(location.state)', '<h2 className="trace-hdr__title"', '<TraceMeasures totalNs={totalNs}',
      'data-testid="trace-hdr-traceid"', '<SvcBadge name={root.serviceName} />', "tr('trace.hdr.traceId')",
      '<code className="trace-hdr__id" title={id}>{id}</code>', "<CopyButton value={id} title={tr('traceD.copyId')} />",
      '<span className="badge b-err">ERROR</span>', '<span className="sr-only">OK</span>', "'traceD.errSpan'",
      '<IdentityRow>', '<OracleOperationChip ', '<TraceEntryCodes ', '<LinkedTraceChips ', 'data-testid="trace-hdr-actions"']);
    for (const n of ['criticalPath.rootWallNs', 'criticalPath?.spanCount', 'spanCount={hdrTotals.spanCount}', 'svcCount={hdrSvc.n}', 'svcCapped={hdrSvc.capped}', 'startNs={root?.startTime}']) {
      expect(card).toContain(n);
    }
    expect(trace.split('<TraceMeasures').length - 1).toBe(1);
    expect(trace).not.toMatch(/<CopyButton value=\{id\.slice/);
  });

  it('/trace — trace id span beklemeden çizilir; başlığın üstünde ya da altında ayrı satır yok', () => {
    const before = trace.slice(trace.lastIndexOf('return (', trace.indexOf('<section className="trace-summary trace-hdr"')), trace.indexOf('<section className="trace-summary trace-hdr"'));
    expect(before).not.toMatch(/spans &&|traceActions/);
    const row2 = card.slice(card.indexOf('data-testid="trace-hdr-traceid"'), card.indexOf('<CopyButton value={id}'));
    expect(row2).not.toMatch(/spans/);
    for (const old of ['trace-hdr__actions', 'trace-extlinks', '<LinkedTracesSection', 'trace-tabrow', 'trace-hdr__idrow']) expect(trace).not.toContain(old);
  });

  it('/trace eylem satırı — sıra sabit: CoSRE → soru → operasyon kartı → dış linkler → Karşılaştır / Paylaş', () => {
    inOrder(['data-testid="trace-hdr-actions"', "<AIExplainButton subject={{ kind: 'trace', id }} emphasis=\"strong\"", '<TraceExplainNudge />',
      'data-testid="trace-opcard-chip"', 'data-testid="trace-opcard-svc"', 'data-testid="trace-opcard-gateway"',
      '<ExternalLinkButtons spans={spans} traceId={id} selectedSpanId={selectedId} />', '{traceActions}']);
    expect(trace.split('<ExternalLinkButtons ').length - 1).toBe(1);
    // Soru satıra sığmazsa düğmelerin altına iner; sabit konumlu değildir.
    expect(css).toMatch(/\.cm-ai-nudge\.is-below \{[^}]*order: 1/);
    expect(css.slice(css.indexOf('.cm-ai-nudge {'), css.indexOf('}', css.indexOf('.cm-ai-nudge {')))).not.toContain('fixed');
  });

  it('/trace ölçü bileşeni — SÜRE · KRİTİK YOL · SPAN · BAŞLANGIÇ bu sırayla, i18n etiketli', () => {
    const src = read('../components/traces/TraceMeasures.tsx');
    const keys = ['trace.hdr.duration', 'trace.hdr.critical', 'trace.hdr.spans', 'trace.hdr.start'].map(k => src.indexOf(`tr('${k}')`));
    for (const i of keys) expect(i).toBeGreaterThan(-1);
    for (let k = 1; k < keys.length; k++) expect(keys[k]).toBeGreaterThan(keys[k - 1]);
    expect(src).toContain('<dl lang={lang} className="trace-measures"');
    expect(src).not.toMatch(/useQuery|api\./); // ek istek yok
  });

  it('CSS — trace başlığı bloğu: ≤1280px ölçüler alta, ≤640px çipler sarar, yana kayma yok', () => {
    const b = css.indexOf('v0.10.1514 BEGIN — trace başlığı');
    expect(b, 'işaretli blok yok').toBeGreaterThan(-1);
    const block = css.slice(b, css.indexOf('v0.10.1514 END', b));
    const m1280 = /@media \(max-width: 1280px\) \{([\s\S]*?)\n\}/.exec(block);
    expect(m1280![1]).toMatch(/\.trace-hdr__row1 \{[^}]*flex-direction: column/);
    expect(m1280![1]).toMatch(/\.trace-measures \{[^}]*justify-content: flex-start/);
    // Başlık kırpılmaz, sarar; id tam; kimlik satırı tek satır (fazlası "+N").
    expect(block).toMatch(/\.trace-hdr__title \{[^}]*font-size: var\(--fs-md\)[^}]*overflow-wrap: anywhere/);
    expect(block).not.toMatch(/\.trace-hdr__title \{[^}]*ellipsis/);
    expect(block).toMatch(/\.trace-hdr__id \{[^}]*overflow-wrap: anywhere/);
    expect(block).toMatch(/\.trace-hdr__ids > \.trace-summary__ops \{[^}]*overflow: hidden/);
    expect(block).toMatch(/\.trace-hdr__actrow \{[^}]*display: flex[^}]*flex-wrap: wrap/);
    expect(block).toMatch(/\.idchip \{[^}]*max-width: 100%/);
    expect(block).toMatch(/\.idchip__val \{[^}]*text-overflow: ellipsis/);
    expect(block).toMatch(/\.trace-measures dd \{[^}]*font-size: var\(--fs-md\)/);
    expect(block).toMatch(/\.trace-measures dt \{[^}]*font-size: var\(--fs-3xs\)/);
    // Yalnız token: blokta hex/rgb renk yok.
    expect(block).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(/);
  });

  it('kiosk — aynı küme; id ve kaynak rozetleri solda', () => {
    const r = clusterRange(kiosk);
    for (const n of ['<SvcBadge name={root.serviceName} />', '<span className="badge b-err">ERROR</span>',
      'error span{errSpans', '<code className="trace-kiosk__id">', "bundle.source === 'tempo'", 'bundle.spanCapped']) {
      expectBefore(kiosk, n, r);
    }
    for (const n of ['className="trace-summary__dur"', 'spans · {svcCount}', '{tsLong(root.startTime)}']) {
      expectInside(kiosk, n, r);
    }
  });

  it('public trace — aynı küme; id ve durum solda', () => {
    const r = clusterRange(pub);
    for (const n of ['{data.traceId}', '<span className="badge b-err">ERROR</span>']) expectBefore(pub, n, r);
    for (const n of ['className="trace-summary__dur"', '{data.spans.length} spans', '{tsLong(root.startTime)}']) {
      expectInside(pub, n, r);
    }
  });

  it('CSS — küme margin-left:auto; ≤640px\'te sol kümenin altına, sola dayalı', () => {
    const i = css.indexOf('.trace-summary__measures {');
    expect(i).toBeGreaterThan(-1);
    const rule = css.slice(i, css.indexOf('}', i));
    expect(rule).toContain('margin-left: auto');
    const b = css.indexOf('v0.10.1347 BEGIN');
    const block = css.slice(b, css.indexOf('v0.10.1347 END', b));
    const mq = /@media \(max-width: 640px\) \{\s*\.trace-summary__measures \{([^}]*)\}/.exec(block);
    expect(mq, '640px katmanı yok').toBeTruthy();
    expect(mq![1]).toContain('margin-left: 0');
    expect(mq![1]).toContain('flex-basis: 100%');
    expect(block).toContain('.trace-summary__ops:empty { display: none; }');
  });
});
