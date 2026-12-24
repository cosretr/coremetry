// @vitest-environment jsdom
// EntityViewGate — v0.10.2498: kurulum anahtarı kapalı = klasik sayfa BAYT BAYT
// aynı (kapı DOM düğümü eklemez, yeni parçayı / isteği başlatmaz); açık = yeni
// sayfa; yalnız çizilemeyen adres klasik sayfaya düşer.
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
import { EntityTrioEnabledCtx } from '@/lib/entityView';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const fetchSpy = vi.fn();

function Classic() {
  return <section className="svc-head"><h1>classic</h1><p>body</p></section>;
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
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(trioLoads.n).toBe(before);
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
  // v0.10.2694 — düğme kalktı: eskiden "classic" seçmiş tarayıcı orada sıkışmaz.
  it('açık + depoda eski "classic" tercihi → yine yeni sayfa', async () => {
    feature.on = true;
    localStorage.setItem('coremetry.entity.view', 'classic');
    localStorage.setItem('entity.view', 'classic');
    const h = await mount('/service?name=svc-a', <EntityViewGate kind="service"><Classic /></EntityViewGate>);
    expect(h.querySelector('[data-testid="trio"]')).not.toBeNull();
  });
  it('açık ama adres yeni görünümde çizilemiyor (şekil kipi) → klasik', async () => {
    feature.on = true;
    const h = await mount('/endpoint?service=svc-a&path=/v1/:id&sig=1', <EntityViewGate kind="endpoint"><Classic /></EntityViewGate>);
    expect(h.querySelector('[data-testid="trio"]')).toBeNull();
    expect(h.textContent).toContain('classic');
  });
});
