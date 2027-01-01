// @vitest-environment jsdom
// 2027-01-02 — tarayıcı bulgusu: kaynak listesi ya da servis bilgisi okunamazken kendiliğinden
// açılan pod listesi aynı sorguyu yeniden başlatıyor, üst kapı gövdeyi söküyor, istekler durmuyordu
// (22 sn'de 53). Burada pod listesi GERÇEK bileşendir; istek sayısı sabitlenir.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ fail: '' as '' | 'sources' | 'metadata', sources: 0, metadata: 0 }));
vi.mock('@/lib/api', async orig => {
  const mod = await orig<Record<string, unknown>>();
  const pod = { cluster: 'c1', namespace: 'ns1', pod: 'odd-1', service: 'orders', spans: 10, errors: 0, avgMs: 5, firstSeen: '', lastSeen: '',
    statusKnown: true, phase: 'Running', restarts: 0, cpuCores: 0.4, memBytes: 10 };
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    servicesMetadata: async () => { m.metadata++; if (m.fail === 'metadata') throw new Error('500 metadata'); return {}; },
    clusterSources: async () => { m.sources++; if (m.fail === 'sources') throw new Error('500 cluster-sources'); return { clusters: ['c1'] }; },
    clusterPods: async (cluster: string) => ({ cluster, pods: [], count: 0 }),
    clusterDeployments: async () => ({ deployments: [], count: 0 }),
    serviceWorkloads: async () => ({ workloads: [] }),
    clusters: async () => ({ clusters: [] }),
    entityClusters: async () => ({ clusters: [] }),
    entityNeighbours: async () => ({ hosts: [] }),
    servicePods: async () => ({ service: 'orders', pods: [pod] }),
  } };
});
vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig()));
vi.mock('./ServiceKafkaClientsPanel', () => ({ ServiceKafkaClientsPanel: () => null }));
vi.mock('@/pages/clusters/MetricArea', () => ({ MetricArea: () => null }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => null }));
vi.mock('./PodJmxInline', () => ({ PodJmxInline: () => null }));
vi.mock('./RuntimeCharts', () => ({ RuntimeCharts: () => null, familyOf: () => null }));

import { ServiceInfraTab } from './ServiceInfraTab';

let host: HTMLDivElement, root: Root, qc: QueryClient;
afterEach(() => { act(() => root.unmount()); qc.clear(); host.remove(); });

describe('okunamayan kapı sorgusu istek döngüsü kurmaz', () => {
  it.each(['sources', 'metadata'] as const)('%s 500', async fail => {
    Object.assign(m, { fail, sources: 0, metadata: 0 });
    host = document.body.appendChild(document.createElement('div'));
    qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    act(() => {
      root = createRoot(host);
      root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/service?name=orders&tab=infra']}>
        <ServiceInfraTab service="orders" range={{ preset: '1h' }} />
      </MemoryRouter></QueryClientProvider>);
    });
    for (let i = 0; i < 25; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
    expect(host.querySelector('#pod-row-odd-1')).not.toBeNull();
    expect(host.querySelector('.infra-sum')?.textContent).toBe('1 pod çalışıyor');
    if (fail === 'sources') expect(host.textContent).toContain('Grafik çizilemedi: Thanos kaynakları okunamadı');
    expect(m[fail]).toBeLessThanOrEqual(3);
  });
});
