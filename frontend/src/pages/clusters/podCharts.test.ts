import { describe, expect, it } from 'vitest';
import type { ClusterPodResources, ClusterPodRow } from '@/lib/types';
import { cpuRateWindow, podContainerNames, podLines, podPromQL, throttleState, withContainerCpu } from './podCharts';

const ser = (name: string, ...buckets: number[]) => ({ name, points: buckets.map(b => ({ bucket: b, value: 0.1 })) });
const total = [{ groupKey: ['CPU (cores)'], points: [{ time: 1e9, value: 0.3 }] }];
const res = (over: Partial<ClusterPodResources> = {}): ClusterPodResources => ({ cpu: [], containers: [], ...over });

describe('withContainerCpu', () => {
  it('tek container: toplam çizgisi aynen', () => {
    expect(withContainerCpu(total, res({ cpu: [ser('app', 1)] }), 'Toplam')).toBe(total);
    expect(withContainerCpu(total, undefined, 'Toplam')).toBe(total);
  });
  it('birden çok container: toplam + container başına çizgi', () => {
    expect(withContainerCpu(total, res({ cpu: [ser('app', 1), ser('sidecar', 1)] }), 'Toplam').map(s => s.groupKey[0]))
      .toEqual(['Toplam', 'app', 'sidecar']);
  });
  it('toplam boşsa kırılım tek başına çizilmez', () => {
    expect(withContainerCpu([], res({ cpu: [ser('app', 1), ser('sidecar', 1)] }), 'Toplam')).toEqual([]);
  });
});

describe('podLines', () => {
  const row = { cpuLimitCores: 9, memLimitBytes: 90 } as ClusterPodRow;
  it('container değerlerinin toplamı; eksik limit kaç container olduğunu söyler', () => {
    const l = podLines(res({
      running: ['app', 'sidecar'],
      containers: [{ container: 'app', cpuLimitCores: 2, cpuRequestCores: 1, memLimitBytes: 10 }, { container: 'sidecar', cpuRequestCores: 0.5, memLimitBytes: 5 }],
    }), row);
    expect(l.cpuLimit).toEqual({ value: 2, partial: { have: 1, of: 2 } });
    expect(l.cpuRequest).toEqual({ value: 1.5 });
    expect(l.memLimit).toEqual({ value: 15 });
  });
  it('istek / limiti hiç olmayan çalışan container paydada', () => {
    const l = podLines(res({ running: ['app', 'proxy'], containers: [{ container: 'app', cpuLimitCores: 2 }] }), undefined);
    expect(l.cpuLimit.partial).toEqual({ have: 1, of: 2 });
  });
  it('başlangıçta bitmiş init container paydada değil', () => {
    const l = podLines(res({ cpu: [ser('app', 1, 2), ser('init', 1, 2)], running: ['app'], containers: [{ container: 'app', cpuLimitCores: 2 }] }), undefined);
    expect(l.cpuLimit).toEqual({ value: 2 });
  });
  it('okuma yok / değer yok → pod listesinin satırı', () => {
    expect(podLines(undefined, row).cpuLimit).toEqual({ value: 9 });
    expect(podLines(res({ limitsFailed: true, containers: [{ container: 'app', cpuRequestCores: 1 }] }), row))
      .toMatchObject({ cpuLimit: { value: 9 }, cpuRequest: { value: 1 }, memLimit: { value: 90 } });
  });
});

describe('throttleState', () => {
  const none = { pending: false, failed: false, series: [] };
  const ok = (data: ClusterPodResources) => ({ pending: false, failed: false, data });
  it.each([
    ['okunuyor', { ...none, pending: true }, ok(res()), 'loading'],
    ['okunamadı', { ...none, failed: true }, ok(res()), 'error'],
    ['seri var', { ...none, series: [ser('app', 1, 2)] }, { pending: true, failed: false }, 'series'],
    ['tek nokta çizilmez', { ...none, series: [ser('app', 1)] }, ok(res()), 'noSamples'],
    ['limit bilgisi bekleniyor', none, { pending: true, failed: false }, 'loading'],
    ['limit bilgisi okunamadı', none, { pending: false, failed: true }, 'unknown'],
    ['yalnız limit sorgusu düştü', none, ok(res({ limitsFailed: true, containers: [{ container: 'app', cpuRequestCores: 1 }] })), 'unknown'],
    ['limit var, sayaç yok', none, ok(res({ cpu: [ser('app', 1, 2)], containers: [{ container: 'app', cpuLimitCores: 1 }] })), 'notCollected'],
    ['limit var, pod hiç çalışmamış', none, ok(res({ containers: [{ container: 'app', cpuLimitCores: 1 }] })), 'noSamples'],
    ['yalnız istek var', none, ok(res({ containers: [{ container: 'app', cpuRequestCores: 1 }] })), 'noLimit'],
    ['kube-state-metrics kaydı yok', none, ok(res({ cpu: [ser('app', 1, 2)] })), 'unknown'],
    ['pencerede hiçbir şey yok', none, ok(res()), 'noSamples'],
  ] as const)('%s → %s', (_n, thr, r, want) => {
    expect(throttleState({ ...thr, series: [...thr.series] }, r)).toBe(want);
  });
});

describe('podPromQL', () => {
  it('grafiklerin süzgeciyle aynı; kısıtlama sunucunun metni', () => {
    const q = podPromQL('shop', 'api-1', 300, { label: 'CPU kısıtlaması', query: '100 * (x)' });
    expect(q[0][1]).toBe('sum(rate(container_cpu_usage_seconds_total{container!="",namespace="shop",pod="api-1"}[300s]))');
    expect(podPromQL('shop', 'api-1', 7200)[0][1]).toContain('[7200s]');
    expect(q[1][1]).toBe('sum(container_memory_working_set_bytes{container!="",namespace="shop",pod="api-1"})');
    expect(q[2]).toEqual(['CPU kısıtlaması', '100 * (x)']);
    expect(podPromQL('shop', 'api-1', 300, { label: 'x' })).toHaveLength(2);
    expect(podPromQL('shop', 'api-1', undefined).map(x => x[0])).toEqual(['Working-set memory']);
  });
  it('pencere çizginin cevabından; cevap yoksa yalnız 24 saate kadar bilinir', () => {
    const day = 24 * 3600e9;
    const d = (rateWindowSec?: number) => ({ cluster: 'c', namespace: 'n', pod: 'p', trend: null, rateWindowSec });
    expect(cpuRateWindow(d(7200), 0, 30 * day)).toBe(7200);
    expect(cpuRateWindow(d(), 0, 30 * day)).toBe(300); // eski biçimli önbellek kaydı 5 dk ile çizilmişti
    expect(cpuRateWindow(undefined, 0, day)).toBe(300);
    expect(cpuRateWindow(undefined, 0, 30 * day)).toBeUndefined();
  });
});

it('podContainerNames: sıralı ve tekil', () => {
  expect(podContainerNames(res({ cpu: [ser('b', 1), ser('a', 1)], containers: [{ container: 'a' }] }), [ser('c', 1)])).toEqual(['a', 'b', 'c']);
});
