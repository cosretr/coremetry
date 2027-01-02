// @vitest-environment jsdom
// v0.10.2721 (H9) — pod kartı: yalnız gelen istek; bilinmeyen sayı "—"; K8s dışı
// serviste "Host'lar" ve host sayfası; bütün span'lerin sayısı yan panelde.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { ServicePodRow } from '@/lib/types';
import type { TrioNav } from './nav';

vi.mock('@/lib/i18n', async orig => {
  const o = await orig<typeof import('@/lib/i18n')>();
  return { ...o, useLang: () => 'tr' as const, useT: () => (k: string) => o.t(k, 'tr') };
});
const layer = vi.hoisted(() => ({ enabled: true, clusters: [] as object[] }));
vi.mock('@/lib/queries', async orig => ({
  ...(await orig<typeof import('@/lib/queries')>()),
  useEntityEnabled: () => ({ enabled: layer.enabled, loading: false, clusters: layer.clusters }),
}));

import { podPanel, podRowsFromService } from './rows';
import { ServicePodsCard, hostPageHref } from './ServicePodsCard';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const RANGE = { preset: '1h' } as const;
const pod = (p: Partial<ServicePodRow>): ServicePodRow => ({
  cluster: 'c1', namespace: 'shop', pod: 'api-1', service: 'svc-a', spans: 0, errors: 0, avgMs: 0,
  firstSeen: '2026-12-25T10:00:00Z', lastSeen: '2026-12-25T11:00:00Z', ...p,
});
const nav = {
  state: { panel: '' }, keep: { range: '1h' }, keepQs: '',
  href: (o: { tab?: string }) => `/e/x?tab=${o.tab ?? ''}`, hopHref: (k: string, id: string) => `/hop/${k}/${id}`, go: () => {},
} as unknown as TrioNav;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(el: ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter>{el}</MemoryRouter>); });
  return host;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; layer.enabled = true; layer.clusters = []; localStorage.clear(); });

const card = (rows: ServicePodRow[], over: Partial<Parameters<typeof ServicePodsCard>[0]> = {}) => mount(
  <ServicePodsCard nav={nav} rows={podRowsFromService(rows, 60)} hosts={{ names: [], isPending: false }}
    pending={false} error={false} scoped={false} cluster="" unappliedEnv="" range={RANGE} nowMs={Date.parse('2026-12-25T11:01:00Z')} {...over} />);
const cells = (el: HTMLElement) => [...el.querySelectorAll('tbody tr:first-child td')].map(td => td.textContent ?? '');

describe('pod satırı — gelen istek', () => {
  it('1 istek + 20 DB çağrısı olan pod "1 istek" sayar; bütün span\'ler ayrı alanda', () => {
    const [r] = podRowsFromService([pod({ spans: 21, errors: 5, avgMs: 3, entryKnown: true, entrySpans: 1, entryErrors: 1, entryAvgMs: 40 })], 1);
    expect(r).toMatchObject({ rps: 1, errPct: 100, avgMs: 40 });
    expect(r.all).toMatchObject({ rps: 21, avgMs: 3 });
  });
  it('okunamadı ya da ilk 200\'ün dışında: "—", 0 değil; gerçek sıfır 0', () => {
    const [unknown, zero] = podRowsFromService([pod({ spans: 21 }), pod({ pod: 'api-2', spans: 9, entryKnown: true })], 60);
    expect(unknown).toMatchObject({ rps: null, errPct: null, avgMs: null });
    expect(zero).toMatchObject({ rps: 0, errPct: null });
    expect(cells(card([pod({ spans: 21 })])).slice(3, 5)).toEqual(['—', '—']);
  });
  it('kıyas gelen isteklerin ortalamasından: DB çağrısı çok olan pod yavaş görünmez', () => {
    const rows = podRowsFromService([
      pod({ entryKnown: true, entrySpans: 5, entryAvgMs: 200, avgMs: 10 }),
      pod({ pod: 'api-2', entryKnown: true, entrySpans: 5, entryAvgMs: 100, avgMs: 10 }),
    ], 60);
    expect(rows[0].ratio).toBe(2);
  });
  it('yan panel: "Gelen istekler" ve "Bütün span\'ler" ayrı', () => {
    const [r] = podRowsFromService([pod({ spans: 1260, errors: 126, entryKnown: true, entrySpans: 60 })], 60);
    const text = mount(podPanel(nav, r, 60, 'Pod').body).textContent!;
    expect(text).toMatch(/Gelen istekler.*1\/sn.*Bütün span'ler.*21\/sn.*%10/);
  });
});

describe('başlık ve bağlantı — pod / host / karışık', () => {
  const title = (el: HTMLElement) => el.querySelector('h2')!.textContent;
  const link = (el: HTMLElement, name: string) => [...el.querySelectorAll('a')].find(a => a.textContent === name)?.getAttribute('href');
  it('K8s serviste Pod\'lar, ad pod sayfasına', () => {
    const el = card([pod({})]);
    expect(title(el)).toBe("Pod'lararalıkta 1 görüldü");
    expect(link(el, 'api-1')).toMatch(/^\/hop\/pod\//);
  });
  it('K8s dışı serviste Host\'lar, ad host sayfasına, aynı sekiz sütun', () => {
    const el = card([pod({ pod: 'app-win-01', cluster: '', namespace: '' })], { hosts: { names: ['app-win-01'], isPending: false } });
    expect(title(el)).toBe("Host'lar1");
    expect(link(el, 'app-win-01')).toBe(hostPageHref('app-win-01', RANGE));
    expect(el.querySelectorAll('thead th')).toHaveLength(8);
  });
  it('karışık: ikisi de; her ad kendi sayfasına', () => {
    const el = card([pod({}), pod({ pod: 'app-win-01' })], { hosts: { names: ['app-win-01'], isPending: false } });
    expect(title(el)).toBe("Pod'lar ve host'lararalıkta 1 görüldü · 1 host");
    expect(link(el, 'api-1')).toMatch(/^\/hop\/pod\//);
    expect(link(el, 'app-win-01')).toContain('host');
  });
  it('trace yoksa varlık modelindeki host adları; Altyapı bağlantısı', () => {
    const el = card([], { hosts: { names: ['app-win-01', 'app-win-02'], isPending: false } });
    expect(title(el)).toContain("Host'lar2");
    expect(el.querySelector('table')).toBeNull();
    expect(link(el, 'app-win-02')).toBe(hostPageHref('app-win-02', RANGE));
    expect(link(el, 'İşlemci ve bellek: Altyapı →')).toContain('tab=altyapi');
  });
});

describe('okuma hatası "yok" demez', () => {
  it('hata → okunamadı, "pod görülmedi" değil (cluster listesi de okunamasa)', () => {
    layer.enabled = false;
    const text = card([], { error: true }).textContent;
    expect(text).toContain('Okunamadı. Serviste veri olmadığı anlamına gelmez.');
    expect(text).not.toContain('Bu aralıkta pod görülmedi.');
  });
});

describe('kapsam (H8) — cluster süzülür, ortam uygulanamadığını söyler', () => {
  const two = [pod({}), pod({ pod: 'api-2', cluster: 'c2' })];
  const names = (el: HTMLElement) => [...el.querySelectorAll('tbody tr td:first-child')].map(td => td.textContent);
  it('?cluster=c2: yalnız o cluster\'ın pod\'ları, sayı da ona göre', () => {
    const el = card(two, { cluster: 'c2' });
    expect(names(el)).toEqual(['api-2']);
    expect(el.querySelector('h2')!.textContent).toBe("Pod'lararalıkta 1 görüldü");
  });
  it('kaydın ikinci span değeri seçiliyse birleşmiş satır düşmez', () => {
    layer.clusters = [{ id: 'cid', name: 'prod', spanClusterValue: 'c1', spanClusterValues: ['c1', 'c1-eski'] }];
    expect(names(card([pod({ clusterId: 'cid' }), pod({ pod: 'api-2', cluster: 'c2' })], { cluster: 'c1-eski' }))).toEqual(['api-1']);
  });
  it('seçili cluster\'da pod yoksa cümle bunu söyler', () => {
    expect(card(two, { cluster: 'c3' }).textContent).toContain("Seçili cluster'da bu aralıkta pod görülmedi.");
  });
  it('ortam seçiliyken başlık "tüm ortamlar"; seçili değilken not yok', () => {
    expect(card(two, { unappliedEnv: 'uat' }).querySelector('h2')!.textContent).toContain('tüm ortamlar');
    act(() => { root?.unmount(); }); host?.remove();
    expect(card(two).textContent).not.toContain('tüm ortamlar');
  });
});
