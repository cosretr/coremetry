// @vitest-environment jsdom
// EntityViewGate — v0.10.2498: kurulum anahtarı kapalı = klasik sayfa BAYT BAYT
// aynı (kapı DOM düğümü eklemez, yeni parçayı / isteği başlatmaz); açık = yeni
// sayfa; tarayıcı tercihi ve çizilemeyen adres klasik sayfaya düşer.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { Suspense } from 'react';

const trioLoads = vi.hoisted(() => ({ n: 0 }));
const feature = { on: false };
vi.mock('@/features/entityTrio', () => {
  trioLoads.n++;
  return { default: ({ kind }: { kind: string }) => <main data-testid="trio">new {kind}</main> };
});

import { EntityViewGate } from './EntityViewGate';
import { EntityViewSwitch } from './EntityViewSwitch';
import { EntityTrioEnabledCtx, resetEntityViewPrefForTest, writeEntityViewPref } from '@/lib/entityView';
import { STORAGE_KEYS } from '@/lib/storage';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const fetchSpy = vi.fn();

function Classic() {
  return <section className="svc-head"><h1>classic</h1><EntityViewSwitch kind="service" to="new" /><p>body</p></section>;
}
async function mount(url: string, node: React.ReactNode) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => { root!.render(<EntityTrioEnabledCtx.Provider value={feature.on}><MemoryRouter initialEntries={[url]}><Suspense fallback={<i>loading</i>}>{node}</Suspense></MemoryRouter></EntityTrioEnabledCtx.Provider>); });
  await act(async () => { await Promise.resolve(); });
  return host;
}
const mem = new Map<string, string>();
function stubStorage() {
  mem.clear();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => mem.get(k) ?? null,
    setItem: (k: string, v: string) => { mem.set(k, String(v)); },
    removeItem: (k: string) => { mem.delete(k); },
  });
}
beforeEach(stubStorage);
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  feature.on = false;
  resetEntityViewPrefForTest();
  vi.unstubAllGlobals();
  fetchSpy.mockReset();
});

describe('EntityViewGate', () => {
  it('kapı giriş paketinde: düğme / radix / katalog içe aktarmaz', () => {
    const src = readFileSync(resolve(__dirname, 'EntityViewGate.tsx'), 'utf8');
    const imports = [...src.matchAll(/from '([^']+)'/g)].map(m => m[1]);
    expect(imports.sort()).toEqual(['@/lib/entityView', 'react', 'react-router']);
  });
  it('kapalı = aynı: kapılı çıktı kapısız klasik sayfayla bayt bayt aynı, istek ve yeni parça yok', async () => {
    vi.stubGlobal('fetch', fetchSpy);
    const before = trioLoads.n;
    const bare = (await mount('/service?name=svc-a', <Classic />)).innerHTML;
    act(() => { root?.unmount(); }); host?.remove();
    const gated = (await mount('/service?name=svc-a', <EntityViewGate kind="service"><Classic /></EntityViewGate>)).innerHTML;
    expect(gated).toBe(bare);
    expect(gated).not.toContain('entity-view-');
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(trioLoads.n).toBe(before);
  });
  it('kapalıyken tarayıcıda "yeni" tercihi dursa da klasik', async () => {
    writeEntityViewPref('new');
    const h = await mount('/pod?cluster=c-1&namespace=ns&pod=p-1', <EntityViewGate kind="pod"><Classic /></EntityViewGate>);
    expect(h.querySelector('[data-testid="trio"]')).toBeNull();
    expect(h.textContent).toContain('classic');
  });
  it('açık = yeni sayfa (üç rota türü)', async () => {
    feature.on = true;
    for (const [kind, url] of [['service', '/service?name=svc-a'], ['endpoint', '/endpoint?service=svc-a&path=/v1/x'], ['pod', '/pod?cluster=c-1&namespace=ns&pod=p-1']] as const) {
      const h = await mount(url, <EntityViewGate kind={kind}><Classic /></EntityViewGate>);
      expect(h.querySelector('[data-testid="trio"]')?.textContent).toBe(`new ${kind}`);
      expect(h.textContent).not.toContain('classic');
      act(() => { root?.unmount(); }); h.remove();
    }
  });
  it('açık + tarayıcı tercihi klasik → klasik sayfa ve "Yeni görünüm" bağlantısı; tıklayınca yeni sayfa', async () => {
    feature.on = true;
    writeEntityViewPref('classic');
    const h = await mount('/service?name=svc-a', <EntityViewGate kind="service"><Classic /></EntityViewGate>);
    expect(h.querySelector('[data-testid="trio"]')).toBeNull();
    const btn = h.querySelector<HTMLButtonElement>('[data-testid="entity-view-new"]');
    expect(btn).not.toBeNull();
    await act(async () => { btn!.click(); });
    await act(async () => { await Promise.resolve(); });
    expect(h.querySelector('[data-testid="trio"]')).not.toBeNull();
    expect(localStorage.getItem(STORAGE_KEYS.entityView)).toBeNull();
  });
  it('"Klasik görünüm" tercihi yazar; adres değişmez', async () => {
    feature.on = true;
    const h = await mount('/service?name=svc-a', <EntityViewSwitch kind="service" to="classic" />);
    await act(async () => { h.querySelector<HTMLButtonElement>('[data-testid="entity-view-classic"]')!.click(); });
    expect(localStorage.getItem(STORAGE_KEYS.entityView)).toBe('classic');
  });
  it('açık ama adres yeni görünümde çizilemiyor (şekil kipi) → klasik, "Yeni görünüm" bağlantısı yok', async () => {
    feature.on = true;
    const h = await mount('/endpoint?service=svc-a&path=/v1/:id&sig=1',
      <EntityViewGate kind="endpoint"><section><h1>classic</h1><EntityViewSwitch kind="endpoint" to="new" /></section></EntityViewGate>);
    expect(h.textContent).toContain('classic');
    expect(h.querySelector('[data-testid="entity-view-new"]')).toBeNull();
  });
});
