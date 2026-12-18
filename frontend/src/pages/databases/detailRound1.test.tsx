// @vitest-environment jsdom
//
// detailRound1 — 2026-12-18 (Databases tur 1).
//   D1: detay ifade kartı instance süzgecinin uygulanmadığını başlıkta söyler.
//   D2: env rozeti "liste daraltıldı, bu sayfa tüm ortamlar" der.
//   D4: ifade satırı gerçek bağlantı (anchor href), satır tıkı / klavye korunur.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { DatabaseIdentityHeader, DatabaseStatementsSection } from './detailSections';
import type { SlowQueryRow, TimeRange } from '@/lib/types';
import type { DatabaseRef } from './databaseParam';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const RANGE: TimeRange = { preset: '1h' } as TimeRange;
const REF: DatabaseRef = { system: 'postgresql', instance: 'pg-1', dbName: 'orders', source: 'spans' };
const ROWS = [
  { statement: 'SELECT * FROM orders WHERE id = ?', service: 'orders-api', count: 10, p95Ms: 12, totalMs: 1500,
    stmtHash: 'abc123', dbSystem: 'postgresql', dbName: 'orders' },
  { statement: 'SELECT 1', service: 'orders-api', count: 1, p95Ms: 1, totalMs: 1, dbSystem: 'postgresql', dbName: 'orders' },
] as unknown as SlowQueryRow[];
const hrefOf = (r: SlowQueryRow) => (r.stmtHash ? `/databases/statement?hash=${r.stmtHash}` : null);

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let path = '';
function Where() { path = useLocation().pathname + useLocation().search; return null; }
function render(node: React.ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => {
    root!.render(
      <MemoryRouter initialEntries={['/database']}>
        <Routes><Route path="*" element={<>{node}<Where /></>} /></Routes>
      </MemoryRouter>,
    );
  });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null; path = '';
});

const section = () => render(
  <DatabaseStatementsSection refObj={REF} rows={ROWS} pending={false} error={false} onRetry={() => {}} hrefOf={hrefOf} />);

describe('DatabaseStatementsSection (D1 + D4)', () => {
  it('başlık instance süzgecinin uygulanmadığını söyler (2026-12-19 D4: HelpTip balonunda)', () => {
    const el = section();
    const tip = Array.from(el.querySelectorAll('button[aria-label]'))
      .find(b => b.getAttribute('aria-label')?.startsWith('orders · all postgresql instances (instance filter not applied)'));
    expect(tip).toBeTruthy();
  });
  it('adresli satırın ifade hücresi gerçek anchor; adressiz satır bağlantısız', () => {
    const el = section();
    const a = Array.from(el.querySelectorAll('tbody a')).find(x => x.textContent?.startsWith('SELECT * FROM orders'))!;
    expect(a.getAttribute('href')).toBe('/databases/statement?hash=abc123');
    const plain = Array.from(el.querySelectorAll('tbody tr')).find(tr => tr.textContent?.includes('SELECT 1'))!;
    expect(plain.querySelector('a')).toBeNull();
    expect(plain.hasAttribute('data-row-action')).toBe(false);
  });
  it('satır tıkı ve klavye Enter aynı adrese gider', () => {
    const el = section();
    const tr = Array.from(el.querySelectorAll('tbody tr')).find(x => x.textContent?.includes('SELECT * FROM orders')) as HTMLElement;
    expect(tr.getAttribute('tabindex')).toBe('0');
    act(() => { (tr.querySelectorAll('td')[1] as HTMLElement).click(); });
    expect(path).toBe('/databases/statement?hash=abc123');
    act(() => { root!.unmount(); });
    host?.remove();
    const el2 = section();
    const tr2 = Array.from(el2.querySelectorAll('tbody tr')).find(x => x.textContent?.includes('SELECT * FROM orders')) as HTMLElement;
    act(() => { tr2.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    expect(path).toBe('/databases/statement?hash=abc123');
  });
  it('süreler lib/format ile', () => {
    const el = section();
    expect(el.textContent).toContain('12 ms');
    expect(el.textContent).toContain('1.5 s');
  });
});

describe('DatabaseIdentityHeader env rozeti (D2)', () => {
  it('env varken rozet sayfanın daraltılmadığını söyler', () => {
    const el = render(<DatabaseIdentityHeader refObj={REF} env="uat" range={RANGE} />);
    const badge = Array.from(el.querySelectorAll('.badge')).find(b => b.textContent?.includes('env=uat'))!;
    expect(badge.textContent).toBe('list env=uat · this page: all environments');
    expect(badge.getAttribute('title')).toContain('shows data from all environments');
  });
  it('env yokken rozet yok', () => {
    const el = render(<DatabaseIdentityHeader refObj={REF} env="" range={RANGE} />);
    expect(el.textContent).not.toContain('env=');
  });
});
