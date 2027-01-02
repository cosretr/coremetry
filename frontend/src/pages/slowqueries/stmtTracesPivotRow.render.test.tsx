// @vitest-environment jsdom
//
// stmtTracesPivotRow.render.test.tsx — v0.10.1093. Operatör (prod, statement
// detayı): "Bu sayfada traces alanı yok, ilgili statement'ın trace'lerine
// gidemiyorum." Pinlenen: satır iki link çizer (tüm / hatalı), ikisi de
// /traces'e ifade KİMLİĞİYLE (db_stmt_hash) ve sayfanın penceresiyle gider;
// çağıranlar yalnız başlıkta (servis süzgeci yok); üç exemplar linki yerinde;
// sayfa satırı başlığın altında, detail beklemeden monte eder.
import { describe, it, expect, afterEach } from 'vitest';
import { readLegacyCss } from '@/styles/legacyCss';
import { act } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { ReactNode } from 'react';
import type { DBStmtDetail } from '@/lib/types';
import { StmtTracesPivotRow, StmtExemplarsSection, StmtSummarySection, StmtCallersSection } from './stmtDetailSections';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLElement | null = null;
function render(node: ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter>{node}</MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => root?.unmount());
  host?.remove();
  root = null; host = null;
});

const HASH = '12345678901234567890';
const q = (href: string | null) => new URLSearchParams((href ?? '').split('?')[1] ?? '');

describe('StmtTracesPivotRow', () => {
  it('iki link: tüm + hatalı; kimlik süzgeci, pencere, servis yok', () => {
    const el = render(
      <StmtTracesPivotRow hash={HASH} system="postgresql" range={{ preset: '6h' }}
        callers={[{ service: 'checkout-api', calls: 10, errors: 0, avgMs: 1, p95Ms: 2, totalMs: 10 },
          { service: 'billing-worker', calls: 4, errors: 1, avgMs: 1, p95Ms: 2, totalMs: 4 }]} />,
    );
    const links = [...el.querySelectorAll('[data-testid="stmt-traces-row"] a')] as HTMLAnchorElement[];
    expect(links.map(a => a.textContent)).toEqual(['Failed traces →', 'Traces →']); // 2026-12-31 — Trace'ler en sağda
    for (const a of links) {
      const href = a.getAttribute('href')!;
      expect(href.startsWith('/traces?')).toBe(true);
      const p = q(href);
      expect(JSON.parse(p.get('filters')!)).toEqual([
        { k: 'db_stmt_hash', op: '=', v: [HASH] },
        { k: 'db.system', op: '=', v: ['postgresql'] },
      ]);
      expect(p.get('range')).toBe('6h');
      expect(p.get('rootOnly')).toBe('false');
      expect(p.get('service')).toBeNull();
      // Çağıranlar başlıkta, süzgeçte değil.
      expect(a.title).toContain('checkout-api, billing-worker');
      expect(a.title).toContain(`db_stmt_hash = ${HASH}`);
    }
    expect(q(links[1].getAttribute('href')).get('hasError')).toBeNull();
    expect(q(links[0].getAttribute('href')).get('hasError')).toBe('true');
  });

  it('çağıran yokken de çizilir (detail yüklenirken)', () => {
    const el = render(<StmtTracesPivotRow hash={HASH} range={{ preset: '1h' }} />);
    const a = el.querySelector('[data-testid="stmt-traces-row"] a') as HTMLAnchorElement;
    expect(JSON.parse(q(a.getAttribute('href')).get('filters')!)).toEqual([{ k: 'db_stmt_hash', op: '=', v: [HASH] }]);
    expect(a.title).not.toContain('Callers');
  });

  it('üç exemplar linki yerinde (satır onların yerine geçmez)', () => {
    const detail: DBStmtDetail = {
      stmtHash: HASH, fromNs: 1, toNs: 2, summary: null, trend: null, callers: [],
      exemplars: { slowTraceId: 'a'.repeat(32), errorTraceId: 'b'.repeat(32) },
    };
    const el = render(<StmtExemplarsSection detail={detail} range={{ preset: '1h' }} />);
    const texts = [...el.querySelectorAll('a')].map(a => a.textContent);
    expect(texts).toEqual(['slowest →', 'worst error →', 'N+1 traces →']);
  });

  // v0.10.1530 — Operator-reported (prod): "Trace'ler ve hatalı trace'ler
  // yazıları gözükmüyor. Sağ üst köşede Alarm oluştur'da buton olarak gözükse
  // daha iyi olur." Pivotlar düğme (a.sec) ve başlık satırında, Alarm'ın yanında.
  it('v0.10.1530 — pivotlar a.sec düğmesi; satır sağa yaslı', () => {
    const el = render(<StmtTracesPivotRow hash={HASH} range={{ preset: '1h' }} />);
    const row = el.querySelector('[data-testid="stmt-traces-row"]')!;
    expect(row.classList.contains('stmt-pivots')).toBe(true);
    for (const a of row.querySelectorAll('a')) expect(a.classList.contains('sec')).toBe(true);
    const css = readLegacyCss();
    expect(css).toMatch(/\.stmt-pivots \{[^}]*margin-left: auto/);
  });

  it('v0.10.1530 — StatementDetail: pivotlar başlık satırında, Alarm oluştur\'dan SONRA', () => {
    const src = readFileSync(resolve(__dirname, '../StatementDetail.tsx'), 'utf8');
    const title = src.indexOf("t('stmtD.title', lang)");
    const row = src.indexOf('<StmtTracesPivotRow');
    const alarm = src.indexOf("t('stmtD.alarm', lang)");
    expect(title).toBeGreaterThan(0);
    // 2026-12-31 — kardeş detay sayfalarıyla aynı sıra: alarm önce, Trace'ler en sağda.
    expect(alarm).toBeGreaterThan(title);
    expect(row).toBeGreaterThan(alarm);
    // Sağa yaslamayı grup yapar.
    expect(src.slice(title, alarm)).toContain('className="stmt-pivots"');
    // Kıyas kutusu etkilediği üç bölümün üstünde.
    const cmp = src.indexOf("t('stmtD.vsPrior', lang)");
    expect(cmp).toBeGreaterThan(row);
    expect(cmp).toBeLessThan(src.indexOf('<StmtSummarySection'));
  });

  it('StatementDetail satırı başlıkta, kimlikle ve sayfa penceresiyle monte eder', () => {
    const src = readFileSync(resolve(__dirname, '../StatementDetail.tsx'), 'utf8');
    expect(src).toMatch(/<StmtTracesPivotRow hash=\{refObj\.hash\}[\s\S]*?range=\{range\}/);
    // detail'in DIŞINDA (yüklenirken de görünür) ve StmtText'ten önce.
    const row = src.indexOf('<StmtTracesPivotRow');
    expect(row).toBeGreaterThan(0);
    expect(row).toBeLessThan(src.indexOf('<StmtText'));
    expect(src.indexOf('<StmtExemplarsSection')).toBeGreaterThan(row);
  });
});

// 2027-01-02 — alt sayfa taraması (veritabanı maddeleri 5, 7, 8).
describe('sorgu ayrıntısı: karolar, renk ve birim', () => {
  const detail = {
    stmtHash: HASH, fromNs: 1, toNs: 2, trend: null, exemplars: null,
    summary: { calls: 200, errors: 3, avgMs: 12, p50Ms: 8, p95Ms: 40, p99Ms: 1500, maxMs: 2000, totalMs: 2400 },
    callers: [{ service: 'checkout-api', calls: 200, errors: 3, avgMs: 0.42, p95Ms: 1500, totalMs: 84 }],
  } as unknown as DBStmtDetail;

  it('P50, P99 ve hata oranı karoda; yüzdelikler yan yana', () => {
    const text = render(<StmtSummarySection detail={detail} compare={false} />).textContent!;
    const at = ['P50', 'P95', 'P99'].map(k => text.indexOf(k));
    expect(at.every(i => i >= 0)).toBe(true);
    expect([...at].sort((a, b) => a - b)).toEqual(at);
    expect(text).toMatch(/1[.,]5\d* ?s/);
    expect(text).toMatch(/1[.,]5\d* ?%|%1[.,]5/);
  });
  it.each([[0, false], [3, true], [undefined, true]])('hata %s → kırmızı %s', (errors, red) => {
    const el = render(<StmtTracesPivotRow hash={HASH} range={{ preset: '1h' }} errors={errors} />);
    const a = el.querySelector('[data-testid="stmt-traces-row"] a')!;
    expect(a.textContent).toBe('Failed traces →');
    expect(a.classList.contains('stmt-pivots__err')).toBe(red);
  });
  it('N+1 bağlantısı uyarı renginde değil', () => {
    const el = render(<StmtExemplarsSection detail={{ ...detail, exemplars: { slowTraceId: 'a'.repeat(32), errorTraceId: '' } } as DBStmtDetail} range={{ preset: '1h' }} />);
    const a = [...el.querySelectorAll('a')].find(x => x.textContent!.includes('N+1'))!;
    expect(a.getAttribute('style')).not.toContain('--warn');
  });
  it('çağıran tablosu süreyi birimiyle yazar, Çağrı başlığı neyi saydığını söyler', () => {
    const el = render(<StmtCallersSection detail={detail} compare={false} range={{ preset: '1h' }} />);
    const row = el.querySelector('tbody tr')!.textContent!;
    expect(row).toMatch(/µs|ms/);
    expect(row).toMatch(/1[.,]5\d* ?s/);
    expect([...el.querySelectorAll('thead [title]')].some(h => h.getAttribute('title')!.length > 20)).toBe(true);
  });
});
