// @vitest-environment jsdom
// Clusters › Pods — v0.10.2622: "Hazır olma süresi" sıralanabilir sayısal
// kolon; tanım başlığın ipucunda, bilinmeyen değer soluk "—".
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { settleUntil } from '@/test/actWait';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ClusterPodRow } from '@/lib/types';

const m = vi.hoisted(() => ({ pods: [] as unknown[] }));
const calls = vi.hoisted(() => ({
  clusterSources: async () => ({ clusters: ['c1'] }),
  clusterSummary: async (cluster: string) => ({ cluster }),
  clusters: async () => ({ clusters: ['c1'] }),
  clusterNodes: async (cluster: string) => ({ cluster, nodes: [], count: 0 }),
  clusterPods: async (cluster: string) => ({ cluster, pods: m.pods, count: m.pods.length }),
  clusterNamespaces: async (cluster: string) => ({ cluster, namespaces: [], count: 0 }),
  clusterDeployments: async (cluster: string, namespace: string) => ({ cluster, namespace, deployments: [], count: 0 }),
}));
vi.mock('@/lib/i18n', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, useLang: () => 'tr' };
});
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>), ...calls } };
});

import ClustersPage from './Clusters';

const pod = (name: string, readySeconds?: number): ClusterPodRow => ({
  cluster: 'c1', namespace: 'shop', pod: name, cpuCores: 1, memBytes: 1, restarts: 0, readySeconds,
});

let host: HTMLElement | null = null;
let root: Root | null = null;
let qc: QueryClient;
async function mount(url: string): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <ClustersPage />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await settleUntil(() => qc.isFetching() === 0 && !!host?.querySelector('tbody tr')
    && !host.querySelector('tr[data-dt-state="loading"]'), 'Clusters pod tablosu yerleşti');
  return host!;
}
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
  try { localStorage.clear(); } catch { /* jsdom */ }
});

describe('Clusters › Pods — hazır olma süresi (v0.10.2622)', () => {
  it('başlık TR, tanım ipucunda; değer biçimli, bilinmeyen "—"', async () => {
    m.pods = [pod('api-1', 42), pod('api-2')];
    const el = await mount('/clusters?cluster=c1&section=pods');
    const tip = [...el.querySelectorAll('thead th span[title]')].find(s => s.textContent === 'Hazır olma süresi');
    expect(tip).toBeTruthy();
    expect(tip!.getAttribute('title')).toContain('restart');
    const rowText = (name: string) => [...el.querySelectorAll('tbody tr')].find(tr => tr.textContent?.includes(name))?.textContent ?? '';
    expect(rowText('api-1')).toContain('42 sn');
    const unknown = [...el.querySelectorAll('tbody tr')].find(tr => tr.textContent?.includes('api-2'))
      ?.querySelector('span.cell-empty[title^="Bilinmiyor"]');
    expect(unknown?.textContent).toBe('—');
  });
});

describe('Clusters › Pods — limit yüzdesi, sıra, Hazır sütunu', () => {
  const heads = (el: HTMLElement) => [...el.querySelectorAll('thead th')].map(h => (h.textContent ?? '').replace(/[↕↑↓⋯\s]/g, ''));
  const names = (el: HTMLElement) => [...el.querySelectorAll('tbody tr')].map(tr => /(api|cart)-\d/.exec(tr.textContent ?? '')?.[0]);

  it('sorunlu pod önde, ötekiler CPU sırasında; yüzde ayrı ve kısalmayan parçada', async () => {
    m.pods = [
      { ...pod('api-1'), cpuCores: 0.19 }, { ...pod('api-2'), cpuCores: 0.204, cpuPct: 14, memPct: 66 },
      { ...pod('cart-1'), cpuCores: 0.021, cpuPct: 1, memPct: 94, restarts: 17, lastTermReason: 'OOMKilled' },
    ];
    const el = await mount('/clusters?cluster=c1&section=pods');
    expect(names(el)).toEqual(['cart-1', 'api-2', 'api-1']);
    const [cpu, mem] = [...el.querySelectorAll('tbody tr:first-child .truncate + .shrink-0')];
    expect([cpu.textContent, mem.textContent]).toEqual(['%1', '%94']);
    expect([cpu, mem].map(c => c.firstElementChild!.className)).toEqual(['cell-faint', 'cell-err']);
    expect(mem.parentElement!.getAttribute('title')).toContain('94');
  });

  it('Hazır: değer yokken çizilmez; namespace seçilince ve "Tüm kolonlar"da durur', async () => {
    m.pods = [pod('api-1')];
    let el = await mount('/clusters?cluster=c1&section=pods');
    expect(heads(el)).not.toContain('Hazır');
    const all = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Tüm kolonlar'))!;
    act(() => all.click());
    expect(heads(el)).toContain('Hazır');
    act(() => root!.unmount()); host!.remove();
    m.pods = [{ ...pod('api-1'), containers: 2, readyContainers: 1 }];
    el = await mount('/clusters?cluster=c1&section=pods&namespace=shop');
    expect(heads(el)).toContain('Hazır');
    expect(el.textContent).toContain('1/2');
  });
});
