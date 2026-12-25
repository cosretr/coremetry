// @vitest-environment jsdom
// /external/group — v0.10.2689: grubun ortak yol tablosu. Sentetik adlar.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ExternalGroupPathsPage, ExternalHostsPage } from '@/lib/types';

const m = vi.hoisted(() => ({ page: null as unknown, list: null as unknown, calls: [] as Record<string, unknown>[] }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    external: async () => m.list,
    externalGroupPaths: async (p: Record<string, unknown>) => {
      m.calls.push(p);
      const { focus, ...rest } = m.page as ExternalGroupPathsPage;
      return p.path ? { ...rest, focus } : rest;
    } } };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));

import ExternalGroupPathsPage_ from '@/pages/ExternalGroupPaths';
import ExternalPage from '@/pages/External';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const PAGE: ExternalGroupPathsPage = {
  key: 'caller:sched', caller: 'sched', targets: 64, source: 'outbound_summary_1m', bucketSec: 60, scope: 'external',
  sort: 'calls', order: 'desc', limit: 50, offset: 0, total: 2, methodOptions: ['GET', 'POST', 'PUT'],
  rows: [
    { path: '/run/{id}', methods: ['POST'], calls: 256, errors: 256, errorRate: 100, avgMs: 4900, p50Ms: 5000, p95Ms: 5011, p99Ms: 5017, targets: 63 },
    { path: '/status', methods: ['GET'], calls: 128, errors: 0, errorRate: 0, avgMs: 9, p50Ms: 8, p95Ms: 20, p99Ms: 30, targets: 12 },
  ],
  focus: { path: '/run/{id}', total: 63, hosts: [{ host: 'job-1.test', caller: 'sched', calls: 4, errors: 4, errorRate: 100, avgMs: 1, p50Ms: 1, p95Ms: 1, p99Ms: 1 }] },
};
let host: HTMLDivElement, root: Root, loc = '';
function Loc() { const l = useLocation(); loc = l.pathname + l.search; return null; }
async function mount(url: string) {
  await act(async () => {
    root.render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={[url]} useTransitions={false}>
          <Loc />
          <Routes>
            <Route path="/external/group" element={<ExternalGroupPathsPage_ />} />
            <Route path="/external" element={<ExternalPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
}
beforeEach(() => { localStorage.clear(); m.page = PAGE; m.calls = []; host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); });
afterEach(() => { act(() => root.unmount()); host.remove(); });

describe('/external/group', () => {
  it('yollar tek tabloda, hedef sayısıyla; satır ?path= odağı', async () => {
    await mount('/external/group?group=caller:sched&range=1h&scope=all&s_external-group-paths=targets.asc');
    expect(m.calls[0]).toMatchObject({ group: 'caller:sched', scope: 'all', sort: 'targets', order: 'asc', limit: 50, offset: 0 });
    expect(m.calls[0].path).toBeUndefined();
    const txt = host.querySelector('[data-testid="ext-group-paths"]')!.textContent!;
    for (const s of ['Targets', '/run/{id}', '/status', '63', '12']) expect(txt).toContain(s);
    expect(host.querySelector('[data-testid="ext-group-hosts"]')).toBeNull();
    // Seçenekler satırlardan değil sunucudan (PUT sayfadaki hiçbir satırda yok).
    expect([...host.querySelectorAll('option')].map(o => o.value)).toEqual(expect.arrayContaining(['GET', 'POST', 'PUT']));
    const a = [...host.querySelectorAll<HTMLAnchorElement>('a')].find(x => x.getAttribute('href')?.includes('path=%2Frun'))!;
    expect(a.getAttribute('href')).toMatch(/^\/external\/group\?.*scope=all/);
  });

  it('yol odağı: o yolu alan hedefler, aynı yola odaklı host sayfasına bağlı', async () => {
    await mount('/external/group?group=caller:sched&range=1h&path=%2Frun%2F%7Bid%7D');
    expect(m.calls[0].path).toBe('/run/{id}');
    const sec = host.querySelector('[data-testid="ext-group-hosts"]')!;
    expect(sec.textContent).toContain('(63)');
    expect(sec.textContent).not.toContain('Caller');
    const sp = new URLSearchParams(sec.querySelector('tbody a')!.getAttribute('href')!.split('?')[1]);
    expect([sp.get('host'), sp.get('path'), sp.get('range')]).toEqual(['job-1.test', '/run/{id}', '1h']);
  });

  it('grup bu pencerede yoksa ya da kaynak gruplayamıyorsa tablo yerine açıklama', async () => {
    m.page = { ...PAGE, targets: 0, total: 0, rows: [] };
    await mount('/external/group?group=caller:sched&range=1h');
    expect(host.textContent).toContain('This group does not exist in this window');
    expect(host.querySelector('table')).toBeNull();
  });
  it('eski kaynak: gruplama yok şeridi', async () => {
    m.page = { ...PAGE, groupIgnored: true, targets: 0, total: 0, rows: [] };
    await mount('/external/group?group=rest&range=1h');
    expect(host.textContent).toContain('the paths of the group cannot be read');
  });

  it('listeden: "Paths" bağlantısı gruba gider, grubu açıp kapatmaz', async () => {
    const g = { key: 'caller:sched', caller: 'sched', targets: 64, matched: 64, errTargets: 1, callers: 1, callerNames: ['sched'], calls: 9, errors: 1, errorRate: 11, avgMs: 1, p50Ms: 1, p95Ms: 1, p99Ms: 1 };
    m.list = { hosts: [], groups: [g], targets: 64, source: 'outbound_summary_1m', bucketSec: 60, scope: 'external' } satisfies ExternalHostsPage;
    await mount('/external?range=1h');
    const a = [...host.querySelectorAll<HTMLAnchorElement>('a')].find(x => x.textContent === 'Paths')!;
    await act(async () => { a.click(); });
    expect(loc).toBe('/external/group?group=caller%3Asched&range=1h');
  });
});
