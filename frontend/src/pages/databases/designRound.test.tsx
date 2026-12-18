// @vitest-environment jsdom
//
// designRound.test.tsx — 2026-12-19 tasarım turu (Databases), 1440 px.
//   D1  "Errors on this database" ve "Problems on this database" başlıkları TR + EN katalogda
//       (İngilizce arayüzde Hata / Adet / Pay / Çağıran / Son görülme / Örnek ve Önem / Durum / Başladı / Süre).
//   D3  System kolonu db tablosunda çipi taşır; /messaging (queue) ve receiver genişlikleri aynı.
//   D4  "Top statements" kapsam cümlesi HelpTip'te; "Who calls this" sayı başlıkları kırpılmaz.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { t, tf } from '@/lib/i18n';
import { defaultPriority, fitColumnWidths, fitFloor, pickFlexColumn } from '@/lib/dataTable';
import { DEP_SYSTEM_COL_W } from '@/components/DependenciesTable';
import { DatabaseErrorsSection } from './DatabaseErrorsSection';
import { DatabaseProblemsSection } from './DatabaseProblemsSection';
import { DatabaseStatementsSection, callerColsFor } from './detailSections';
import type { SlowQueryRow, TimeRange } from '@/lib/types';
import type { DatabaseRef } from './databaseParam';

const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
vi.mock('@/lib/api', () => ({
  api: new Proxy({}, {
    get: (_t, k: string) => (k === 'databaseErrors'
      ? () => Promise.resolve({ groups: [], total: 0 })
      : () => Promise.resolve(null)),
  }),
  isCanceled: () => false,
}));
vi.mock('@/lib/queries', async (orig) => ({
  ...(await orig<typeof import('@/lib/queries')>()),
  useProblems: () => ({ data: { items: [] }, isPending: false, isError: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const RANGE: TimeRange = { preset: '1h' } as TimeRange;
const REF: DatabaseRef = { system: 'postgresql', instance: 'orders-db', dbName: 'orders', source: 'spans' };

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function render(node: ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root!.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/database']}>{node}</MemoryRouter></QueryClientProvider>);
  });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null; m.lang = 'en';
  try { localStorage.clear(); } catch { /* jsdom */ }
});
const heads = (el: HTMLElement) => Array.from(el.querySelectorAll('thead th'))
  .map(th => th.textContent?.replace(/[↕↑↓▲▼⋯]/g, '').trim()).filter(Boolean);

describe('D1 — hata / problem tablosu başlıkları katalogda', () => {
  it('EN: hata tablosu İngilizce başlıklar, Türkçe yok', () => {
    const el = render(<DatabaseErrorsSection refObj={REF} range={RANGE} fromNs={0} toNs={1} />);
    expect(heads(el)).toEqual(['Error', 'Count', 'Share', 'Caller', 'Last seen', 'Sample']);
  });
  it('TR: hata tablosu Türkçe başlıklar', () => {
    m.lang = 'tr';
    const el = render(<DatabaseErrorsSection refObj={REF} range={RANGE} fromNs={0} toNs={1} />);
    expect(heads(el)).toEqual(['Hata', 'Adet', 'Pay', 'Çağıran', 'Son görülme', 'Örnek']);
  });
  it('EN: problem tablosu İngilizce başlıklar (kardeş bölümdeki aynı sızıntı)', () => {
    const el = render(<DatabaseProblemsSection refObj={REF} range={RANGE} />);
    expect(heads(el)).toEqual(['Severity', 'Status', 'Problem', 'Started', 'Duration']);
  });
  it('TR: problem tablosu Türkçe başlıklar', () => {
    m.lang = 'tr';
    const el = render(<DatabaseProblemsSection refObj={REF} range={RANGE} />);
    expect(heads(el)).toEqual(['Önem', 'Durum', 'Problem', 'Başladı', 'Süre']);
  });
});

describe('D3 — System kolonu çipi taşır', () => {
  it('db: "postgresql" çipi (mono 13 px ≈ 78 px + simge + dolgu ≈ 116) + hücre dolgusu 24 px', () => {
    expect(DEP_SYSTEM_COL_W.db.minWidth).toBeGreaterThanOrEqual(130); // çip tarayıcıda ≈ 122 px; 150 Trend kolonunu 1440 px'te gizliyordu
    expect(DEP_SYSTEM_COL_W.db.width).toBeGreaterThanOrEqual(DEP_SYSTEM_COL_W.db.minWidth);
  });
  it('/messaging (queue) ve receiver tablosu değişmedi', () => {
    expect(DEP_SYSTEM_COL_W.queue).toEqual({ width: 150, minWidth: 110 });
    expect(DEP_SYSTEM_COL_W.receiver).toEqual({ width: 250, minWidth: 220 });
  });
});

describe('D4 — Top statements ve Who calls this', () => {
  it('kapsam cümlesi başlık yanında metin değil, HelpTip (içerik aynı)', () => {
    const row = { statement: 'SELECT a', service: 'orders-api', count: 10, p95Ms: 5, p99Ms: 9, totalMs: 90, errorCount: 0,
      stmtHash: 'h1', dbSystem: 'postgresql', dbName: 'orders' } as unknown as SlowQueryRow;
    const el = render(<DatabaseStatementsSection refObj={REF} rows={[row]} pending={false} error={false}
      onRetry={() => {}} hrefOf={() => null} />);
    const text = tf('dbStmt.detailSub', 'en', { db: 'orders', sys: 'postgresql' });
    expect(el.textContent).not.toContain('instance filter not applied');
    expect(el.querySelector(`button[aria-label="${text}"]`)).not.toBeNull();
  });

  it('~555 px kartta (1440 px, iki sütunlu ızgara) sayı başlıkları tabanda, hiçbir kolon gizlenmez', () => {
    for (const lang of ['en', 'tr'] as const) {
      const cols = callerColsFor(lang);
      const flexId = pickFlexColumn(cols, 120);
      const fit = fitColumnWidths(cols.map((c, i) => ({
        id: c.id,
        px: c.flex ? null : c.width ?? 120,
        min: fitFloor({ ...c, flex: c.flex || c.id === flexId }, 120),
        flex: c.id === flexId && !c.flex,
        priority: defaultPriority(c, i === 0, c.id === flexId),
      })), 0, 553, 76)!;
      expect(fit.hidden, lang).toEqual([]);
      const w = (id: string) => fit.widths[id] ?? cols.find(c => c.id === id)!.width!;
      // Başlık = metin + sıralama oku yeri (14 px, görünmezken de yer kaplar) + dolgu (24 px).
      expect(w('errRate'), `${lang} ${t('deps.col.errorRate', lang)}`).toBeGreaterThanOrEqual(76);
      expect(w('impact'), `${lang} ${t('dbDetail.callers.col.share', lang)}`).toBeGreaterThanOrEqual(80);
      expect(w('calls')).toBeGreaterThanOrEqual(68);
      expect(w('p95')).toBeGreaterThanOrEqual(64);
    }
  });
});
