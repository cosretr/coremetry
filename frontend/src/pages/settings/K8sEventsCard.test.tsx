// @vitest-environment jsdom
// Kubernetes olayları kartı: durum düz cümleyle okunur, "okunamadı" ile "gelmiyor"
// ayrıdır, yazma yalnız admin ve onaylıdır.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '@/test/radixJsdom';
import type { K8sEventsStatus } from '@/lib/types';

const api = vi.hoisted(() => ({
  k8sEventsSettings: vi.fn(async (): Promise<unknown> => null),
  putK8sEventsSettings: vi.fn(async (_on: boolean): Promise<unknown> => null),
}));
vi.mock('@/lib/api', () => ({ api }));
vi.mock('@/lib/i18n', async (orig) => {
  const m = await orig<typeof import('@/lib/i18n')>();
  return { ...m, currentLang: () => 'tr' as const, uiT: (k: string, v?: Parameters<typeof m.uiTIn>[2]) => m.uiTIn('tr', k, v) };
});

import { K8sEventsCard } from './K8sEventsCard';
import { ConfirmGate } from '@/components/coremetry/Confirm';
import { k8sEventsCluster, k8sEventsPollMs, k8sEventsState, k8sEventsWarnings } from './k8sEventsText';

type Cluster = K8sEventsStatus['clusters'][number];
type Over = Partial<Omit<K8sEventsStatus, 'reader' | 'table'>> & { enabled?: boolean; table?: Partial<K8sEventsStatus['table']>; reader?: Partial<K8sEventsStatus['reader']> };
const row = (name: string, over: Partial<Cluster> = {}): Cluster => ({
  id: `c-${name}`, name, state: 'listening', lastContact: '2026-01-02T03:04:05Z', received: 5, flooded: 0, outOfRange: 0,
  rows: 1200, warnings: 30, lastAt: '2026-01-02T03:04:05Z', ...over,
});
const status = ({ enabled = true, table, reader, ...rest }: Over = {}): K8sEventsStatus => ({
  settings: { enabled },
  retention: { value: '14d', isDefault: true, defaultDays: 14, checked: true },
  table: { ready: true, replicas: 2, withTable: 2, checked: true, ...table },
  reader: { known: true, stale: false, updatedAt: '2026-01-02T03:04:05Z', host: 'worker-0', queued: 0, capacity: 10_000, lost: 0, writeFailing: false, ...reader },
  clusters: [row('cluster-a')], statsChecked: true, perMinute: 10_000,
  ...rest,
});

describe('k8sEventsText', () => {
  it.each([
    [status({ enabled: false }), 'Kapalı'],
    [status({ table: { ready: false, withTable: 1 } }), '(1/2)'],
    [status({ clusters: [row('eski', { state: '' })] }), 'API erişimi açık değil'],
    [status({ reader: { known: false } }), 'henüz durum gelmedi'],
    [status({ reader: { stale: true } }), 'durum bildirmiyor'],
    [status(), "1 cluster'ın hepsi dinleniyor"],
    [status({ clusters: [row('a'), row('b', { state: 'unreachable' }), row('eski', { state: '' })] }), "2 cluster'dan 1 tanesi"],
  ])('durum cümlesi %#', (s, want) => { expect(k8sEventsState(s)).toContain(want); });

  it.each(['', 'waiting', 'disabled'] as const)('kaydı kapalı cluster adıyla söylenir (durum "%s")', state => {
    const off = row('cluster-k', { state, errorCode: 'disabled' });
    expect(k8sEventsState(status({ clusters: [off] }))).toContain('kaydı kapalı (cluster-k)');
    expect(k8sEventsCluster(status(), off)).toMatchObject({ bad: false, state: 'okunmuyor: cluster kaydı kapalı' });
    expect(k8sEventsState(status({ clusters: [row('a'), off] }))).toContain("1 cluster'ın hepsi");
  });

  it('yoklama: sonuç beklenirken 10 s, yerindeyken 30 s', () => {
    expect(k8sEventsPollMs(undefined)).toBe(10_000);
    expect(k8sEventsPollMs(status({ clusters: [row('a', { state: 'waiting' })] }))).toBe(10_000);
    expect(k8sEventsPollMs(status())).toBe(30_000);
    expect(k8sEventsPollMs(status({ enabled: false }))).toBe(30_000);
  });

  it('uyarı yalnız sapmada', () => {
    expect(k8sEventsWarnings(status())).toEqual([]);
    const w = k8sEventsWarnings(status({ statsChecked: false, reader: { writeFailing: true, lost: 2 }, clusters: [row('a', { flooded: 1500, outOfRange: 4 })] }));
    expect(w.map(x => x.lost)).toEqual([false, true, true, false, false]);
    expect(w[2].text).toContain('a: 1.500 olay');
  });

  it('cluster satırı: neden düz cümle; işçi susmuşsa "dinleniyor" denmez', () => {
    const denied = row('a', { state: 'no_permission', errorCode: 'no_permission', status: 403, error: 'HAM METİN' });
    expect(k8sEventsCluster(status(), denied)).toMatchObject({ bad: true, state: expect.stringContaining("token'ın olayları okuma yetkisi yok (HTTP 403) · son bağlantı") });
    expect(k8sEventsCluster(status(), denied).state).not.toContain('HAM');
    expect(k8sEventsCluster(status(), row('a', { state: 'unreachable', error: 'HAM METİN' })).state).toContain('HAM METİN');
    expect(k8sEventsCluster(status(), row('a', { state: 'waiting', errorCode: 'token_ref' }))).toMatchObject({ bad: true, state: expect.stringContaining('token referansı kullanılamıyor') });
    expect(k8sEventsCluster(status(), row('a', { state: 'waiting', errorCode: 'waiting', error: 'HAM' }))).toMatchObject({ bad: false, state: 'bağlanılmadı' });
    expect(k8sEventsCluster(status(), row('a', { rows: 0 })).stats).toBe('son 24 saatte kayıt yok');
    expect(k8sEventsCluster(status({ reader: { stale: true } }), row('a')).state).toBe('durumu bilinmiyor');
    expect(k8sEventsCluster(status({ statsChecked: false }), row('a')).stats).toBe('');
  });
});

let host: HTMLDivElement | null = null; let root: Root | null = null;
const tick = async (n = 3) => { for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };
async function render(isAdmin: boolean, s: K8sEventsStatus) {
  api.k8sEventsSettings.mockResolvedValue(s);
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><QueryClientProvider client={qc}><ConfirmGate><K8sEventsCard isAdmin={isAdmin} /></ConfirmGate></QueryClientProvider></MemoryRouter>); });
  await tick();
  return host;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = ''; vi.clearAllMocks(); });
const box = () => document.querySelector<HTMLButtonElement>('[data-testid="k8s-events-card"] [role="checkbox"]')!;

describe('K8sEventsCard', () => {
  it('cluster satırlarını ve saklamayı gösterir; admin olmayan değiştiremez', async () => {
    const el = await render(false, status());
    expect(el.textContent).toContain('cluster-a');
    expect(el.textContent).toContain('1.200 kayıt, 30 uyarı');
    expect(el.textContent).toContain('14 gün (varsayılan)');
    expect(box().disabled).toBe(true);
    expect(el.querySelector('a[href="/settings/retention"]')).toBeNull();
  });

  it('saklama okunamadıysa varsayılan süre gerçekmiş gibi yazılmaz', async () => {
    const el = await render(true, status({ retention: { value: '14d', isDefault: true, defaultDays: 14, checked: false } }));
    expect(el.textContent).toContain('okunamadı');
    expect(el.textContent).not.toContain('14 gün');
    await act(async () => { box().click(); }); await tick();
    expect(document.querySelector('[role="alertdialog"]')?.textContent).not.toContain('14 gün');
  });

  it('yenileme düşerse son okunan durum güncelmiş gibi gösterilmez', async () => {
    const el = await render(true, status());
    api.k8sEventsSettings.mockRejectedValue(new Error('HTTP 502: bad gateway'));
    await act(async () => { [...el.querySelectorAll('button')].find(b => b.textContent === 'Yenile')!.click(); }); await tick();
    expect(el.textContent).toContain('Durum yenilenemedi');
    expect(el.textContent).toContain('cluster-a');
  });

  it('kapatma onayı olayların yazılmayacağını söyler; vazgeçince istek gitmez', async () => {
    const el = await render(true, status());
    api.putK8sEventsSettings.mockResolvedValue(status({ enabled: false }));
    await act(async () => { box().click(); }); await tick();
    expect(document.querySelector('[role="alertdialog"]')?.textContent).toContain('olayı okunmaz');
    await act(async () => { document.querySelector<HTMLButtonElement>('[data-confirm-cancel]')!.click(); }); await tick();
    expect(api.putK8sEventsSettings).not.toHaveBeenCalled();
    await act(async () => { box().click(); }); await tick();
    const ok = [...document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')].find(b => b.textContent === 'Kapat')!;
    await act(async () => { ok.click(); }); await tick();
    expect(api.putK8sEventsSettings).toHaveBeenCalledWith(false);
    expect(el.querySelector('[data-testid="k8s-events-state"]')?.textContent).toContain('Kapalı');
  });
});
