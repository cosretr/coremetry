// @vitest-environment jsdom
// 2027-01-02 — tarayıcı bulgusu: runtime dili / profili okunamazken bölümün profil gözlemcisi
// "bekliyor" bitine bağlı olarak kapanıp açılıyor, pod kaynak yedeği sökülüp takılıyordu;
// runtime-signals, services-metadata ve clusters/sources saniyede 2-3 kez isteniyordu.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ status: 500, runtime: 0, profile: 0, metadata: 0, sources: 0 }));
vi.mock('@/lib/api', async orig => {
  const mod = await orig<Record<string, unknown>>();
  const fail = (k: 'runtime' | 'profile' | 'metadata' | 'sources') => async () => { m[k]++; throw new Error(`HTTP ${m.status}: x`); };
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    serviceRuntime: fail('runtime'), serviceRuntimeSignals: fail('profile'), servicesMetadata: fail('metadata'), clusterSources: fail('sources'),
    serviceWorkloads: async () => ({ workloads: [] }),
  } };
});
vi.mock('./PodResourceCharts', () => ({ PodResourceCharts: () => <div data-testid="pod-resources" /> }));
vi.mock('./DownstreamTargetsTable', () => ({ default: () => null }));
import { ServiceRuntimeSection } from './ServiceRuntimeSection';

let host: HTMLDivElement, root: Root, qc: QueryClient;
afterEach(() => { act(() => root.unmount()); qc.clear(); host.remove(); });

describe('okunamayan runtime sorgusu istek döngüsü kurmaz', () => {
  it.each([404, 500])('HTTP %i', async status => {
    Object.assign(m, { status, runtime: 0, profile: 0, metadata: 0, sources: 0 });
    host = document.body.appendChild(document.createElement('div'));
    qc = new QueryClient({ defaultOptions: { queries: { retry: 1, retryDelay: 15 } } });
    const range = { preset: '1h' } as const;
    act(() => {
      root = createRoot(host);
      root.render(<QueryClientProvider client={qc}><MemoryRouter><ServiceRuntimeSection service="svc-a" range={range} /></MemoryRouter></QueryClientProvider>);
    });
    for (let i = 0; i < 25; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
    expect(host.querySelector('[data-testid="pod-resources"]')).not.toBeNull();
    // Okunamadıysa "kendi metrik ailesi yok" denmez.
    if (status === 500) expect(host.textContent).not.toContain('◌');
    for (const k of ['runtime', 'profile', 'metadata', 'sources'] as const) expect(m[k], k).toBeLessThanOrEqual(6);
  });
});
