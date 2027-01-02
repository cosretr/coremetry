// @vitest-environment jsdom
// Özellikler satırı ve Rollout'lar özeti: pod sayısı /pods okumasından (Genel ve İlişkiler'le aynı),
// takılan rollout kapalı bölüm başlığında. Sahte olan yalnız ağ; adlar sentetik.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { WorkloadRollout } from '@/lib/types';

const m = vi.hoisted(() => ({ stub: {} as Record<string, (...a: unknown[]) => unknown>, pods: [] as unknown[][] }));
vi.mock('@/lib/api', async orig => ({
  ...(await orig<typeof import('@/lib/api')>()),
  api: new Proxy({}, { get: (_t, k: string) => async (...a: unknown[]) => { if (k === 'servicePods') m.pods.push(a); return m.stub[k] ? m.stub[k](...a) : {}; } }),
}));
vi.mock('@/lib/i18n', async orig => {
  const o = await orig<typeof import('@/lib/i18n')>();
  return { ...o, useLang: () => 'tr' as const, useT: () => (k: string) => o.t(k, 'tr') };
});

import { DetailsPropsStrip } from './DetailsPropsStrip';
import { DetailsDeploysSummary } from './DetailsDeploysSummary';
import { stuckRollouts } from './detailsProps';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null;
let root: Root | null = null;
async function mount(el: ReactNode): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><MemoryRouter>{el}</MemoryRouter></QueryClientProvider>); });
  for (let i = 0; i < 8; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); });
  return host;
}
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; m.stub = {}; m.pods = []; });

const strip = () => mount(<DetailsPropsStrip service="svc-demo" range={{ preset: '1h' }} windowNs={{ from: 3600e9, to: 7200e9 }} />);
const running = (pod: string) => ({ pod, cluster: 'c', namespace: 'n', statusKnown: true, phase: 'Running' });
const ro = (o: Partial<WorkloadRollout>) => ({ clusterId: 'c', namespace: 'n', workload: 'svc-demo', startedAt: 1, status: 'completed', image: '', imageTag: '', ...o }) as WorkloadRollout;

describe('Özellikler: pod sayısı', () => {
  it('/pods okumasından, sayfanın penceresiyle', async () => {
    m.stub = { servicePods: () => ({ pods: [running('p-1'), { pod: 'p-2', cluster: 'c', namespace: 'n' }] }), serviceInstances: () => [{ id: 'p-1', up: true }] };
    const el = await strip();
    expect(el.textContent).toContain("Pod'lar1 çalışıyor · aralıkta 2 görüldü");
    expect(m.pods).toHaveLength(1);
    expect(m.pods[0].slice(0, 4)).toEqual(['svc-demo', '', 3600e9, 7200e9]);
  });
  it("span'i olmayan, metrik gönderen pod'lar kaybolmaz", async () => {
    m.stub = { servicePods: () => ({ pods: [] }), serviceInstances: () => [{ id: 'p-1', up: true }, { id: 'p-2', up: true }, { id: 'p-3', up: false }] };
    expect((await strip()).textContent).toContain('2 pod metrik gönderiyor');
  });
  it('pod okuması düşünce sayı yazılmaz, okunamadı denir', async () => {
    m.stub = { servicePods: () => { throw new Error('500'); }, serviceInstances: () => [{ id: 'p-1', up: true }], serviceRuntime: () => ({ language: 'go' }) };
    const text = (await strip()).textContent!;
    expect(text).not.toContain('metrik gönderiyor');
    expect(text).not.toContain('çalışıyor');
  });
});

describe('takılan rollout', () => {
  it('yalnız iş yükünün SON rollout\'una bakılır', () => {
    expect(stuckRollouts([ro({ status: 'stalled', startedAt: 1 }), ro({ startedAt: 2 })])).toEqual([]);
    expect(stuckRollouts([ro({ startedAt: 1 }), ro({ status: 'stalled', startedAt: 2 }), ro({ clusterId: 'd' })])).toHaveLength(1);
  });
  it('kapalı bölüm özetinde kopya sayısıyla; takılan yoksa rozet yok', async () => {
    m.stub = { serviceGitOps: () => ({ rollouts: { rows: [ro({ status: 'stalled', updatedReplicas: 3, specReplicas: 6 })] } }) };
    expect((await mount(<DetailsDeploysSummary service="svc-demo" />)).textContent).toContain('Takıldı: 3/6 kopya güncellendi');
    act(() => root?.unmount()); host?.remove();
    m.stub = { serviceGitOps: () => ({ rollouts: { rows: [ro({})] } }) };
    expect((await mount(<DetailsDeploysSummary service="svc-demo" />)).querySelector('.badge')).toBeNull();
  });
});
