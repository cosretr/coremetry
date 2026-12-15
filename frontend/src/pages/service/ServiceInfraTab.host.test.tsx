// @vitest-environment jsdom
// ServiceInfraTab — K8s dışı servis (Windows IIS / Windows servisi) Host görünümü.
// Fikstür bulgusu: örnekleri host.name ile anılan servisin Infrastructure
// sekmesi pod tablosu + Thanos pod adı ipucu + Kafka "Java agent" cümlesi
// gösteriyordu. Yalnız host → Host tablosu; k8s + host → ikisi; host yok →
// bugünkü görünüm (tableStates testi). Sentetik adlar.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ClusterPodRow, HostDetail } from '@/lib/types';

const m = vi.hoisted(() => ({
  clusters: [] as string[],
  pods: [] as unknown[],
  hosts: [] as string[],
  kafkaHostOnly: [] as boolean[],
  entityOn: false,
  entityPods: [] as unknown[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  const detail: HostDetail = {
    host: 'win-host-01', trend: [], trendSource: 'system',
    now: { cpuPct: 53, memPct: 61, memBytes: 9 * 2 ** 30, memTotalBytes: 16 * 2 ** 30 },
    services: [{ service: 'orders', cpuPct: 0, memBytes: 300 * 2 ** 20, lastSeen: 1 }],
  };
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      servicesMetadata: async () => ({}),
      clusterSources: async () => ({ clusters: m.clusters }),
      clusterPods: (cluster: string) => {
        const pods = (m.pods as { cluster: string }[]).filter(p => p.cluster === cluster);
        return Promise.resolve({ cluster, pods, count: pods.length });
      },
      clusterDeployments: async (cluster: string, namespace: string) => ({ cluster, namespace, deployments: [], count: 0 }),
      clusters: async () => ({ clusters: [] }),
      entityClusters: async () => (m.entityOn ? { clusters: [] } : { disabled: true }),
      servicePods: async () => ({ service: 'orders', pods: m.entityPods }),
      clusterDeployTrend: async () => ({ series: [] }),
      clusterHaproxyTrend: async () => ({ series: [] }),
      entityNeighbours: async () => ({ hosts: m.hosts, pod_count: 0 }),
      hostDetail: async (h: string) => ({ ...detail, host: h }),
      serviceRuntime: async () => ({ service: 'orders', language: 'dotnet', runtimeName: '.NET', runtimeVersion: '8.0.4', os: 'windows' }),
    },
  };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('./ServiceKafkaClientsPanel', () => ({
  ServiceKafkaClientsPanel: ({ hostOnly }: { hostOnly?: boolean }) => { m.kafkaHostOnly.push(!!hostOnly); return null; },
}));
vi.mock('./ServiceRuntimeSection', () => ({ ServiceRuntimeSection: () => null }));
vi.mock('@/pages/clusters/MetricArea', () => ({ MetricArea: () => null }));
vi.mock('./ServicePodInventory', () => ({ ServicePodInventory: () => null }));

import { ServiceInfraTab } from './ServiceInfraTab';

const pod = (cluster: string, name: string): ClusterPodRow => ({
  cluster, namespace: 'ns1', pod: name, cpuCores: 0.5, memBytes: 1024, service: 'orders',
});
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let qc: QueryClient;

async function mount(): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/service?name=orders&tab=infra']}>
          <ServiceInfraTab service="orders" range={{ preset: '1h' }} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  for (let i = 0; i < 20; i++) await wait();
  return host!;
}

beforeEach(() => { m.clusters = []; m.pods = []; m.hosts = []; m.kafkaHostOnly = []; m.entityOn = false; m.entityPods = []; try { localStorage.clear(); } catch { /* jsdom */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  qc?.clear();
  host?.remove();
  host = null; root = null;
});

describe('ServiceInfraTab — K8s dışı servis', () => {
  it('yalnız host: Host tablosu; pod tablosu, Thanos kapısı, pod adı ipucu ve Kaynak satırı yok', async () => {
    m.hosts = ['host:win-host-01'];
    const el = await mount();
    const sec = el.querySelector('[data-testid="infra-host"]');
    expect(sec).not.toBeNull();
    // Host linki host'un entity sayfasına (çekmece yok, operatör 2026-12-16).
    const link = sec!.querySelector('a[href^="/entity?"]');
    expect(link?.getAttribute('href')).toContain('id=host%3Awin-host-01');
    const txt = sec!.textContent ?? '';
    expect(txt).toContain('windows');
    expect(txt).toContain('.NET');
    expect(txt).toContain('53');
    expect(txt).toContain('61');
    expect(txt).toContain('16.0 GiB');
    expect(txt).toContain('300 MiB');
    expect(el.querySelector('#infra-clusters')).toBeNull();
    expect(el.textContent).not.toContain('No Thanos clusters configured');
    expect(el.textContent).not.toContain('<service>-<hash>-<rand>');
    expect(el.querySelector('#infra-source')).toBeNull();
    expect(m.kafkaHostOnly.at(-1)).toBe(true);
  });

  // Fikstür (3. koşu): entity katmanı açık, servisin örneği k8s.* özniteliği
  // olmadan host_name ile anılıyor → entity pod listesi host'u "pod" satırı
  // olarak taşıyor. Sıfır k8s örneği = yalnız Host görünümü.
  it('entity açık, örnek host_name ile (k8s.* yok): pod bloğu, Thanos ipucu, Kaynak satırı yok', async () => {
    m.entityOn = true;
    m.hosts = ['host:win-host-01'];
    m.entityPods = [{ cluster: '', namespace: '', pod: 'win-host-01', service: 'orders', spans: 120, errors: 0, avgMs: 4,
      firstSeen: '2026-12-16T00:00:00Z', lastSeen: '2026-12-16T00:10:00Z', statusKnown: false }];
    const el = await mount();
    expect(el.querySelector('[data-testid="infra-host"]')).not.toBeNull();
    expect(el.querySelector('#infra-clusters')).toBeNull();
    expect(el.querySelector('a[href^="/pod?"]')).toBeNull();
    expect(el.textContent).not.toContain('No matching pod');
    expect(el.querySelector('#infra-source')).toBeNull();
    expect(m.kafkaHostOnly.at(-1)).toBe(true);
  });

  it('k8s + host: ikisi birden (k8s görünümü değişmez)', async () => {
    m.clusters = ['c1'];
    m.pods = [pod('c1', 'orders-5d9f7c6b8-abcde')];
    m.hosts = ['host:win-host-01'];
    const el = await mount();
    expect(el.querySelector('#infra-clusters')).not.toBeNull();
    expect(el.querySelector('[data-testid="infra-host"]')).not.toBeNull();
    expect(m.kafkaHostOnly.at(-1)).toBe(false);
  });

  it('host yok: Host bölümü çizilmez', async () => {
    m.clusters = ['c1'];
    m.pods = [pod('c1', 'orders-5d9f7c6b8-abcde')];
    const el = await mount();
    expect(el.querySelector('[data-testid="infra-host"]')).toBeNull();
    expect(el.querySelector('#infra-clusters')).not.toBeNull();
  });
});
