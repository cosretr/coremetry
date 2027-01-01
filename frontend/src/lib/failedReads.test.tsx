// @vitest-environment jsdom
// Okunamayan yardımcı listeler boş görünmez: kancalar `failed` / `unread` döner, seçiciler bunu yazar.
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const h = vi.hoisted(() => ({
  attributeKeys: vi.fn(), annotations: vi.fn(), entityClusters: vi.fn(), entities: vi.fn(), environments: vi.fn(),
}));
vi.mock('@/lib/api', async orig => ({ ...(await orig<typeof import('@/lib/api')>()), api: h }));

import { setUserLang } from '@/lib/i18n';
import { useAttributeKeys } from '@/lib/useAttributeKeys';
import { usePalettePods } from '@/lib/palette/usePaletteNav';
import { useLogsMarkers } from '@/pages/logs/useLogsMarkers';
import { FilterFieldPicker } from '@/components/coremetry/FilterBar/FilterFieldPicker';
import { EnvPicker } from '@/components/EnvPicker';
import { promptModel } from '@/lib/palette/prompt';
import { useNameCompletion } from '@/components/ai/useNameCompletion';
import { CodePanel } from '@/pages/metrics/CodePanel';
import { parseRunError } from '@/lib/metricsExplorer/run';

vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
Element.prototype.scrollIntoView ??= () => {};

let root: Root | null = null;
let host: HTMLElement | null = null;
async function mount(node: ReactNode) {
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={client}><MemoryRouter>{node}</MemoryRouter></QueryClientProvider>); });
}
/** Kancanın son değeri. */
async function probe<T>(use: () => T): Promise<{ readonly cur: T }> {
  const out = { cur: undefined as T };
  const P = () => { out.cur = use(); return null; };
  await mount(<P />);
  return out;
}
const settle = (ms = 0) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
const boom = () => Promise.reject(new Error('HTTP 500: {"error":"boom"}'));

beforeEach(() => { setUserLang('tr'); for (const f of Object.values(h)) f.mockReset(); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = host = null; });

describe('okunamayan yardımcı okumalar', () => {
  it('CoSRE @env: ilk harften önce de okunamadığını söyler', async () => {
    h.environments.mockImplementation(boom);
    const c = await probe(() => useNameCompletion('@env:', 5));
    await settle(250);
    expect(c.cur.failed).toBe(true);
    expect(c.cur.open).toBe(true);
  });
  it('metrik kod kutusu 502\'de düz cümle basar, ham metin yalnız ipucunda', async () => {
    const error = parseRunError(new Error('HTTP 502: {"error":"dial tcp 10.0.0.1"}'));
    await mount(<CodePanel code="up" src="vm" canThanos={false} thanosCluster="" onRun={() => {}} onSrc={() => {}} error={error} onToBuilder={() => {}} />);
    const box = host!.querySelector('.border-status-critical-border')!;
    expect(box.textContent).not.toMatch(/HTTP 502|dial tcp/);
    expect(box.getAttribute('title')).toContain('HTTP 502');
  });
  it('useAttributeKeys: hata failed, boş yanıt değil', async () => {
    h.attributeKeys.mockImplementation(boom);
    const bad = await probe(() => useAttributeKeys());
    await settle(400);
    expect(bad.cur.failed).toBe(true);
    expect(bad.cur.keys.length).toBeGreaterThan(0);
    act(() => root!.unmount());
    h.attributeKeys.mockResolvedValue([]);
    const ok = await probe(() => useAttributeKeys());
    await settle(400);
    expect(ok.cur.failed).toBe(false);
  });

  it('usePalettePods: tek cluster düşse de bulunanlar kalır ve failed olur', async () => {
    h.entityClusters.mockResolvedValue({ clusters: [{ id: 'c1', name: 'cluster-a' }, { id: 'c2', name: 'cluster-b' }] });
    h.entities.mockImplementation((p: { cluster: string }) => (p.cluster === 'c1' ? Promise.resolve({ items: [{ id: 'pod-1' }] }) : boom()));
    const got = await probe(() => usePalettePods('api-pod', true));
    await settle(600);
    expect(got.cur.pods).toHaveLength(1);
    expect(got.cur.failed).toBe(true);
  });

  it('useLogsMarkers: 200 içindeki eksik bölüm yazılır; yalnız yeniden denemede önbellek atlanır', async () => {
    h.annotations.mockResolvedValueOnce({ items: [], failed: ['events'] }).mockResolvedValue({ items: [] });
    const got = await probe(() => useLogsMarkers({ service: 'svc-a', fromNs: 1e18, toNs: 2e18, enabled: true }));
    await settle(20);
    expect(got.cur.unread?.text).toContain('Grafik işaretleri');
    await act(async () => { got.cur.unread!.onRetry(); });
    await settle(20);
    expect(h.annotations.mock.calls).toEqual([['svc-a', 1e18, 2e18], ['svc-a', 1e18, 2e18, true]]);
    expect(got.cur.unread).toBeNull();
  });

  it('FilterFieldPicker: liste okunamadıysa "eşleşme yok" yerine not', async () => {
    const pick = (failed: boolean) => <FilterFieldPicker fields={[]} failed={failed} typeOf={() => 'string' as never} onPick={() => {}} />;
    await mount(pick(true));
    expect(host!.querySelector('[role="alert"]')?.textContent).toContain('Alan listesi okunamadı');
    act(() => root!.unmount());
    await mount(pick(false));
    expect(host!.querySelector('[role="alert"]')).toBeNull();
  });

  it('EnvPicker: okuma hatasında kaybolmaz, boş listede gizlenir', async () => {
    h.environments.mockImplementation(boom);
    await mount(<EnvPicker />);
    await settle(20);
    expect(host!.querySelector('input')).not.toBeNull();
    act(() => root!.unmount());
    h.environments.mockResolvedValue({ environments: [], total: 0 });
    await mount(<EnvPicker />);
    await settle(20);
    expect(host!.querySelector('input')).toBeNull();
  });

  it('komut paleti önerisi: hata "eşleşme yok" demez', () => {
    const base = {
      action: { id: 'a', label: 'A', params: [{ name: 'x', label: 'X', kind: 'id-suggest' }] } as never,
      paramIdx: 0, paramValues: {}, suggestQuery: 'q', suggestResults: [], suggestLoading: false, running: false,
    };
    expect(promptModel({ ...base, suggestFailed: true }).empty).toContain('Arama okunamadı');
    expect(promptModel(base).empty).toContain('No matches');
  });
});
