// @vitest-environment jsdom
//
// 2026-12-14 — pin: Service › Infrastructure sekmesi arayüz dilini izler
// (Overview.lang.test deseni). İngilizce arayüzde üst cümle, Dikkat kutusu,
// tablo üstü satır, kolon adları, satır notu ve kapalı "Kaynak" satırı bilinen
// Türkçe metni ÇİZMEZ; Türkçe arayüzde aynı yerler Türkçe.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ClusterPodRow, ServicePodRow } from '@/lib/types';

const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr', pods: [] as unknown[], entityPods: [] as unknown[] }));
vi.mock('@/lib/i18n', async (orig) => (await import('@/test/trLang')).langMock(await orig(), () => m.lang));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      servicesMetadata: async () => ({}),
      clusterSources: async () => ({ clusters: ['c1'] }),
      clusterPods: (cluster: string) => {
        const pods = (m.pods as { cluster: string }[]).filter(p => p.cluster === cluster);
        return Promise.resolve({ cluster, pods, count: pods.length });
      },
      clusterDeployments: async (cluster: string, namespace: string) => ({ cluster, namespace, deployments: [], count: 0 }),
      clusters: async () => ({ clusters: [] }),
      entityClusters: async () => ({ clusters: [] }),
      servicePods: async () => ({ service: 'orders', pods: m.entityPods }),
      clusterDeployTrend: async () => ({ series: [] }),
      clusterHaproxyTrend: async () => ({ series: [] }),
    },
  };
});
vi.mock('./ServiceKafkaClientsPanel', () => ({ ServiceKafkaClientsPanel: () => null }));
vi.mock('@/pages/clusters/MetricArea', () => ({ MetricArea: () => null }));
vi.mock('./ServicePodInventory', () => ({ ServicePodInventory: () => null }));

import { ServiceInfraTab } from './ServiceInfraTab';

const pod = (name: string, extra: Partial<ClusterPodRow> = {}): ClusterPodRow => ({
  cluster: 'c1', namespace: 'ns1', pod: name, cpuCores: 0.5, memBytes: 1024, service: 'orders', ...extra,
});
const entityPod = (cluster: string, name: string): ServicePodRow => ({
  cluster, namespace: 'ns1', pod: name, service: 'orders', spans: 10, errors: 0, avgMs: 5,
  firstSeen: '2026-09-27T00:00:00Z', lastSeen: '2026-09-27T00:05:00Z',
});
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let qc: QueryClient | null = null;
async function mount(lang: 'en' | 'tr', thanosPods = true): Promise<HTMLElement> {
  m.lang = lang;
  m.pods = thanosPods ? [pod('orders-5d9f7c6b8-abcde'), pod('orders-5d9f7c6b8-zzzzz', { phase: 'Running', restarts: 3 })] : [];
  m.entityPods = [entityPod('c9', 'orders-7f9-aaa')];
  try { localStorage.clear(); } catch { /* jsdom */ }
  host = document.createElement('div');
  document.body.appendChild(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc!}>
        <MemoryRouter initialEntries={['/service?name=orders&tab=infra']}>
          <ServiceInfraTab service="orders" range={{ preset: '1h' }} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  for (let i = 0; i < 20; i++) {
    await wait();
    if ((host.querySelector('.infra-sum') || host.querySelector('.infra-where-diag')) && !host.querySelector('tr[data-dt-state="loading"]')) break;
  }
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  qc?.clear();
  host?.remove();
  host = null; root = null; qc = null;
});

const heads = (el: HTMLElement) => [...el.querySelectorAll('thead th')].map(th => (th.textContent ?? '').replace(/[↕▼▲⋯]/g, '').trim()).filter(Boolean);
const TR_WORDS = /çalışıyor|Dikkat isteyenler|kez yeniden başladı|cluster tarandı|Durum|Bellek|span'lerden|Thanos'ta görünmüyor|Tüm kolonlar|ayrıntı için aç/;

describe('ServiceInfraTab — arayüz dili (2026-12-14)', () => {
  it('EN: Türkçe metin yok; cümle, Dikkat, tablo üstü, kolonlar, satır notu, Kaynak satırı İngilizce', async () => {
    const el = await mount('en');
    expect(el.querySelector('.infra-sum')?.textContent).toBe('2 pods: 1 running, 1 with unknown status');
    expect(el.querySelector('[data-testid="infra-attn"]')?.textContent).toContain('Needs attention');
    expect(el.querySelector('[data-testid="infra-attn"]')?.textContent).toContain('3 restarts');
    expect(el.querySelector('#infra-clusters')?.textContent).toContain('1 / 1 clusters scanned');
    expect(el.querySelector('#infra-clusters')?.textContent).toContain('All columns');
    expect(heads(el)).toEqual(expect.arrayContaining(['Memory', 'Status']));
    expect(el.querySelector('table')?.getAttribute('aria-label')).toBe('Where it runs');
    expect(el.querySelector('td.infra-where-note')?.textContent).toBe('1 pod (from spans) · not visible in Thanos — resources and status unknown');
    expect(el.querySelector('#infra-source')?.textContent).toContain('Where does this list come from?');
    expect(el.textContent).not.toMatch(TR_WORDS);
  });
  it('TR: aynı yerler Türkçe', async () => {
    const el = await mount('tr');
    expect(el.querySelector('.infra-sum')?.textContent).toBe("2 podun 1'i çalışıyor, 1'inin durumu bilinmiyor");
    expect(el.querySelector('[data-testid="infra-attn"]')?.textContent).toContain('Dikkat isteyenler');
    expect(el.querySelector('[data-testid="infra-attn"]')?.textContent).toContain('3 restart');
    expect(el.querySelector('#infra-clusters')?.textContent).toContain('1 / 1 cluster tarandı');
    expect(el.querySelector('#infra-clusters')?.textContent).toContain('Tüm kolonlar');
    expect(heads(el)).toEqual(expect.arrayContaining(['Bellek', 'Durum']));
    expect(el.querySelector('table')?.getAttribute('aria-label')).toBe('Nerede çalışıyor');
    expect(el.querySelector('td.infra-where-note')?.textContent).toBe("1 pod (span'lerden) · Thanos'ta görünmüyor — kaynak ve durum bilinmiyor");
    expect(el.querySelector('#infra-source')?.textContent).toContain('Bu liste nereden geliyor?');
  });
  it('Thanos eşleşmedi: tablo altı tanı satırı ve balonu dilde', async () => {
    const en = await mount('en', false);
    expect(en.querySelector('.infra-where-diag')?.textContent).toContain('No matching pod in Thanos.');
    expect(en.querySelector('.infra-where-diag button')?.getAttribute('aria-label')).toContain('Tried: ');
    act(() => { root?.unmount(); }); host?.remove();
    const tr = await mount('tr', false);
    expect(tr.querySelector('.infra-where-diag')?.textContent).toContain("Thanos'ta eşleşen pod yok.");
  });
});
