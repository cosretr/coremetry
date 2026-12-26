// @vitest-environment jsdom
// v0.10.2720 — başlıktaki "Kronik hata" cümlesi ve oranının kaynağı; endpoint'i
// olmayan serviste operasyonların ikinci kez çizilmemesi.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
const m = vi.hoisted(() => ({ red: vi.fn() }));
vi.mock('@/lib/api', async orig => {
  const o = await orig<typeof import('@/lib/api')>();
  return { ...o, api: { ...o.api, servicesRedMetric: m.red } };
});

import { Header } from './frame';
import { useServiceErrorRate } from './data';
import { withErrorRate, type Health } from './health';
import type { TrioNav } from './nav';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const nav = {
  state: { kind: 'service', id: 'svc-a', scope: [], t: null, panel: '' }, keep: { range: '1h' }, keepQs: '',
  href: () => '/x', hopHref: () => '/x', go: () => {},
} as unknown as TrioNav;
const NONE: Health = { state: 'none', problems: [] };
const W = { from: 0, to: 3600e9, env: 'uat' };

let host: HTMLDivElement;
let root: Root;
async function mount(el: ReactNode): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root.render(<QueryClientProvider client={qc}><MemoryRouter>{el}</MemoryRouter></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host;
}
beforeEach(() => { m.red.mockReset(); });
afterEach(() => { act(() => { root.unmount(); }); host.remove(); });

function Rate({ enabled = true, span, cluster = '' }: { enabled?: boolean; span?: number; cluster?: string }) {
  const r = useServiceErrorRate('svc-a', { ...W, cluster }, enabled, span);
  return <>{`${r.pct}${r.fromSpans ? ' span' : ''}`}</>;
}

describe('kronik hata', () => {
  const head = (health: Health) => <Header nav={nav} env="" head={{ name: 'svc-a', health, kpis: [], stack: [] }} />;
  it('başlık cümlesi: açık Problem yok ama hata %12', async () => {
    expect((await mount(head(withErrorRate(NONE, 12)))).querySelector('.trio-hd')!.textContent).toBe('Kronik hata %12, açık Problem yok');
  });
  it('eşik altında eski cümle', async () => {
    expect((await mount(head(withErrorRate(NONE, 2)))).querySelector('.trio-hd')!.textContent).toBe('Açık Problem yok');
  });
  it('oran önce metrikten; metrikte servis yoksa span', async () => {
    m.red.mockResolvedValue({ services: { 'svc-a': { errorRate: 12 } } });
    expect((await mount(<Rate span={1} />)).textContent).toBe('12');
    expect(m.red).toHaveBeenCalledWith({ from: 0, to: 3600e9 }, ['svc-a'], { env: 'uat', cluster: '' });
    act(() => { root.unmount(); }); host.remove();
    m.red.mockResolvedValue({ services: {} });
    expect((await mount(<Rate span={7} />)).textContent).toBe('7 span');
    act(() => { root.unmount(); }); host.remove();
    m.red.mockResolvedValue({ source: '', services: {}, notes: ['VM değil'] });
    expect((await mount(<Rate span={7} />)).textContent).toBe('7 span');
  });
  it('metrik okunamadıysa örneklenmiş span oranına düşmez', async () => {
    m.red.mockRejectedValue(new Error('502'));
    const el = await mount(<Rate span={17} />);
    await vi.waitFor(() => expect(m.red).toHaveBeenCalledTimes(2), { timeout: 5000 }); // retry: 1
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
    expect(el.textContent).toBe('null');
    act(() => { root.unmount(); }); host.remove();
    m.red.mockResolvedValue({ source: 'vm', services: {}, notes: ['http: istek sayısı okunamadı'] });
    expect((await mount(<Rate span={17} />)).textContent).toBe('null');
  });
  it('span oranı başlıkta kaynağını yazar', async () => {
    const hd = (await mount(head(withErrorRate(NONE, 12, true)))).querySelector<HTMLElement>('.trio-hd')!;
    expect(hd.textContent).toBe('Kronik hata %12 (span), açık Problem yok');
    expect(hd.title).toContain("bütün span'lerden");
  });
  it('cluster seçiliyken oran ona daralır; metrikte yoksa bütün cluster\'ların span oranı yazılmaz', async () => {
    m.red.mockResolvedValue({ services: {} });
    expect((await mount(<Rate span={7} cluster="c1" />)).textContent).toBe('null');
    expect(m.red).toHaveBeenCalledWith({ from: 0, to: 3600e9 }, ['svc-a'], { env: 'uat', cluster: 'c1' });
  });
  it('açık Problem varken okumaz', async () => {
    expect((await mount(<Rate enabled={false} span={7} />)).textContent).toBe('null');
    expect(m.red).not.toHaveBeenCalled();
  });
});

it('Genel sekmesi ikinci operasyon kartını çizmez, tek cümle yazar', () => {
  const src = readFileSync(join(__dirname, 'ServicePage.tsx'), 'utf8');
  expect(src).not.toContain('<OpsCard');
  expect(src).toContain("'ov.ep.emptyOps' : 'ov.ep.empty'");
});
