// @vitest-environment jsdom
// Sade kabuk (dilim 2) — liste tek kartta çizilir, denetimleri ve sütunları tamdır.
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Service } from '@/lib/types';

const rows: Service[] = ['svc-a', 'svc-b'].map(name => ({
  name, spanCount: 100, errorCount: 7, errorRate: 7, avgDurationMs: 10, p50DurationMs: 8, p99DurationMs: 20, apdex: 0.6, apdexThresholdMs: 200,
}));
vi.mock('@/lib/i18n', async orig => ({ ...(await orig<object>()), useLang: () => 'en' }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, () => Promise<unknown>> = {
    servicesPage: () => Promise.resolve({ services: rows, hasMore: true, total: 120 }),
    clusters: () => Promise.resolve({ clusters: ['cluster-a', 'cluster-b'] }),
    namespaces: () => Promise.resolve({ namespaces: ['ns-a', 'ns-b'] }),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    savedViews: () => Promise.resolve([]),
    serviceRuntimes: () => Promise.resolve({ 'svc-a': { language: 'java' } }),
  };
  return { api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }), isCanceled: () => false };
});
vi.mock('@/components/AuthProvider', async orig => ({ ...(await orig<object>()), useIncidentsEnabled: () => true, useAuthRole: () => 'admin', useAuth: () => ({ user: { email: 'a@example.com', role: 'admin' } }) }));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));

import ServicesPage from './Services';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
window.matchMedia = ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;

Element.prototype.scrollIntoView = () => {};

let root: Root | null = null;
let host: HTMLElement;
async function draw() {
  window.history.replaceState(null, '', '/services?range=1h&namespace=ns-a');
  host = document.body.appendChild(document.createElement('div'));
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root = createRoot(host);
    root.render(<QueryClientProvider client={qc}><ConfirmProvider><BrowserRouter><ServicesPage /></BrowserRouter></ConfirmProvider></QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 60)); });
}
function clear() {
  act(() => { root?.unmount(); });
  root = null;
  host?.remove();
}
afterEach(clear);

const label = (e: Element) => `${e.tagName}|${e.getAttribute('aria-label') ?? ''}|${e.getAttribute('placeholder') ?? ''}|${e.textContent?.trim()}`;
const functions = () => ({
  controls: [...host.querySelectorAll('button, input, select, summary')].map(label),
  headers: [...host.querySelectorAll('thead th')].map(e => e.textContent),
  links: [...host.querySelectorAll('a')].map(a => a.getAttribute('href')),
  rows: [...host.querySelectorAll('tbody tr')].map(tr => [...tr.querySelectorAll('td')].map(td => td.textContent?.trim())),
});

describe('/services — sade kabuk', () => {
  it('tablo kart içinde; satır, sütun ve denetimler tam', async () => {
    await draw();
    const f = functions();
    expect(f.rows.length).toBeGreaterThanOrEqual(2);
    expect(f.headers.length).toBeGreaterThan(7);
    expect(f.controls.length).toBeGreaterThan(8);
    expect(host.querySelector('[data-lp-zone="card"] table')).not.toBeNull();
  });

  it('klavye: j seçer, Enter servisi açar', async () => {
    await draw();
    const press = (key: string) => act(() => { document.body.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true })); });
    press('j');
    press('Enter');
    expect(window.location.pathname).toBe('/service');
    expect(new URLSearchParams(window.location.search).get('name')).toBe('svc-a');
  });
});
