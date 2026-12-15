// @vitest-environment jsdom
// AgentsTab.test.tsx — OpAMP dilim 1d. Sözleşme: viewer ajan listesini
// salt-okunur görür (boş değil, token bölümü yok, token uç çağrısı yok);
// satır tıkı çekmeceyi URL'den açar ve uid_mismatch uyarısını gösterir; admin
// token üretince düz token yalnız diyalogda bir kez görünür, listede yalnız
// prefix kalır.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { OpampAgentDetail, OpampAgentList, OpampToken } from '@/lib/types';

const api = vi.hoisted(() => ({
  opampAgents: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  opampAgent: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  listOpampTokens: vi.fn(async (..._a: unknown[]): Promise<unknown> => ({ tokens: [], ready: true })),
  createOpampToken: vi.fn(async (..._a: unknown[]): Promise<unknown> => null),
  revokeOpampToken: vi.fn(async (..._a: unknown[]): Promise<unknown> => ({ ok: true, published: true })),
}));
vi.mock('@/lib/api', () => ({ api }));
const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: auth.role, email: `${auth.role}@example.test` } }) }));

import { AgentsTab } from './AgentsTab';
import { ConfirmGate } from '@/components/coremetry/Confirm';

const UID = '01932b4c-5d6e-7f80-91a2-b3c4d5e6f708';
const LIST: OpampAgentList = {
  items: [{
    uid: UID, host: 'win-app-01', kind: 'windows-agent', env: 'test', serviceName: 'coremetry-windows-agent', version: '1.2.3',
    health: 'healthy', connected: true, issueCount: 1, firstSeen: 1_700_000_000_000, lastSeen: 1_700_000_100_000,
  }],
  total: 1, counts: { healthy: 1 }, ready: true,
};
const DETAIL: OpampAgentDetail = {
  found: true, ready: true, agent: LIST.items[0],
  identifying: { 'service.name': 'coremetry-windows-agent' }, nonIdentifying: { 'host.name': 'win-app-01' },
  issues: [{ code: 'uid_mismatch', key: 'service.instance.id', blocking: false }], events: [],
};
const TOKEN: OpampToken = { id: 't1', name: 'win-test', prefix: 'cma_ab12cd34', scopeEnv: 'test', createdBy: 'admin@example.test', createdAt: 1_700_000_000_000, revoked: false };

let host: HTMLDivElement | null = null; let root: Root | null = null;
function render(role: string, url = '/settings/agents'): HTMLElement {
  auth.role = role;
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter initialEntries={[url]}><QueryClientProvider client={qc}><ConfirmGate><AgentsTab /></ConfirmGate></QueryClientProvider></MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  vi.clearAllMocks();
});
const tick = async (n = 3) => {
  for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
};
const button = (label: string) => Array.from(document.querySelectorAll('button')).find(b => b.textContent?.trim().startsWith(label)) as HTMLButtonElement | undefined;
function typeInto(el: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  act(() => { set.call(el, v); el.dispatchEvent(new Event('input', { bubbles: true })); });
}

describe('AgentsTab', () => {
  it('dinleyici kapalıyken boş durum bunu söyler, :4320 demez; açıkken eski metin', async () => {
    api.opampAgents.mockResolvedValue({ items: [], total: 0, counts: {}, ready: false, listener: 'off' });
    let el = render('viewer');
    await tick();
    expect(el.textContent).toContain('OpAMP dinleyicisi kapalı');
    expect(el.textContent).toContain('COREMETRY_OPAMP_ENABLED');
    expect(el.textContent).not.toContain(':4320');
    act(() => { root?.unmount(); }); host?.remove();
    api.opampAgents.mockResolvedValue({ items: [], total: 0, counts: {}, ready: true, listener: 'on' });
    el = render('viewer');
    await tick();
    expect(el.textContent).toContain(':4320/v1/opamp');
    expect(el.textContent).not.toContain('dinleyicisi kapalı');
  });

  it('viewer listeyi salt-okunur görür; token bölümü ve çağrısı yok', async () => {
    api.opampAgents.mockResolvedValue(LIST);
    const el = render('viewer', '/settings/agents?asub=tokens');
    await tick();
    expect(el.querySelector('[data-testid="agents-readonly"]')).not.toBeNull();
    expect(el.textContent).toContain('win-app-01');
    expect(el.textContent).toContain('Sağlıklı');
    expect(button("Token'lar")).toBeUndefined();
    expect(api.listOpampTokens).not.toHaveBeenCalled();
  });

  it('satır tıkı çekmeceyi açar; engellemeyen uid_mismatch görünür', async () => {
    api.opampAgents.mockResolvedValue(LIST);
    api.opampAgent.mockResolvedValue(DETAIL);
    const el = render('viewer');
    await tick();
    const row = Array.from(el.querySelectorAll('tr')).find(tr => tr.textContent?.includes('win-app-01'))!;
    act(() => { row.click(); });
    await tick();
    expect(api.opampAgent).toHaveBeenCalledWith(UID, expect.anything());
    expect(document.body.textContent).toContain('uid_mismatch');
    expect(document.body.textContent).toContain('service.instance.id');
  });

  it('admin token üretir: düz token yalnız diyalogda, listede prefix', async () => {
    api.opampAgents.mockResolvedValue(LIST);
    api.listOpampTokens.mockResolvedValue({ tokens: [TOKEN], ready: true });
    api.createOpampToken.mockResolvedValue({ token: 'cma_ab12cd34secretsecret', record: TOKEN });
    render('admin', '/settings/agents?asub=tokens');
    await tick();
    expect(document.body.textContent).toContain('cma_ab12cd34…');
    expect(document.body.textContent).not.toContain('secretsecret');
    act(() => { button('+ Token üret')!.click(); });
    await tick();
    const inputs = Array.from(document.querySelectorAll('[role="dialog"] input')) as HTMLInputElement[];
    typeInto(inputs[0], 'win-test');
    typeInto(inputs[1], 'test');
    act(() => { button('Üret')!.click(); });
    await tick();
    expect(api.createOpampToken).toHaveBeenCalledWith({ name: 'win-test', scopeEnv: 'test', scopeFleet: '', expiresDays: 90 });
    expect(document.querySelector('[data-testid="opamp-token-fresh"]')?.textContent).toBe('cma_ab12cd34secretsecret');
    act(() => { button('Kapat')!.click(); });
    await tick();
    expect(document.body.textContent).not.toContain('secretsecret');
  });
});
