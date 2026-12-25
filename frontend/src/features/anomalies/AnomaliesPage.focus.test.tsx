// @vitest-environment jsdom
// Açılış görünümü (?focus=1): süzgeçsiz sayfa yalnız dikkat isteyenleri ister;
// arayan, kapsam seçen ya da belli bir satıra gelen kullanıcıdan satır saklanmaz.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { reqs: [] as { focus?: number }[] };
});
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    exceptionGroups: async (p: unknown) => {
      const q = p as { focus?: number };
      m.reqs.push(q);
      return { items: [], total: 0, floorDefault: true, minOcc: 5, focus: q.focus === 1, hiddenByFocus: q.focus === 1 ? 3693 : 0 };
    },
    listUsers: async () => [],
    servicesMetadata: async () => ({}),
    savedViews: async () => [],
    serviceNames: async () => ({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', email: 'op@x', role: 'viewer' }, loading: false }),
}));

import ProblemsPage from './AnomaliesPage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let host: HTMLDivElement;
let root: Root;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(url: string) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => root.render(
    <QueryClientProvider client={qc}><ConfirmProvider><MemoryRouter initialEntries={[url]}><ProblemsPage /></MemoryRouter></ConfirmProvider></QueryClientProvider>));
  await settle();
}
const press = async (label: string) => {
  const b = [...host.querySelectorAll('button')].find(x => x.textContent === label);
  if (!b) throw new Error(`düğme yok: ${label}`);
  await act(async () => b.click());
  await settle();
};
const last = () => m.reqs[m.reqs.length - 1]?.focus;

beforeEach(() => { m.reqs = []; localStorage.clear(); });
afterEach(async () => { await act(async () => root.unmount()); host.remove(); });

describe('Exceptions açılış görünümü', () => {
  it('süzgeçsiz ve ortam seçili sayfada açık; kaç hatanın gizlendiğini yazar', async () => {
    await mount('/problems?env=prod');
    expect(last()).toBe(1);
    expect(host.textContent).toContain('3.7K hata daha var.');
    expect(host.textContent).toContain('Şu an dikkat isteyen hata yok');
  });
  it('"Tümünü göster" bütün listeyi açar, geri dönüş düğmesi vardır', async () => {
    await mount('/problems');
    await press('Tümünü göster');
    expect(last()).toBeUndefined();
    await press('Yalnız dikkat isteyenler');
    expect(last()).toBe(1);
  });
  it.each(['?service=checkout', '?owner=odeme', '?sre=platform', '?q=timeout', '?tab=resolved', '?minOcc=0', '?oracle=only',
    '?exception=fp1', '?view=all'])('%s: kapalı', async q => {
    await mount('/problems' + q);
    expect(m.reqs.length).toBeGreaterThan(0);
    expect(m.reqs.every(r => r.focus === undefined)).toBe(true);
  });
});
