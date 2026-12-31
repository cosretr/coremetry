// @vitest-environment jsdom
//
// Düğme yerleşimi (operatör 2026-12-31): Runbook'ta Kaydet hep görünür ve
// yeri sabittir; boş listelerdeki oluşturma düğmesi üst düğmeyle AYNI rol
// kapısını kullanır (izleyicide yok).
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ role: 'editor', runbook: null as unknown, dashboard: null as unknown }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: m.role } }), useAuthRole: () => m.role }));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: ReactNode }) => <h1>{title}</h1> }));
vi.mock('@/components/coremetry/ServiceHealthcheck', () => ({ HealthcheckRunbookRow: () => null, HealthcheckRunbookResult: () => null }));
vi.mock('@/lib/api', () => ({
  api: new Proxy({}, {
    get: (_t, k: string) => () => (
      k === 'runbook' || k === 'getRunbook' ? Promise.resolve(m.runbook)
      : k === 'getDashboard' || k === 'dashboard' ? Promise.resolve(m.dashboard)
      : Promise.resolve([])),
  }),
}));

import { ConfirmProvider } from '@/components/ui';
import RunbookPage from './Runbook';
import RunbooksPage from './Runbooks';
import SLOsPage from './Slos';
import DashboardPage from './Dashboard';

window.matchMedia ??= ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
globalThis.ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} } as unknown as typeof ResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; });

async function mount(node: ReactNode, url = '/') {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => root!.render(
    <QueryClientProvider client={qc}><ConfirmProvider><MemoryRouter initialEntries={[url]}>{node}</MemoryRouter></ConfirmProvider></QueryClientProvider>));
  for (let i = 0; i < 5; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); });
  return host;
}
const buttons = (el: ParentNode) => [...el.querySelectorAll('button')];
const isFilled = (b: HTMLButtonElement) => !/\b(sec|ghost|ghost-danger|danger|accent)\b/.test(b.className);

describe('Runbook eylem satırı', () => {
  it('Kaydet değişiklik yokken pasif; sıra değişmez, dolu düğme Çalıştır → Kaydet', async () => {
    m.role = 'editor';
    m.runbook = { id: 'r1', title: 'Yeniden başlat', description: '', steps: [{ id: 's1', order: 0, kind: 'manual', title: 'a', instructions: '' }], enabled: true, labels: [] };
    const el = await mount(<RunbookPage />, '/runbook?id=r1');
    const row = () => buttons(el.querySelector('.action-row')!);
    const names = row().map(b => b.textContent);
    expect(names).toHaveLength(3);
    const [, save, run] = row();
    expect(save.disabled).toBe(true);
    expect(row().map(isFilled)).toEqual([false, false, true]);
    expect(run.disabled).toBe(false);

    const input = el.querySelector<HTMLInputElement>('input:not([type="checkbox"])')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'Başka ad');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(row().map(b => b.textContent)).toEqual(names);
    expect(row()[1].disabled).toBe(false);
    expect(row().map(isFilled)).toEqual([false, true, false]);
  });

  it('izleyicide eylem satırı yok', async () => {
    m.role = 'viewer';
    expect((await mount(<RunbookPage />, '/runbook?id=r1')).querySelector('.action-row')).toBeNull();
  });
});

describe('boş hâldeki oluşturma düğmesi rol kapılı', () => {
  const cases: [string, ReactNode, string, number][] = [
    ['Runbooks', <RunbooksPage key="r" />, '[data-dt-state-detail]', 1],
    ['SLOs', <SLOsPage key="s" />, '[data-dt-state-detail]', 2],
    ['Dashboard', <DashboardPage key="d" />, '.empty-action', 1],
  ];
  for (const [name, node, slot, n] of cases) {
    it(name, async () => {
      m.dashboard = { id: 'd1', name: 'Pano', description: '', panels: [], variables: [], tags: [] };
      m.role = 'editor';
      let el = await mount(node, '/dashboard?id=d1');
      expect(buttons(el.querySelector(slot)!)).toHaveLength(n);
      act(() => root!.unmount()); host!.remove();
      m.role = 'viewer';
      el = await mount(node, '/dashboard?id=d1');
      expect(el.querySelector('.empty, .dt-state'), 'boş hâl çizilmeli').not.toBeNull();
      expect(el.querySelector(slot)).toBeNull();
    });
  }
});
