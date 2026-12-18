// @vitest-environment jsdom
//
// 2026-12-18 (Databases tur 2) — paylaşılan DependenciesTable:
//   madde 1: System çipi ve trend p99 çipi NÖTR (renk yalnız sapan değerde),
//   madde 2: receiver kolon kümesi (System · Instance · Problems),
//   madde 3: şeritsiz kip (?msys / ?q URL'den okunmaya devam eder),
//   madde 6: trend tavanı ve env notu.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { TimeRange, DBTrend, DepTrends } from '@/lib/types';
import { DependenciesTable, type DepRow } from './DependenciesTable';

const m = vi.hoisted(() => ({ trends: { list: [], capped: false } as DepTrends }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/queries/dependencies', () => ({
  useDepTrends: () => ({ isPending: false, data: m.trends }),
  useDepDetail: () => ({ isPending: false, data: null }),
}));
vi.mock('@/features/dependencies/DetailDrawer', () => ({ DetailDrawer: () => null }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const RANGE: TimeRange = { preset: '1h' };
const ORA: DepRow = {
  system: 'oracle', instance: 'orders-db', dbName: 'ORDERS', spanCount: 10, errorCount: 0, errorRate: 0,
  avgDurationMs: 300, p50DurationMs: 250, p95DurationMs: 700, p99DurationMs: 900, callers: ['orders-api'],
};
const PG: DepRow = { ...ORA, system: 'postgresql', instance: 'content-db', dbName: 'content', callers: ['content-api'] };
const RECV: DepRow = { ...ORA, instance: 'orders-db-2', dbName: undefined, source: 'receiver', callers: [], spanCount: 0 };
const SLOW: DBTrend = {
  dbSystem: 'oracle', instance: 'orders-db', dbName: 'ORDERS', cluster: '',
  points: [{ t: 1, rps: 2, errorRate: 0, p99Ms: 900 }, { t: 2, rps: 3, errorRate: 0, p99Ms: 900 }],
  curRps: 3, curErrorRate: 0, curP99Ms: 900, bucketSec: 1800,
};

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function render(node: ReactNode, url = '/databases') {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter initialEntries={[url]}>{node}</MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  m.trends = { list: [], capped: false };
  try { localStorage.clear(); } catch { /* jsdom */ }
});
const heads = (el: HTMLElement) => Array.from(el.querySelectorAll('thead th')).map(th => th.textContent?.replace(/[↕↑↓▲▼⋯]/g, '').trim()).filter(Boolean);

describe('madde 1 — renk yalnız sapan değerde', () => {
  it('System çipi teknoloji renginden bağımsız nötr (Oracle kırmızı değil)', () => {
    const el = render(<DependenciesTable rows={[ORA, PG]} kind="db" range={RANGE} />);
    const chips = el.querySelectorAll('.dep-sys-badge');
    expect(chips).toHaveLength(2);
    for (const c of chips) expect((c as HTMLElement).getAttribute('style')).toBeNull();
    expect(el.innerHTML).not.toContain('#d84839');
  });
  it('trend p99 çipi mutlak eşikle boyanmaz: 900 ms → b-gray', () => {
    m.trends = { list: [SLOW], capped: false };
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} />);
    const chip = el.querySelector('span[title^="p99"]')!;
    expect(chip.className).toContain('b-gray');
    expect(chip.className).not.toMatch(/b-(err|warn)/);
  });
});

describe('madde 2 — receiver kolonları', () => {
  it('receiverColumns: yalnız System · Instance · Problems (RED / trend / çağıran yok)', () => {
    const el = render(<DependenciesTable rows={[RECV]} kind="db" range={RANGE} receiverColumns hideFilterStrip
      storageKey="deps-db-receivers" />);
    expect(heads(el)).toEqual(['System', 'Instance', 'Problems']);
  });
  it('span tablosu RED kolonlarını korur', () => {
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} hideFilterStrip />);
    for (const h of ['Calls', 'Err %', 'Avg', 'P99', 'Trend', 'Top callers']) expect(heads(el)).toContain(h);
  });
});

describe('madde 3 — şeritsiz kip', () => {
  it('hideFilterStrip: System seçicisi / arama / sayaç yok, Kolonlar menüsü kalır', () => {
    const el = render(<DependenciesTable rows={[ORA, PG]} kind="db" range={RANGE} hideFilterStrip />);
    expect(el.querySelector('select')).toBeNull();
    expect(el.querySelector('input:not([type="checkbox"]):not([type="radio"])')).toBeNull();
    expect(el.textContent).not.toContain('2 of 2');
    expect(el.querySelector('.dep-cols-row button[aria-haspopup="menu"]')).not.toBeNull();
  });
  it('şeritsiz kipte ?q URL\'den süzmeye devam eder (eski bağlantılar)', () => {
    const el = render(<DependenciesTable rows={[ORA, PG]} kind="db" range={RANGE} hideFilterStrip />, '/databases?q=content');
    expect(el.textContent).toContain('content-db');
    expect(el.textContent).not.toContain('orders-db');
  });
  it('şeritli kip (/messaging) aynen: seçici + arama + sayaç', () => {
    const el = render(<DependenciesTable rows={[ORA, PG]} kind="db" range={RANGE} />);
    expect(el.querySelector('select')).not.toBeNull();
    expect(el.textContent).toContain('2 of 2');
  });
});

describe('madde 6 — trend tavanı ve env notu', () => {
  it('capped iken trendi olmayan satır "tavan" der, "trend yok" demez', () => {
    m.trends = { list: [], capped: true };
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} />);
    const cell = el.querySelector('[data-trend-missing]')!;
    expect(cell.getAttribute('data-trend-missing')).toBe('capped');
    expect(cell.getAttribute('title')).toContain('row cap');
  });
  it('capped değilken "bu pencerede trend yok"', () => {
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} />);
    expect(el.querySelector('[data-trend-missing]')!.getAttribute('data-trend-missing')).toBe('none');
  });
  it('trendNote Trend başlığına yazılır', () => {
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} trendNote="all environments" />);
    expect(heads(el)).toContain('Trend · all environments');
  });
  it('curBucketSec yoksa ipucu trendin kendi adımını söyler (30 dk)', () => {
    m.trends = { list: [SLOW], capped: false };
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} />);
    expect(el.querySelector('span[title^="p99"]')!.getAttribute('title')).toContain('30 min');
  });
  it('inceleme: seri 30 dk adımlı ama çip son TAM 5 dk kovadan (curBucketSec=300) — ipucu 5 dk der', () => {
    m.trends = { list: [{ ...SLOW, curBucketSec: 300 }], capped: false };
    const el = render(<DependenciesTable rows={[ORA]} kind="db" range={RANGE} />);
    const title = el.querySelector('span[title^="p99"]')!.getAttribute('title')!;
    expect(title).toContain('5 min');
    expect(title).not.toContain('30 min');
  });
});
