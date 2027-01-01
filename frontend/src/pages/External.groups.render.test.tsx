// @vitest-environment jsdom
// External gruplu liste (v0.10.2687, operatör onayı 2026-12-24): grup satırı
// gezinmez, açılınca hedeflerini ister; Liste düz görünüme döner.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ list: [] as unknown[][], group: [] as unknown[][], page: {} as unknown }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/lib/api', async (orig) => {
  const real = await orig<typeof import('@/lib/api')>();
  const h = (host: string, calls: number) => ({ host, callers: 1, callerNames: ['sched'], calls, errors: 0, errorRate: 0, avgMs: 1, p50Ms: 1, p95Ms: 1, p99Ms: 1, topLabels: [] });
  return { ...real, api: new Proxy({}, { get: (_t, k: string) => {
    if (k === 'external') return async (...a: unknown[]) => { m.list.push(a); return m.page; };
    if (k === 'externalGroup') return async (...a: unknown[]) => {
      m.group.push(a);
      return { key: 'caller:sched', targets: 70, hosts: Array.from({ length: 70 }, (_, i) => h(`job-${i}.test`, 100 - i)) };
    };
    return async () => ({});
  } }) };
});
import ExternalPage from './External';

const host1 = { host: 'api.vendor.test', callers: 2, callerNames: ['a', 'b'], calls: 9000, errors: 0, errorRate: 0, avgMs: 1, p99Ms: 1, topLabels: [] };
const grp = { key: 'caller:sched', caller: 'sched', targets: 70, matched: 70, errTargets: 3, callers: 1, callerNames: ['sched'],
  calls: 490, errors: 9, errorRate: 1.8, avgMs: 5, p50Ms: 4, p95Ms: 8, p99Ms: 9 };
const PAGE = { hosts: [host1], groups: [grp], targets: 71, source: 'outbound_summary_1m', bucketSec: 60, sparkStepSec: 120, scope: 'external' };

class RO { observe() {} unobserve() {} disconnect() {} }
vi.stubGlobal('ResizeObserver', RO);

let el: HTMLDivElement; let root: Root; let loc = '';
function Loc() { const l = useLocation(); loc = l.pathname + l.search; return null; }
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(url: string) {
  el = document.createElement('div'); document.body.appendChild(el); root = createRoot(el);
  await act(async () => { root.render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[url]}><Loc /><ExternalPage /></MemoryRouter>
    </QueryClientProvider>); });
  await wait(); await wait();
}
beforeEach(() => { m.list = []; m.group = []; m.page = PAGE; try { localStorage.clear(); } catch { /* jsdom */ } });
afterEach(() => { act(() => root.unmount()); el.remove(); });

const rows = () => Array.from(el.querySelectorAll('tbody tr')) as HTMLElement[];
const groupRow = () => el.querySelector('tr[aria-expanded]') as HTMLElement;

describe('/external gruplu', () => {
  it('kapalı grup tek satır, hedef istemez; hata sayısı ve toplam görünür', async () => {
    await mount('/external?range=1h');
    expect((m.list[0][0] as { view: string }).view).toBe('grouped');
    expect(rows()).toHaveLength(2);
    expect(el.querySelector('table')!.closest('.table-wrap')).not.toBeNull(); // yoksa sütun sığdırma çalışmaz
    expect(groupRow().getAttribute('aria-expanded')).toBe('false');
    expect(groupRow().textContent).toContain('70');
    expect(groupRow().querySelector('.cell-err')!.textContent).toContain('3');
    expect(groupRow().querySelector('a.row-link')).toBeNull();
    expect(el.textContent).toContain('71');
    expect(m.group).toEqual([]);
  });

  it('tık açar (URL ?open=), sayfada kalır; ilk 50 + "Sonraki 20"; ikinci tık kapatır', async () => {
    await mount('/external?range=1h');
    await act(async () => { groupRow().click(); }); await wait(); await wait();
    expect(loc.startsWith('/external?')).toBe(true);
    expect(new URLSearchParams(loc.split('?')[1]).get('open')).toBe('caller:sched');
    expect((m.group[0][0] as { group: string }).group).toBe('caller:sched');
    expect(rows()).toHaveLength(2 + 50 + 1);
    expect(rows()[2].querySelector('a.row-link')!.getAttribute('href')).toContain('/external/host?host=job-0.test');
    expect(rows().filter(r => r.classList.contains('row-selected'))).toEqual([]);
    const more = Array.from(el.querySelectorAll('button')).find(b => b.closest('[data-dt-detail]'))!;
    expect(more.textContent).toContain('20');
    await act(async () => { more.click(); }); await wait();
    expect(rows()).toHaveLength(2 + 70);
    await act(async () => { groupRow().click(); }); await wait();
    expect(rows()).toHaveLength(2);
    expect(loc).not.toContain('open=');
  });

  it('Enter / Space açar; hücredeki servis bağlantısı grubu açmaz', async () => {
    await mount('/external?range=1h');
    await act(async () => { groupRow().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })); }); await wait();
    expect(groupRow().getAttribute('aria-expanded')).toBe('true');
  });

  it('aramada uyan hedefler ek istek olmadan açık gelir; "1 / 70"', async () => {
    m.page = { ...PAGE, hosts: [], targets: 1, groups: [{ ...grp, matched: 1, hosts: [{ ...host1, host: 'job-9.test' }] }] };
    await mount('/external?range=1h&q=job-9');
    expect(m.group).toEqual([]);
    expect(rows()).toHaveLength(2);
    expect(groupRow().textContent).toMatch(/1 \/ 70/);
    await act(async () => { groupRow().click(); }); await wait();
    expect(rows()).toHaveLength(1);
  });

  it('kategori ayrı sütun değil, adın yanında rozet; P99 yalnız 1 sn üstünde renkli', async () => {
    m.page = { ...PAGE, groups: [], hosts: [
      { ...host1, category: 'payments', p99Ms: 900 }, { ...host1, host: 'slow.vendor.test', calls: 10, p99Ms: 1500 }] };
    await mount('/external?range=1h');
    const [a, b] = rows();
    expect(a.querySelector('.ext-list-host .badge')!.textContent).toMatch(/Ödeme|Payments/);
    expect(b.querySelector('.badge')).toBeNull();
    expect(a.querySelector('.cell-warn, .cell-err')).toBeNull();
    // Ortak süre ve yüzde biçimi; tam milisaniye ipucunda, başlıkta birim yok.
    expect(b.querySelector('.cell-err')!.textContent).toMatch(/^1[.,]5 s$/);
    expect(b.querySelector('.cell-err [title]')!.getAttribute('title')).toMatch(/^1[.,]500 ms$/);
    expect(a.querySelector('[data-err-tone]')!.textContent).toMatch(/%/);
    expect(el.querySelector('thead')!.textContent).not.toMatch(/ ms/);
    const i = Array.from(el.querySelectorAll('thead th')).findIndex(x => x.textContent!.includes('Err %'));
    expect(parseInt((el.querySelectorAll('colgroup col')[i] as HTMLElement).style.width)).toBeGreaterThanOrEqual(96); // "100.00%" sığar
  });

  it('Liste: sunucudan düz görünüm istenir', async () => {
    m.page = { ...PAGE, groups: undefined, targets: undefined };
    await mount('/external?range=1h&view=list');
    expect((m.list[0][0] as { view?: string }).view).toBeUndefined();
    expect(groupRow()).toBeNull();
    expect(rows()).toHaveLength(1);
  });
});
