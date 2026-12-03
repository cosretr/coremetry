// @vitest-environment jsdom
// v0.10.2529 (operatör: "Grafikler kötü çıkıyor; sanırım span, VictoriaMetrics değil") —
// pod şeridi pod'u VM'de ortak pod kimliği sırasıyla seçer (host_name → k8s_pod_name →
// service_instance_id), namespace / cluster eşleyicisi istemez; hiçbir etiket seri
// döndürmezse servis Overview'un span isteğiyle (300 nokta, 180 sn) yedeğe düşer.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { redFamilyView } from '@/lib/redFamily';
import type { SpanMetricSeries } from '@/lib/types';

const vm = vi.hoisted(() => ({ podLabel: 'host_name' as string | null, queries: [] as string[], batches: [] as unknown[] }));
vi.mock('@/lib/api', () => ({
  api: {
    httpMetricsPromql: vi.fn(async ({ query }: { query: string }) => {
      vm.queries.push(query);
      const hit = vm.podLabel != null && query.includes(`${vm.podLabel}="pod-alpha-7f9c"`);
      return hit ? [{ groupKey: [''], points: [{ time: 1, value: 12 }] }] : [];
    }),
    spanMetricBatch: vi.fn(async (body: unknown) => {
      vm.batches.push(body);
      return { series: { rate: [{ groupKey: [''], points: [{ time: 1, value: 2 }] }] as SpanMetricSeries[] } };
    }),
  },
}));
vi.mock('@/lib/queries/httpMetrics', async orig => ({
  ...(await orig<typeof import('@/lib/queries/httpMetrics')>()),
  useRedFamily: () => redFamilyView({}, false),
  useRouteExclusions: () => [],
}));

import { entrySpanBatchParams, podSeenRed, usePodRed, type RedSeries } from './data';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; vm.queries = []; vm.batches = []; });

const W = { from: 1_795_846_000e9, to: 1_795_847_800e9, env: '', windowSec: 1800 };
async function run(): Promise<RedSeries> {
  const out: { r?: RedSeries } = {};
  function Probe() {
    out.r = usePodRed({
      key: { cluster: 'c-remote-id', namespace: 'ns-test', pod: 'pod-alpha-7f9c' }, services: ['svc-alpha'], servicesPending: false,
      ep: null, forced: '', seen: { data: undefined, isPending: false, isError: false },
    }, W);
    return null;
  }
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><Probe /></QueryClientProvider>); });
  for (let i = 0; i < 5; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return out.r!;
}

describe('usePodRed — pod seçici', () => {
  it('prod şekli (host_name): VM kaynağı; sorgular host_name ile, namespace / cluster eşleyicisi yok', async () => {
    vm.podLabel = 'host_name';
    const r = await run();
    expect(r.source).toBe('vm');
    expect(r.src).toMatchObject({ value: 'metric', why: 'metric', podSel: 'host_name = pod-alpha-7f9c' });
    const main = vm.queries.filter(q => !q.includes('k8s_pod_name') && !q.includes('service_instance_id'));
    expect(main.length).toBeGreaterThan(3);
    for (const q of vm.queries) expect(q).not.toMatch(/k8s_namespace_name|k8s_cluster_name|c-remote-id/);
    expect(main.every(q => q.includes('service_name="svc-alpha"') && q.includes('host_name="pod-alpha-7f9c"'))).toBe(true);
  });
  it('yalnız k8s_pod_name taşıyan depo: ikinci aday seçilir', async () => {
    vm.podLabel = 'k8s_pod_name';
    const r = await run();
    expect(r.source).toBe('vm');
    expect(r.src?.podSel).toBe('k8s_pod_name = pod-alpha-7f9c');
  });
  it('pod etiketi yok: span yedeği, servis Overview ile aynı istek + pod süzgeci', async () => {
    vm.podLabel = null;
    const r = await run();
    expect(r.source).toBe('span');
    expect(r.src).toMatchObject({ value: 'span', why: 'no-pod-label' });
    expect(vm.batches).toHaveLength(1);
    expect(vm.batches[0]).toMatchObject({ maxDataPoints: 300, rateWindow: 180 });
    expect((vm.batches[0] as { dsl: string }).dsl).toContain('k8s.pod.name = "pod-alpha-7f9c"');
  });
});

describe('span yedeği adımı / son kova', () => {
  it('30 dk ve 3 sa pencerede servis Overview bütçesi (300 nokta, 180 sn) — kendi merdiveni yok', () => {
    for (const sec of [1800, 10800]) {
      const p = entrySpanBatchParams('service.name = "svc-alpha"', { from: 0, to: sec * 1e9 });
      expect(p).toMatchObject({ from: 0, to: sec * 1e9, maxDataPoints: 300, rateWindow: 180 });
    }
  });
  it('entity_seen_5m: dolmamış son kova çizilmez, pencere hızı tam kovalardan', () => {
    const t0 = Date.UTC(2026, 11, 3, 10, 0, 0);
    const iso = (m: number) => new Date(t0 + m * 60_000).toISOString();
    const d = { stepSec: 300, buckets: [
      { t: iso(0), spans: 600, errors: 0, avgMs: 10 },
      { t: iso(5), spans: 600, errors: 6, avgMs: 10 },
      { t: iso(10), spans: 60, errors: 0, avgMs: 10 }, // yalnız 1 dk'sı geçmiş
    ] } as unknown as Parameters<typeof podSeenRed>[0];
    const toNs = (t0 + 11 * 60_000) * 1e6;
    const r = podSeenRed(d, false, false, undefined, toNs);
    expect(r.rps[0].points.map(p => p.value)).toEqual([2, 2]);
    expect(r.win.rps).toBe(2);
    // toNs verilmezse kova süzülmez (iki çağıran da verir).
    expect(podSeenRed(d, false, false).rps[0].points).toHaveLength(3);
  });
});
