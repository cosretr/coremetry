// @vitest-environment jsdom
//
// Logs.contextButton.test.tsx — Log Search v2 S2 (docs/logs/log-search-v2-audit.md
// karar 2). Satır içi açılımda "Çevre loglar" düğmesi; tık o kaydın çekmecesini
// çevre bölümü AÇIK açar ve TEK context isteği gider (sunucuda ±30 dk iki yarı).
// Açılışta ve satırı açınca istek yok; satır tıkı satır içi kalır (v0.10.1970);
// süzgeç ve aralık URL'de korunur.
import '@/test/pageJsdom';
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { LogRow, LogsResponse } from '@/lib/types';
import Logs from './Logs';
import { setUserLang } from '@/lib/i18n';

const TS = 1759494800000000000;
const mk = (i: number): LogRow => ({
  id: 100 + i, timestamp: TS + i, severity: 9, severityText: 'INFO',
  body: `order ${i} accepted`, serviceName: 'orders-api', traceId: '', spanId: '',
  attributes: { CHANNEL_CODE: 'MOBILE' }, resourceAttributes: { 'host.name': 'node-a-17' },
});
const m = vi.hoisted(() => ({ rows: [] as unknown[], ctxCalls: [] as Array<Record<string, unknown>> }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    logs: () => Promise.resolve({ total: m.rows.length, logs: m.rows } as LogsResponse),
    logsTimeseries: () => Promise.resolve([]),
    logsContext: (p: unknown) => {
      m.ctxCalls.push(p as Record<string, unknown>);
      return Promise.resolve({ pivotTs: TS, service: 'orders-api', before: [{ ...(m.rows[1] as LogRow), id: 99, timestamp: TS - 1, body: 'line before pivot' }], after: [] });
    },
    clusters: () => Promise.resolve({ clusters: [] }),
    logsScope: () => Promise.resolve({ available: false, scoped: false, reason: 'unavailable', services: [] }),
    logsFields: () => Promise.resolve({ fields: [], total: 0, types: {}, backend: 'elasticsearch' }),
    getKibanaSettings: () => Promise.resolve(null),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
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
async function mountLogs(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><BrowserRouter><ConfirmProvider><Logs /></ConfirmProvider></BrowserRouter></QueryClientProvider>);
  });
  await settle(); await settle();
}
beforeEach(() => {
  m.rows = [mk(0), mk(1), mk(2)]; m.ctxCalls = [];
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
const RANGE = 'custom:1759494780000-1759497240000';
const rows = () => [...host!.querySelectorAll('table.logtbl-dense tbody tr[data-row-idx]')] as HTMLElement[];
const ctxButtons = () => [...host!.querySelectorAll('[data-testid="log-row-context"]')] as HTMLElement[];
const sheet = () => document.querySelector('[data-testid="log-detail"]');
const param = (k: string) => new URLSearchParams(window.location.search).get(k);
const click = async (el: Element | null | undefined) => { expect(el).toBeTruthy(); await act(async () => { (el as HTMLElement).click(); }); await settle(); };

// Türkçe metinler bu dosyada Türkçe arayüzle doğrulanır.
beforeEach(() => { setUserLang('tr'); });

describe('/logs satır içi "Çevre loglar" (Log Search v2 S2)', () => {
  it('açılışta ve satırı açınca context isteği yok; düğme yalnız açık satırda', async () => {
    await mountLogs(`/logs?range=${RANGE}`);
    expect(m.ctxCalls).toHaveLength(0);
    expect(ctxButtons()).toHaveLength(0);
    await click(rows()[0]);
    expect(ctxButtons()).toHaveLength(1);
    // v0.10.1970 — satır tıkı satır içi kalır: çekmece yok, doc URL'de yok.
    expect(sheet()).toBeNull();
    expect(param('doc')).toBeNull();
    expect(m.ctxCalls).toHaveLength(0);
  });

  it('tık çekmeceyi çevre bölümü AÇIK açar, tek context isteği; süzgeç ve aralık korunur', async () => {
    await mountLogs(`/logs?range=${RANGE}&q=accepted&severity=9`);
    await click(rows()[1]);
    await click(ctxButtons()[0]);
    expect(param('doc')).toBe(`${TS + 1}.101`);
    expect(param('range')).toBe(RANGE);
    expect(param('q')).toBe('accepted');
    expect(param('severity')).toBe('9');
    const toggle = document.querySelector('[data-testid="log-context-toggle"]');
    expect(toggle?.getAttribute('aria-expanded')).toBe('true');
    expect(m.ctxCalls).toHaveLength(1);
    expect(m.ctxCalls[0]).toMatchObject({ ts: TS + 1, service: 'orders-api', n: 5 });
    expect(document.querySelector('[data-testid="log-context-rows"]')?.textContent).toContain('line before pivot');
    // Satır içi açılım çekmecenin altında açık kalır.
    expect(host!.querySelectorAll('[aria-label="Log kaydı görünümü"]')).toHaveLength(1);
  });

  it('çekmecede komşu kayda geçiş çevre bölümünü kapalı başlatır (ek istek yok)', async () => {
    await mountLogs(`/logs?range=${RANGE}`);
    await click(rows()[0]);
    await click(ctxButtons()[0]);
    expect(m.ctxCalls).toHaveLength(1);
    await click(document.querySelector('button[aria-label="Sonraki kayıt (j)"]'));
    expect(param('doc')).toBe(`${TS + 1}.101`);
    expect(document.querySelector('[data-testid="log-context-toggle"]')?.getAttribute('aria-expanded')).toBe('false');
    expect(m.ctxCalls).toHaveLength(1);
  });

  it('kalıcı link (?doc=) çekmecesinde çevre bölümü eskisi gibi kapalı başlar', async () => {
    await mountLogs(`/logs?doc=${TS}.100&range=${RANGE}`);
    expect(sheet()).toBeTruthy();
    expect(document.querySelector('[data-testid="log-context-toggle"]')?.getAttribute('aria-expanded')).toBe('false');
    expect(m.ctxCalls).toHaveLength(0);
  });
});
