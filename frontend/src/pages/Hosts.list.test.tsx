// @vitest-environment jsdom
// /hosts listesi (operatör onayı 2026-12-25): cümle, dikkat isteyenler üstte,
// süzgeç URL'de, satırlar kendiliğinden yer değiştirmez.
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  cpu: { calm: 20, busy: 80 } as Record<string, number>,
  problems: 'ok' as 'ok' | 'fail' | 'wait', listErr: '', problemCalls: 0, list: {} as object, gate: null as Promise<void> | null, setRange: null as ((r: object) => void) | null,
}));
const row = (host: string, p: object = {}) => ({ host, services: [], cpuPct: 5, hasCpu: true, memBytes: 1024, memPct: 0, up: true, lastSeen: Date.now() * 1e6, ...p });
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    hosts: async () => { await m.gate; if (m.listErr) throw new Error(m.listErr); return ({
      hosts: [
        row('busy', { cpuPct: m.cpu.busy, services: ['shop-web'] }), row('calm', { cpuPct: m.cpu.calm, services: ['shop-web'] }),
        row('web-01', { cpuPct: 1 }), row('orders-1', { cpuPct: 3, services: ['shop-orders'] }),
        row('quiet', { up: false, cpuPct: 0, lastSeen: (Date.now() - 42 * 60_000) * 1e6 }),
      ], total: 5, truncated: false, ...m.list,
    }); },
    hostAttention: async () => [{ host: 'web-01', kind: 'iis', items: [{ kind: 'pool_stopped', name: 'shop-web' }], diskRead: true }],
    hostKinds: async () => ({ hosts: ['busy', 'calm', 'orders-1', 'quiet'].map(host => ({ host, osType: 'linux' })), missing: [] }),
    hostProblems: () => {
      m.problemCalls++;
      if (m.problems === 'wait') return new Promise(() => {});
      if (m.problems === 'fail') return Promise.reject(new Error('down'));
      return Promise.resolve({ items: [{ id: 'p-1', service: 'shop-orders', rule: 'Error rate', severity: 'critical' }], truncated: false });
    },
    clusterSources: async () => ({ clusters: [], entries: [] }) } };
});
vi.mock('@/components/Topbar', () => ({ Topbar: ({ onRangeChange }: { onRangeChange?: (r: object) => void }) => { m.setRange = onRangeChange ?? null; return null; } }));

import HostsPage from './Hosts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let el: HTMLDivElement | null = null;
let root: Root | null = null;
let client: QueryClient;
beforeEach(() => { m.cpu = { calm: 20, busy: 80 }; m.problems = 'ok'; m.listErr = ''; m.problemCalls = 0; m.list = {}; m.gate = null; localStorage.clear(); });
afterEach(() => { act(() => root?.unmount()); el?.remove(); });

const settle = async () => { for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); }); };
async function mount(url = '/hosts?range=1h') {
  window.history.replaceState(null, '', url);
  el = document.createElement('div');
  document.body.appendChild(el);
  root = createRoot(el);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={client}><BrowserRouter><HostsPage /></BrowserRouter></QueryClientProvider>); });
  await settle();
}
const names = () => [...el!.querySelectorAll('tbody tr')].map(x => x.querySelector('td')?.textContent);
const say = () => el!.querySelector('[data-testid="hosts-say"]')?.textContent ?? '';
const td = (h: string, i: number) => [...[...el!.querySelectorAll('tbody tr')].find(x => x.querySelector('td')?.textContent === h)!.querySelectorAll('td')][i];
const button = (text: string) => [...el!.querySelectorAll('button')].find(b => b.textContent?.includes(text))!;
const click = async (b: Element) => { await act(async () => { b.dispatchEvent(new MouseEvent('click', { bubbles: true })); }); await settle(); };

describe('/hosts listesi', () => {
  it('cümle kendi sorununu, susanı ve servis problemini ayrı sayar; dikkat isteyen üstte', async () => {
    await mount();
    expect(say()).toContain('3 of 5 hosts need attention: 1 has a problem of its own, 1 is not sending data, 1 runs a service with an open problem.');
    expect(say()).toContain('Most urgent: web-01 (pool shop-web stopped), orders-1 (open problem: Error rate).');
    expect(say()).toContain('only open problems and data flow were checked');
    expect(names()).toEqual(['web-01', 'orders-1', 'quiet', 'busy', 'calm']);
    expect(td('orders-1', 2).querySelector('a')?.getAttribute('href')).toBe('/problems?problem=p-1');
    expect(td('quiet', 2).textContent).toBe('no data for 42 min');
    // Eski değer güncelmiş gibi yazılmaz.
    expect(td('quiet', 5).textContent).toBe('—');
    expect(td('quiet', 5).title).toContain('Last data 42 min ago');
  });

  it('boş hücre "denetlendi", "—" "denetlenemedi"', async () => {
    await mount();
    expect(td('busy', 2).textContent).toBe('');
    expect(td('busy', 2).title).toContain('Checked, nothing wrong');
    act(() => root!.unmount()); el!.remove();
    m.problems = 'fail';
    await mount();
    expect(td('busy', 2).textContent).toBe('—');
    expect(td('busy', 2).title).toContain('open problems could not be read');
    expect(say()).toContain('Could not read: open problems.');
  });

  // v0.10.2720 — operatör yalnız "veri okunamadı" görüyordu.
  it('liste okunamazsa sunucunun verdiği neden yazılır', async () => {
    m.listErr = 'HTTP 502: {"error":"upstream metrics backend: response larger than 8 MiB"}';
    await mount();
    expect(el!.querySelector('[data-dt-state="error"]')?.textContent).toContain('Reason given by the server: upstream metrics backend: response larger than 8 MiB');
  });

  it('eldeki son liste gösterilirken satırlar ve yaşı görünür', async () => {
    m.list = { stale: { ageSec: 240 } };
    await mount();
    expect(names()).toHaveLength(5);
    expect(say()).toContain('The list shows the reading from 4 minutes ago');
  });

  it('bir okuma sürerken sayı yazılmaz', async () => {
    m.problems = 'wait';
    await mount();
    expect(say()).toBe('Checking…');
    expect(button('Needs attention').textContent).toContain('…');
    expect(names()).toHaveLength(5);
  });

  it('tazelemede satırlar yer değiştirmez; düğme yeni sırayı alır', async () => {
    await mount();
    m.cpu = { calm: 95, busy: 10 };
    await act(async () => { await client.invalidateQueries({ queryKey: ['hosts'] }); });
    await settle();
    expect(td('calm', 5).textContent).toContain('95%');
    expect(names().slice(3)).toEqual(['busy', 'calm']);
    await click(button('Refresh order'));
    expect(names().slice(3)).toEqual(['calm', 'busy']);
    expect(button('Refresh order')).toBeUndefined();
  });

  it('aralık değişince sıra eski satırlarla sabitlenmez: yeni susan host üstte', async () => {
    await mount();
    let open = () => {};
    m.gate = new Promise<void>(r => { open = r; });
    m.list = { hosts: [row('aa-calm', { cpuPct: 90 }), row('zz-down', { up: false, cpuPct: 0, lastSeen: (Date.now() - 42 * 60_000) * 1e6 }), row('calm')] };
    await act(async () => { m.setRange!({ preset: '3h' }); });
    await settle();
    expect(say()).toBe('Checking…');
    await act(async () => { open(); });
    await settle();
    expect(names()[0]).toBe('zz-down');
  });

  it('süzgeç URL’den okunur ve URL’ye yazılır; eski sıralama linki yaşar', async () => {
    await mount('/hosts?range=1h&s_hosts=cpuPct.desc&att=1');
    expect(names()).toEqual(['orders-1', 'web-01', 'quiet']);
    expect(el!.querySelector('[data-testid="hosts-count"]')?.textContent).toBe('3 hosts of 5');
    await click(button('Not sending data'));
    expect(names()).toEqual(['quiet']);
    expect(new URLSearchParams(window.location.search).get('silent')).toBe('1');
    await click(button('Clear'));
    expect(names()).toHaveLength(5);
    expect(window.location.search).toBe('?range=1h&s_hosts=cpuPct.desc');
  });

  it('6 saatten uzun aralığın kırpıldığını söyler', async () => {
    await mount('/hosts?range=24h');
    expect(say()).toContain('only the last 6 hours');
  });

  it('eşleşme yoksa tablo söyler ve temizler', async () => {
    await mount('/hosts?range=1h&q=nope');
    expect(el!.querySelector('tbody')?.textContent).toContain('No host matches these filters.');
  });

  it('kesilen liste ve geçmiş aralık cümlede', async () => {
    m.list = { total: 2500, truncated: true, gaps: ['older_unread'] };
    const to = Date.now() - 86400_000;
    await mount(`/hosts?range=custom:${to - 3600_000}-${to}`);
    expect(say()).toContain('showing 5 of 2,500 hosts');
    expect(say()).toContain('The older part of the range could not be read');
    expect(say()).toContain('Past range');
    expect(m.problemCalls).toBe(0);
  });
});
