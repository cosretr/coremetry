// @vitest-environment jsdom
//
// CompactLogSearch.context.test.tsx — Log Search v2 S2 (docs/logs/log-search-v2-audit.md
// karar 2). Servis Logs sekmesinde satır içi açılımın "Çevre loglar" düğmesi:
// açılışta ve satırı açınca context isteği yok; tık çekmeceyi (`ldoc`) çevre
// bölümü AÇIK açar ve TEK context isteği gider. Satır tıkı satır içi kalır (v0.10.1984).
import '@/test/pageJsdom';
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { LogRow, LogsResponse } from '@/lib/types';
import { CompactLogSearch } from './CompactLogSearch';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

const TS = 1759494800000000000;
const mk = (i: number): LogRow => ({
  id: 200 + i, timestamp: TS + i, severity: 9, severityText: 'INFO',
  body: `payment ${i} settled`, serviceName: 'payments-api', traceId: '', spanId: '',
  attributes: { CHANNEL_CODE: 'WEB' }, resourceAttributes: { 'host.name': 'node-b-03' },
});
const m = vi.hoisted(() => ({ rows: [] as unknown[], ctxCalls: [] as Array<Record<string, unknown>> }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    logs: () => Promise.resolve({ total: m.rows.length, logs: m.rows } as LogsResponse),
    logsTimeseries: () => Promise.resolve([]),
    logsContext: (p: unknown) => {
      m.ctxCalls.push(p as Record<string, unknown>);
      return Promise.resolve({ pivotTs: TS, service: 'payments-api', before: [], after: [{ ...(m.rows[0] as LogRow), id: 299, timestamp: TS + 9, body: 'line after pivot' }] });
    },
  };
  return { api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }), isCanceled: () => false };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { id: 'u1', username: 'op', role: 'admin' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null, addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

let root: Root | null = null; let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const from = (TS - 600e9); const to = TS + 600e9;
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}><BrowserRouter>
        <CompactLogSearch service="payments-api" range={{ preset: '1h' }} from={from} to={to} rangeParam="1h" />
      </BrowserRouter></QueryClientProvider>);
  });
  await settle(); await settle();
}
beforeEach(() => {
  m.rows = [mk(0), mk(1)]; m.ctxCalls = [];
  const store = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => { store.set(k, v); },
    removeItem: (k: string) => { store.delete(k); }, clear: () => store.clear(), key: () => null, length: 0,
  });
});
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = ''; vi.unstubAllGlobals();
});
const rows = () => [...host!.querySelectorAll('table tbody tr[data-row-idx]')] as HTMLElement[];
const ctxButtons = () => [...host!.querySelectorAll('[data-testid="log-row-context"]')] as HTMLElement[];
const sheet = () => document.querySelector('[data-testid="log-detail"]');
const param = (k: string) => new URLSearchParams(window.location.search).get(k);
const click = async (el: Element | null | undefined) => { expect(el).toBeTruthy(); await act(async () => { (el as HTMLElement).click(); }); await settle(); };

describe('servis Logs sekmesi satır içi "Çevre loglar" (Log Search v2 S2)', () => {
  it('açılışta ve satırı açınca context isteği yok; düğme yalnız açık satırda', async () => {
    await mount('/services/payments-api?tab=logs&lq=settled');
    expect(m.ctxCalls).toHaveLength(0);
    expect(ctxButtons()).toHaveLength(0);
    await click(rows()[0]);
    expect(ctxButtons()).toHaveLength(1);
    expect(sheet()).toBeNull();
    expect(param('ldoc')).toBeNull();
    expect(m.ctxCalls).toHaveLength(0);
  });

  it('tık çekmeceyi çevre bölümü AÇIK açar, tek context isteği; arama korunur', async () => {
    await mount('/services/payments-api?tab=logs&lq=settled');
    await click(rows()[0]);
    await click(ctxButtons()[0]);
    expect(param('ldoc')).toBe('200');
    expect(param('lq')).toBe('settled');
    expect(document.querySelector('[data-testid="log-context-toggle"]')?.getAttribute('aria-expanded')).toBe('true');
    expect(m.ctxCalls).toHaveLength(1);
    expect(m.ctxCalls[0]).toMatchObject({ ts: TS, service: 'payments-api', n: 5 });
    expect(document.querySelector('[data-testid="log-context-rows"]')?.textContent).toContain('line after pivot');
  });

  it('kapat → aynı satırın düğmesi yeniden açar (önbellek: ek istek yok)', async () => {
    await mount('/services/payments-api?tab=logs');
    await click(rows()[0]);
    await click(ctxButtons()[0]);
    expect(m.ctxCalls).toHaveLength(1);
    await click([...document.querySelectorAll('button')].find(b => b.textContent?.trim() === 'Kapat'));
    expect(sheet()).toBeNull();
    expect(param('ldoc')).toBeNull();
    await click(ctxButtons()[0]);
    expect(document.querySelector('[data-testid="log-context-toggle"]')?.getAttribute('aria-expanded')).toBe('true');
    expect(m.ctxCalls).toHaveLength(1);
  });
});
