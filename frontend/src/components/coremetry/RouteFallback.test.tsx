// @vitest-environment jsdom
// Sayfa kodu inerken menü ve üst çubuk yerinde kalır; başlık gidilen sayfanındır.
import { act, lazy } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useNavigate } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener() {}, removeListener() {},
    addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
});

import { AppShell } from '../AppShell';
import { AuthProvider } from '../AuthProvider';
import { Topbar } from '../Topbar';
import { ConfirmProvider } from '../ui/ConfirmDialog';
import { api } from '@/lib/api';
import { t } from '@/lib/i18n';
import { rememberTopbar } from '@/lib/shellTopbar';
import type { TimeRange } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const RANGE = { preset: '1h' } as TimeRange;
let go: (to: string) => void = () => {};
let open: (m: { default: () => React.JSX.Element }) => void = () => {};
const Slow = lazy(() => new Promise<{ default: () => React.JSX.Element }>(r => { open = r; }));
function Nav() { go = useNavigate(); return null; }
function First() {
  return <><Topbar title="İlk sayfa" range={RANGE} onRangeChange={() => {}} /><div data-testid="first" /></>;
}

let host: HTMLDivElement;
let root: Root;
const tick = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(path: string) {
  await act(async () => root.render(
    <MemoryRouter initialEntries={[path]} useTransitions={false}>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ConfirmProvider><AuthProvider>
          <Nav />
          <Routes><Route element={<AppShell />}>
            <Route path="/services" element={<First />} />
            <Route path="/logs" element={<Slow />} />
            <Route path="/pod" element={<Slow />} />
          </Route></Routes>
        </AuthProvider></ConfirmProvider>
      </QueryClientProvider>
    </MemoryRouter>));
  await tick();
}

beforeEach(() => {
  (Element.prototype as unknown as { scrollTo: () => void }).scrollTo = () => {};
  Element.prototype.scrollIntoView = function noop() {};
  class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
  (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
  rememberTopbar(null);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network in test'))));
  vi.spyOn(api, 'me').mockResolvedValue({ id: 'u1', email: 'op@example.test', role: 'admin' } as never);
  vi.spyOn(api, 'inboxCount').mockResolvedValue({ count: 0, exceptions: 0, httpErrors: 0 });
});
afterEach(() => { act(() => root.unmount()); host.remove(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const h1 = () => host.querySelector('#page-head h1')?.textContent;

describe('sayfa kodu inerken kabuk', () => {
  it('menü DOM düğümü aynı, üst çubuk durur, başlık yeni sayfanın; sonra tek üst çubuk', async () => {
    await mount('/services');
    const menu = host.querySelector('#sidebar');
    expect(menu).not.toBeNull();
    act(() => go('/logs'));
    await tick();
    expect(host.querySelector('[data-testid="first"]')).toBeNull();
    expect(host.querySelector('#sidebar')).toBe(menu);
    expect(host.querySelector('#topbar')?.hasAttribute('inert')).toBe(true);
    expect(h1()).toBe(t('nav.logs'));
    await act(async () => open({ default: () => <Topbar title="Loglar" /> }));
    await tick();
    expect(host.querySelectorAll('#topbar')).toHaveLength(1);
    expect(host.querySelector('#topbar')?.hasAttribute('inert')).toBe(false);
    expect(h1()).toBe('Loglar');
  });
  it('ilk açılışta uydurma üst çubuk yok, menü ve iskelet var', async () => {
    const Never = lazy(() => new Promise<never>(() => {}));
    await act(async () => root.render(
      <MemoryRouter initialEntries={['/pod']}>
        <QueryClientProvider client={new QueryClient()}><ConfirmProvider><AuthProvider>
          <Routes><Route element={<AppShell />}><Route path="/pod" element={<Never />} /></Route></Routes>
        </AuthProvider></ConfirmProvider></QueryClientProvider>
      </MemoryRouter>));
    await tick();
    expect(host.querySelector('#sidebar')).not.toBeNull();
    expect(host.querySelector('#topbar')).toBeNull();
    expect(host.querySelector('.skeleton-pulse')).not.toBeNull();
  });
});
