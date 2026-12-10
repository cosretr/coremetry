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
