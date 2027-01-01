// @vitest-environment jsdom
//
// detailRound2 — 2026-12-18 (Databases tur 2), /database detayı.
//   madde 1: kimlik başlığındaki sistem rozeti nötr (b-gray, eskiden b-info).
//   madde 4: ifade kartı merceği (Toplam süre / Hata / P99) — kolon + satır kümesi.
//   madde 5: P99'dan yavaş / hatalı çağrılara ve çağıranın çağrılarına trace bağlantısı.
//   madde 7: TR kipte karo / kart başlıkları Türkçe, EN kipte İngilizce.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import {
  DatabaseIdentityHeader, DatabaseStatementsSection, DatabaseSignalStrip, DatabaseCallersSection,
  dbDetailStmtCols, dbStmtLensRows,
} from './detailSections';
import type { DBCallerBreakdown, DBDetail, SlowQueryRow, TimeRange } from '@/lib/types';
import { fitFloor } from '@/lib/dataTable';
import type { DatabaseRef } from './databaseParam';

const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const RANGE: TimeRange = { preset: '1h' } as TimeRange;
const REF: DatabaseRef = { system: 'oracle', instance: 'orders-db', dbName: 'ORDERS', source: 'spans' };
const row = (statement: string, errorCount: number, p99Ms: number, totalMs: number) => ({
  statement, service: 'orders-api', count: 10, p95Ms: 5, p99Ms, totalMs, errorCount,
  stmtHash: statement.length.toString(), dbSystem: 'oracle', dbName: 'ORDERS',
}) as unknown as SlowQueryRow;
const ROWS = [row('SELECT a', 0, 40, 900), row('UPDATE b', 3, 90, 100)];
const DETAIL = {
  spanCount: 1000, errorCount: 4, errorRate: 0.4, avgDurationMs: 10, p50DurationMs: 8,
  p95DurationMs: 30, p99DurationMs: 120.7, callers: [],
} as unknown as DBDetail;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function render(node: ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter initialEntries={['/database']}>{node}</MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null; m.lang = 'en';
  try { localStorage.clear(); } catch { /* jsdom */ }
});
const heads = (el: HTMLElement) => Array.from(el.querySelectorAll('thead th'))
  .map(th => th.textContent?.replace(/[↕↑↓▲▼⋯]/g, '').trim()).filter(Boolean);
const qp = (href: string) => new URLSearchParams(href.slice(href.indexOf('?') + 1));

describe('madde 1 — kimlik başlığı', () => {
  it('sistem rozeti nötr (b-gray), mavi değil', () => {
    const el = render(<DatabaseIdentityHeader refObj={REF} env="" range={RANGE} />);
    const badge = Array.from(el.querySelectorAll('.badge')).find(b => b.textContent === 'oracle')!;
    expect(badge.className).toContain('b-gray');
    expect(badge.className).not.toContain('b-info');
  });
});

describe('hata oranı karosu — liste ile aynı renk kuralı', () => {
  it.each([[0.845, ''], [1, 'var(--warn)'], [5, 'var(--err)']])('%s → "%s"', (errorRate, color) => {
    const el = render(<DatabaseSignalStrip d={{ ...DETAIL, errorRate } as DBDetail} />);
    const tile = Array.from(el.querySelectorAll('.stat-box')).find(b => /rate/i.test(b.textContent ?? ''))!;
    const html = tile.innerHTML;
    if (color) expect(html).toContain(color); else expect(html).not.toMatch(/var\(--(warn|err)\)/);
  });
});

describe('madde 4 — ifade merceği', () => {
  const section = (lens: 'total' | 'errors' | 'p99', onLensChange?: (l: string) => void) => render(
    <DatabaseStatementsSection refObj={REF} rows={ROWS} pending={false} error={false} onRetry={() => {}}
      hrefOf={() => null} lens={lens} onLensChange={onLensChange} />);
  it('toplam merceği: kolonlar bugünkü gibi (P95 + Toplam), Hata / P99 yok', () => {
    expect(heads(section('total'))).toEqual(['Statement', 'Calls', 'P95', 'Total']);
  });
  it('hata merceği: Hata kolonu, hatasız ifade listeye girmez', () => {
    const el = section('errors');
    expect(heads(el)).toEqual(['Statement', 'Calls', 'Errors', 'P95', 'Total']);
    expect(el.textContent).toContain('UPDATE b');
    expect(el.textContent).not.toContain('SELECT a');
  });
  it('P99 merceği: P99 kolonu, P95 kalır', () => {
    expect(heads(section('p99'))).toEqual(['Statement', 'Calls', 'P95', 'P99', 'Total']);
  });
  it('mercek düğmeleri seçimi bildirir', () => {
    const picks: string[] = [];
    const el = section('total', l => picks.push(l));
    const btn = Array.from(el.querySelectorAll('button')).find(b => b.textContent === 'Errors')!;
    act(() => { btn.click(); });
    expect(picks).toEqual(['errors']);
  });
  it('dbStmtLensRows saf: yalnız hata merceği süzer', () => {
    expect(dbStmtLensRows(ROWS, 'errors')!.map(r => r.statement)).toEqual(['UPDATE b']);
    expect(dbStmtLensRows(ROWS, 'p99')).toBe(ROWS);
    expect(dbStmtLensRows(undefined, 'errors')).toBeUndefined();
  });
  it('sayfa merceği aynı ön-toplam ucundan sunucu sırasıyla okur (yeni ham okuma yok)', () => {
    const src = readFileSync(resolve(__dirname, '../DatabaseDetail.tsx'), 'utf8');
    expect(src).toContain('api.dbStatements({');
    expect(src).toContain("sort: stmtLens === 'total' ? undefined : DB_STMT_LENS_SERVER_SORT[stmtLens]");
    expect(src).toContain("enabled: !!refObj && stmtLens !== 'total'");
  });
});

describe('madde 5 — doğrudan trace bağlantıları', () => {
  it('P99 karosu: minMs = floor(p99), süre sırası, bu DB süzgeci', () => {
    const el = render(<DatabaseSignalStrip d={DETAIL} refObj={REF} range={RANGE} />);
    const a = el.querySelector<HTMLAnchorElement>('[data-testid="db-slow-traces"]')!;
    const p = qp(a.getAttribute('href')!);
    expect(a.getAttribute('href')!.startsWith('/traces?')).toBe(true);
    expect(p.get('minMs')).toBe('120');
    expect(p.get('sort')).toBe('duration');
    expect(p.get('rootOnly')).toBe('false');
    expect(p.get('filterGroup') ?? p.get('filters')).toContain('oracle');
  });
  it('hata karosu: hasError=true', () => {
    const el = render(<DatabaseSignalStrip d={DETAIL} refObj={REF} range={RANGE} />);
    const a = el.querySelector('[data-testid="db-err-traces"]')!;
    expect(qp(a.getAttribute('href')!).get('hasError')).toBe('true');
  });
  it('çağrı / P99 / hata yokken bağlantı yok (boş listeye inmez)', () => {
    const el = render(<DatabaseSignalStrip d={{ ...DETAIL, spanCount: 0, errorCount: 0, p99DurationMs: 0 }} refObj={REF} range={RANGE} />);
    expect(el.querySelector('[data-testid="db-slow-traces"]')).toBeNull();
    expect(el.querySelector('[data-testid="db-err-traces"]')).toBeNull();
  });
  it('çağıran satırı: service = çağıran, DB süzgeci', () => {
    const callers = [{ service: 'orders-api', pod: 'orders-api-1', spanCount: 10, errorCount: 0, errorRate: 0,
      avgDurationMs: 2, p95DurationMs: 3 }] as unknown as DBCallerBreakdown[];
    const el = render(<DatabaseCallersSection callers={callers} range={RANGE} refObj={REF} />);
    const a = el.querySelector('[data-testid="caller-traces"]')!;
    const p = qp(a.getAttribute('href')!);
    expect(p.get('service')).toBe('orders-api');
    expect(p.get('filterGroup') ?? p.get('filters')).toContain('ORDERS');
  });
});

describe('madde 7 — TR / EN', () => {
  it('TR kipte karo ve kart başlıkları Türkçe', () => {
    m.lang = 'tr';
    const el = render(<><DatabaseSignalStrip d={DETAIL} refObj={REF} range={RANGE} />
      <DatabaseCallersSection callers={[]} range={RANGE} /></>);
    for (const s of ['Çağrı', 'Hata oranı', 'Toplam süre', 'Kim çağırıyor', 'P99’dan yavaş']) expect(el.textContent).toContain(s);
    expect(el.textContent).not.toContain('Who calls this');
  });
  it('EN kipte İngilizce', () => {
    const el = render(<DatabaseCallersSection callers={[]} range={RANGE} />);
    expect(el.textContent).toContain('Who calls this');
  });
});

// 2027-01-02 — alt sayfa taraması (veritabanı maddeleri 1, 4, 6).
describe('mercek değişimi sırayı da değiştirir', () => {
  const firstCells = (el: HTMLElement) => Array.from(el.querySelectorAll('tbody tr')).map(tr => tr.querySelector('td')!.textContent);
  it('Toplam → P99: liste P99 sırasına geçer', () => {
    const at = (lens: 'total' | 'p99') => (
      <MemoryRouter initialEntries={['/database']}>
        <DatabaseStatementsSection refObj={REF} rows={ROWS} pending={false} error={false} onRetry={() => {}} hrefOf={() => null} lens={lens} />
      </MemoryRouter>);
    const el = render(null);
    act(() => { root!.render(at('total')); });
    expect(firstCells(el)).toEqual(['SELECT a', 'UPDATE b']);
    act(() => { root!.render(at('p99')); });
    expect(firstCells(el)).toEqual(['UPDATE b', 'SELECT a']);
  });
});

describe('çağrısı ve veritabanı adı olmayan veritabanı', () => {
  it('0 çağrıda oran ve süre "—", 0 değil', () => {
    const el = render(<DatabaseSignalStrip d={{ ...DETAIL, spanCount: 0, errorCount: 0, errorRate: 0, avgDurationMs: 0, p50DurationMs: 0, p95DurationMs: 0, p99DurationMs: 0 } as DBDetail} />);
    const dashes = Array.from(el.querySelectorAll('.stat-box')).filter(b => b.textContent?.includes('—'));
    expect(dashes).toHaveLength(5);
  });
  it('ad yokken başlık bütün motoru söyler, Veritabanı sütunu gelir; ad varken ikisi de yok', () => {
    const at = (dbName: string) => render(<DatabaseStatementsSection refObj={{ ...REF, dbName }} rows={ROWS} pending={false} error={false} onRetry={() => {}} hrefOf={() => null} />);
    m.lang = 'tr';
    const all = at('');
    expect(all.textContent).toContain('tüm oracle');
    expect(heads(all)).toContain('Veritabanı');
    expect(all.querySelector('tbody')!.textContent).toContain('ORDERS');
    act(() => { root?.unmount(); }); host?.remove();
    const one = at('ORDERS');
    expect(one.textContent).not.toContain('tüm oracle');
    expect(heads(one)).not.toContain('Veritabanı');
  });
});

it('"Tüm sorgular": düğme ve karttaki bağlantı aynı adrese, aynı aralıkla gider', () => {
  const el = render(null);
  act(() => { root!.render(
    <MemoryRouter key="win" initialEntries={['/database?range=6h&env=prod']}>
      <DatabaseIdentityHeader refObj={REF} env="prod" range={RANGE} />
      <DatabaseStatementsSection refObj={REF} rows={ROWS} pending={false} error={false} onRetry={() => {}} hrefOf={() => null} />
    </MemoryRouter>); });
  const hrefs = Array.from(el.querySelectorAll('a')).map(a => a.getAttribute('href')!).filter(h => h.startsWith('/databases/slow-queries'));
  expect(hrefs).toHaveLength(2);
  expect(new Set(hrefs).size).toBe(1);
  expect(Object.fromEntries(qp(hrefs[0]))).toEqual({ dbsys: 'oracle', dbname: 'ORDERS', range: '6h', env: 'prod' });
});

it('Veritabanı sütunu gelince hiçbir sütun katlanmaz: tabanlar 1280 kartına (464 px) sığar', () => {
  for (const lens of ['total', 'errors', 'p99'] as const) {
    const cols = dbDetailStmtCols('tr', lens, true);
    expect(cols.map(c => c.id)).toContain('dbName');
    expect(cols.reduce((n, c) => n + fitFloor(c, 120), 0)).toBeLessThanOrEqual(464);
  }
  expect(dbDetailStmtCols('tr', 'total', false).every(c => c.minWidth === undefined)).toBe(true);
});
