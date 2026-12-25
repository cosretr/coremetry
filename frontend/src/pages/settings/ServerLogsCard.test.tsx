// @vitest-environment jsdom
// Sunucu logları kartı: durum düz cümleyle okunur, yazma yalnız admin ve
// onaylı, viewer salt okunur görür, tablo yokken (409) hiçbir şey değişmez.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { ServerLogsStatus } from '@/lib/types';

const api = vi.hoisted(() => ({
  serverLogsSettings: vi.fn(async (): Promise<unknown> => null),
  putServerLogsSettings: vi.fn(async (_on: boolean): Promise<unknown> => null),
}));
vi.mock('@/lib/api', () => ({ api }));
const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: auth.role, email: 'a@example.test' } }) }));

import { AgentsTab } from './AgentsTab';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { retentionText, serverLogsState, serverLogsWarnings } from './serverLogsText';

type Over = { enabled?: boolean; table?: Partial<ServerLogsStatus['table']>; pod?: Partial<ServerLogsStatus['pod']>; backend?: string };
const status = ({ enabled = false, table, pod, backend = 'elasticsearch' }: Over = {}): ServerLogsStatus => ({
  settings: { enabled, ...(enabled ? { enabledSince: '2026-01-02T03:04:05Z' } : {}) },
  retention: { value: '14d', isDefault: true, defaultDays: 14 },
  table: { ready: true, replicas: 2, withTable: 2, checked: true, ...table },
  logsBackend: backend,
  pod: { host: 'pod-a', ingestRole: true, routing: enabled, queued: 0, capacity: 100_000, accepted: 0, queueFull: 0, writeFailed: 0,
    tooOld: 0, future: 0, fallback: 0, topHosts: [], hostOverflow: 0, ...pod },
});

describe('serverLogsText', () => {
  it.each([
    [status(), 'Kapalı.'],
    [status({ enabled: true, table: { ready: false, withTable: 1 } }), '(1/2)'],
    [status({ enabled: true, table: { ready: false, checked: false, replicas: 0, withTable: 0 } }), 'okunamadı'],
    [status({ enabled: true, pod: { ingestRole: false, routing: false } }), 'başka podlar'],
    [status({ enabled: true, pod: { routing: false } }), '30 saniye'],
    [status({ enabled: true }), 'henüz sunucu logu gelmedi'],
    [status({ enabled: true, pod: { accepted: 1200 } }), 'loglar geliyor'],
  ])('durum cümlesi %#', (s, want) => { expect(serverLogsState(s)).toContain(want); });

  it('uyarı yalnız sapmada; yalnız geri çevrilen ve yazılamayan kayıt kayıptır', () => {
    expect(serverLogsWarnings(status({ enabled: true, pod: { accepted: 5 } }))).toEqual([]);
    const w = serverLogsWarnings(status({ enabled: true, pod: { queueFull: 1, writeFailed: 2, tooOld: 3, future: 4, fallback: 5 } }));
    expect(w.map(x => x.lost)).toEqual([true, true, false, false]);
    expect(w[2].text).toMatch(/^7 kayıt/);
  });

  it('saklama süresi', () => { expect([retentionText('14d'), retentionText('48h')]).toEqual(['14 gün', '48 saat']); });
});

let host: HTMLDivElement | null = null; let root: Root | null = null;
const tick = async (n = 3) => { for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };
async function render(role: string, s: ServerLogsStatus) {
  auth.role = role;
  api.serverLogsSettings.mockResolvedValue(s);
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter initialEntries={['/settings/agents?asub=logs']}><QueryClientProvider client={qc}><ConfirmGate><AgentsTab /></ConfirmGate></QueryClientProvider></MemoryRouter>); });
  await tick();
  return host;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = ''; vi.clearAllMocks(); });
const box = () => document.querySelector<HTMLButtonElement>('[data-testid="server-logs-card"] [role="checkbox"]')!;
const clickText = async (label: string) => {
  const b = [...document.querySelectorAll('[role="alertdialog"] button')].find(x => x.textContent === label) as HTMLButtonElement;
  await act(async () => { b.click(); }); await tick();
};

describe('ServerLogsCard', () => {
  it('viewer durumu ve ön koşulu görür, değiştiremez', async () => {
    const el = await render('viewer', status());
    expect(el.querySelector('[data-testid="server-logs-state"]')?.textContent).toContain('Kapalı');
    expect(el.querySelector('[data-testid="server-logs-prereq"]')?.textContent).toMatch(/logs: on.*merkezi Collector/s);
    expect(el.textContent).toContain('14 gün (varsayılan)');
    expect(box().disabled).toBe(true);
    expect(el.querySelector('a[href="/settings/retention"]')).toBeNull();
  });

  it('admin onaylayınca açar; vazgeçince istek gitmez', async () => {
    const el = await render('admin', status());
    api.putServerLogsSettings.mockResolvedValue(status({ enabled: true }));
    await act(async () => { box().click(); }); await tick();
    expect(document.querySelector('[role="alertdialog"]')?.textContent).not.toContain('Dikkat');
    await act(async () => { document.querySelector<HTMLButtonElement>('[data-confirm-cancel]')!.click(); }); await tick();
    expect(api.putServerLogsSettings).not.toHaveBeenCalled();
    await act(async () => { box().click(); }); await tick();
    await clickText('Aç');
    expect(api.putServerLogsSettings).toHaveBeenCalledWith(true);
    expect(box().getAttribute('aria-checked')).toBe('true');
    expect(el.textContent).toContain('henüz sunucu logu gelmedi');
  });

  it('ana log deposu ClickHouse iken onay, logların Loglar sayfasından çıkacağını söyler', async () => {
    await render('admin', status({ backend: 'clickhouse' }));
    await act(async () => { box().click(); }); await tick();
    expect(document.querySelector('[role="alertdialog"]')?.textContent).toContain('Loglar sayfasında');
  });

  it('409: hiçbir şey değişmedi, sebep düz cümleyle', async () => {
    const el = await render('admin', status());
    api.putServerLogsSettings.mockRejectedValue(new Error('HTTP 409: {"error":"x"}'));
    await act(async () => { box().click(); }); await tick();
    await clickText('Aç');
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('Hiçbir şey değişmedi');
    expect(box().getAttribute('aria-checked')).toBe('false');
  });
});
