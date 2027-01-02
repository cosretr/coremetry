// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { STORAGE_KEYS } from '@/lib/storage';
import { AgentInstallGuide } from './AgentInstallGuide';
import { AgentPromoGate } from './AgentPromoGate';
import { agentPromoSeenKey, isAgentPromoCandidate } from './agentPromo';

const tour = vi.hoisted(() => ({ value: {} as Record<string, unknown> }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { id: 'u1', role: 'viewer' } }) }));
vi.mock('@/features/tour/queries', () => ({ useTourStateQuery: () => tour.value }));
(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

const base = { uid: 'u1', pathname: '/services', search: '', seen: false, allowed: true, tourStartedInTab: false };
const DONE = { isPending: false, data: { status: 'done', version: 1, at: 1, newUser: false, enabled: true } };

describe('isAgentPromoCandidate', () => {
  it.each([
    ['giriş sayfası', {}, true],
    ['daha önce kapatıldı', { seen: true }, false],
    ['oturum yok', { uid: '' }, false],
    ['rolün izni yok', { allowed: false }, false],
    ['tur bu sekmede başladı', { tourStartedInTab: true }, false],
    ['mailden açılan trace', { pathname: '/trace' }, false],
    ['Problem listesi', { pathname: '/inbox' }, false],
  ])('%s', (_n, over, want) => expect(isAgentPromoCandidate({ ...base, ...over })).toBe(want));
});

describe('AgentPromoGate', () => {
  let root: Root; let box: HTMLDivElement;
  beforeEach(() => { localStorage.clear(); sessionStorage.clear(); tour.value = DONE; box = document.createElement('div'); document.body.append(box); root = createRoot(box); });
  afterEach(() => { act(() => root.unmount()); box.remove(); });
  const mount = async () => {
    await act(async () => { root.render(<MemoryRouter initialEntries={['/services']}><AgentPromoGate allowed /></MemoryRouter>); });
    await act(async () => { await import('./AgentPromoDialog'); await new Promise(r => setTimeout(r, 0)); });
  };
  const dialog = () => document.querySelector('[role="dialog"]');

  it('IIS metnini ve kurulum sayfasının bağlantısını gösterir', async () => {
    await mount();
    expect(dialog()?.textContent).toContain('IIS');
    expect(dialog()?.querySelector('a')?.getAttribute('href')).toBe('/hosts/install');
  });
  it('kapatınca bir daha açılmaz', async () => {
    await mount();
    const btn = [...dialog()!.querySelectorAll('button')][0];
    await act(async () => { btn.click(); });
    expect(dialog()).toBeNull();
    expect(localStorage.getItem(agentPromoSeenKey('u1'))).toBe('1');
  });
  it('rehberli tur başlayacaksa beklenir ve görüldü sayılmaz', async () => {
    tour.value = { isPending: false, data: { status: 'none', version: 0, at: 0, newUser: true, enabled: true } };
    await mount();
    expect(dialog()).toBeNull();
    expect(localStorage.getItem(agentPromoSeenKey('u1'))).toBeNull();
  });
  it('tur durumu okunamazsa popup yine açılır', async () => {
    tour.value = { isPending: false, data: undefined };
    await mount();
    expect(dialog()).not.toBeNull();
  });
  it('kullanıcı anahtarı kayıtlı önekten gelir', () => expect(agentPromoSeenKey('a')).toBe(`${STORAGE_KEYS.agentPromoSeen}.a`));

  it.each([[true, 1], [false, 0]])('paket düğmesi yalnız yöneticiye çizilir (admin=%s)', async (isAdmin, n) => {
    await act(async () => { root.render(<MemoryRouter><AgentInstallGuide isAdmin={isAdmin} /></MemoryRouter>); });
    expect(box.querySelectorAll('a[href="/settings/agents"]')).toHaveLength(n);
    expect(box.textContent).toContain('coremetry-agent.exe install');
  });
});
