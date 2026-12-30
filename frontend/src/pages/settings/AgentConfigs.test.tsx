// @vitest-environment jsdom
// AgentConfigs.test.tsx — OpAMP dilim 2a. Sözleşme: viewer katmanları ve
// farkı görür ama yazma düğmesi yok; admin formu önizlemeden geçer, prod
// "Onaya gönder" der; isteyen kendi değişikliğini onaylayamaz; ajan
// çekmecesinde tek host'ta kapatma onayla çalışır, Collector'da bölüm yok.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { OpampAgent, OpampAgentConfig, OpampLayer, OpampLayerDetail } from '@/lib/types';

const api = vi.hoisted(() => Object.fromEntries(['opampAgents', 'opampAgent', 'opampConfigs', 'opampConfig', 'previewOpampConfig', 'createOpampConfig',
  'reviseOpampConfig', 'rollbackOpampConfig', 'reviewOpampConfig', 'approveOpampConfig', 'rejectOpampConfig', 'switchOpampAgent', 'listOpampTokens']
  .map(k => [k, vi.fn(async (..._a: unknown[]): Promise<unknown> => null)])));
vi.mock('@/lib/api', () => ({ api }));
const auth = vi.hoisted(() => ({ role: 'admin' }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: auth.role, email: `${auth.role}@example.test` } }) }));

import { AgentsTab } from './AgentsTab';
import { AgentConfigPanel } from './AgentConfigPanel';
import { ConfirmGate } from '@/components/coremetry/Confirm';

const impact = { affected: 3, connected: 2, byEnv: { prod: 3 }, hosts: ['host-a'], needsApproval: true };
const LAYER: OpampLayer = { id: 'l1', name: 'prod', scope: 'env', env: 'prod', fileKey: '20-env-prod.yaml', revision: 2, active: true,
  updatedBy: 'ana@example.test', updatedAt: 1_700_000_000_000, impact };
const DETAIL: OpampLayerDetail = {
  layer: LAYER, intent: { agent: 'on' },
  revisions: [
    { revision: 2, action: 'publish', author: 'ana@example.test', approvedBy: 'bora@example.test', createdAt: 1_700_000_000_000, current: true, body: 'agent: on\n' },
    { revision: 1, action: 'publish', author: 'ana@example.test', createdAt: 1_690_000_000_000, current: false, body: 'agent: off\n' },
  ],
};

let host: HTMLDivElement | null = null; let root: Root | null = null;
function mount(node: React.ReactNode, role: string, url = '/settings/agents?asub=configs') {
  auth.role = role;
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter initialEntries={[url]}><QueryClientProvider client={qc}><ConfirmGate>{node}</ConfirmGate></QueryClientProvider></MemoryRouter>); });
}
afterEach(() => {
  act(() => { root?.unmount(); }); host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  vi.clearAllMocks();
});
const tick = async (n = 3) => { for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };
const button = (label: string) => Array.from(document.querySelectorAll('button')).find(b => b.textContent?.trim() === label) as HTMLButtonElement | undefined;
const text = () => document.body.textContent ?? '';
/** Yavaş makinede pencere sabit beklemeden geç açılabilir: görünene kadar bekler. */
async function until<T>(find: () => T | undefined): Promise<T | undefined> {
  for (let i = 0; i < 100 && find() === undefined; i++) await tick(1);
  return find();
}
async function click(label: string) {
  const b = await until(() => button(label));
  expect(b, label).toBeDefined();
  act(() => { b!.click(); });
  await tick();
}
async function openLayer() {
  await tick();
  const row = Array.from(document.querySelectorAll('tr')).find(tr => tr.textContent?.includes('prod') && !tr.querySelector('th'))!;
  act(() => { row.click(); });
  await tick();
}

describe('Konfigler', () => {
  it('viewer katmanı ve gövdeyi görür, yazma düğmesi yok', async () => {
    api.opampConfigs.mockResolvedValue({ layers: [LAYER], ready: true });
    api.opampConfig.mockResolvedValue(DETAIL);
    mount(<AgentsTab />, 'viewer');
    await openLayer();
    expect(text()).toContain('agent: on');
    expect(text()).toContain('bora@example.test');
    for (const b of ['+ Katman', 'Düzenle', 'Kaldır', 'Geri al']) expect(button(b), b).toBeUndefined();
  });

  it('yarıda kalan revizyon "Yayına girmedi" der, geri alınamaz', async () => {
    api.opampConfigs.mockResolvedValue({ layers: [LAYER], ready: true });
    const [r2, r1] = DETAIL.revisions;
    api.opampConfig.mockResolvedValue({ ...DETAIL, revisions: [{ ...r2, revision: 3, current: false, neverLive: true, body: 'agent: off\n' }, r2, { ...r1, body: r2.body }] });
    mount(<AgentsTab />, 'admin');
    await openLayer();
    expect(text()).toContain('Yayına girmedi');
    expect(button('Geri al')).toBeUndefined();
  });

  it('admin: form → önizleme → onaya gönder', async () => {
    api.opampConfigs.mockResolvedValue({ layers: [], ready: true });
    api.previewOpampConfig.mockResolvedValue({ impact, body: 'agent: off\n', fileKey: '20-env-prod.yaml' });
    api.createOpampConfig.mockResolvedValue({ layerId: 'l1', status: 'pending', revision: 0, affected: 3, notified: true });
    mount(<AgentsTab />, 'admin');
    await tick();
    await click('+ Katman');
    const env = Array.from(document.querySelectorAll('[role="dialog"] label')).find(l => l.textContent === 'Ortam')!;
    const input = document.getElementById(env.getAttribute('for')!) as HTMLInputElement;
    act(() => { Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'prod'); input.dispatchEvent(new Event('input', { bubbles: true })); });
    const agent = Array.from(document.querySelectorAll('[role="dialog"] label')).find(l => l.textContent === 'Ajan')!;
    const sel = document.getElementById(agent.getAttribute('for')!) as HTMLSelectElement;
    act(() => { Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!.call(sel, 'off'); sel.dispatchEvent(new Event('change', { bubbles: true })); });
    await click('Önizle');
    expect(document.querySelector('[data-testid="opamp-impact"]')?.textContent).toContain('3 ajan etkilenecek');
    expect(button('Yayınla')).toBeUndefined();
    await click('Onaya gönder');
    expect(api.createOpampConfig).toHaveBeenCalledWith(expect.objectContaining({ scope: 'env', env: 'prod', intent: { agent: 'off' } }));
    expect(text()).toContain('Onaya gönderildi');
  });

  it('bekleyen değişiklik: isteyen onaylayamaz, ikinci yönetici jetonla onaylar', async () => {
    const pend = (mine: boolean): OpampLayerDetail => ({ ...DETAIL, layer: { ...LAYER, pending: { action: 'publish', author: 'ana@example.test', at: 1_700_000_000_000, mine, body: 'agent: off\n' } } });
    api.opampConfigs.mockResolvedValue({ layers: [pend(true).layer], ready: true });
    api.opampConfig.mockResolvedValue(pend(true));
    mount(<AgentsTab />, 'admin');
    await openLayer();
    expect(button('İncele ve onayla')).toBeUndefined();
    expect(button('Geri çek')).toBeDefined();
    expect(button('Düzenle')).toBeUndefined();
    act(() => { root?.unmount(); }); host?.remove();

    api.opampConfig.mockResolvedValue(pend(false));
    api.reviewOpampConfig.mockResolvedValue({ ...pend(false), token: 'jeton', expiresAt: 1 });
    api.approveOpampConfig.mockResolvedValue({ layerId: 'l1', status: 'published', revision: 3, affected: 3, notified: true });
    mount(<AgentsTab />, 'admin');
    await openLayer();
    await click('İncele ve onayla');
    await click('Onayla ve yayınla');
    expect(api.approveOpampConfig).toHaveBeenCalledWith('l1', 'jeton');
    expect(text()).toContain('r3 yayınlandı');
  });
});

describe('AgentConfigPanel', () => {
  const agent = { uid: 'u1', host: 'host-a' } as OpampAgent;
  const cfg: OpampAgentConfig = { managed: true, state: 'rolled_back', wantHash: 'a'.repeat(64), agentSwitch: 'on', hostPending: false, error: 'validate: x',
    layers: [{ id: 'l1', name: 'prod', scope: 'env', fileKey: '20-env-prod.yaml', revision: 2 }] };

  it('durum, hata, katmanlar; kapatma onay ister', async () => {
    api.switchOpampAgent.mockResolvedValue({ layerId: 'h', status: 'published', revision: 1, affected: 1, notified: true });
    mount(<AgentConfigPanel agent={agent} config={cfg} isAdmin />, 'admin');
    await tick();
    expect(text()).toContain('Geri döndü');
    expect(text()).toContain('validate: x');
    expect(text()).toContain('Ortam: prod r2');
    await click('Ajanı kapat');
    expect(api.switchOpampAgent).not.toHaveBeenCalled();
    const ok = await until(() => Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button, [role="dialog"] button')).find(b => b.textContent === 'Ajanı kapat'));
    expect(ok, 'onay penceresi').toBeDefined();
    act(() => { ok!.click(); });
    await tick();
    expect(api.switchOpampAgent).toHaveBeenCalledWith('u1', 'off');
  });

  // S5: applied_hash = last_remote_config_hash; APPLYING / FAILED iken ajanın
  // aldığı hash'tir, çalışan konfig değil.
  it('APPLIED olmayan hash "uygulanan" diye gösterilmez', async () => {
    const want = 'a'.repeat(64);
    for (const configStatus of ['applying', 'failed']) {
      mount(<AgentConfigPanel agent={{ ...agent, configStatus }} config={cfg} appliedHash={want} isAdmin={false} />, 'viewer');
      await tick();
      expect(text()).toContain(`${'a'.repeat(12)} / —`);
      act(() => { root?.unmount(); }); host?.remove();
    }
    mount(<AgentConfigPanel agent={{ ...agent, configStatus: 'applied' }} config={{ ...cfg, state: 'applied' }} appliedHash={want} isAdmin={false} />, 'viewer');
    await tick();
    expect(text()).toContain(`${'a'.repeat(12)} / ${'a'.repeat(12)}`);
  });

  it('viewer düğme görmez; Collector\'da bölüm yok', async () => {
    mount(<><AgentConfigPanel agent={agent} config={cfg} isAdmin={false} /></>, 'viewer');
    await tick();
    expect(text()).toContain('Uzaktan konfig');
    expect(button('Ajanı kapat')).toBeUndefined();
    act(() => { root?.unmount(); }); host?.remove();
    mount(<AgentConfigPanel agent={agent} config={{ ...cfg, managed: false }} isAdmin />, 'admin');
    await tick();
    expect(text()).not.toContain('Uzaktan konfig');
  });
});
