import { describe, it, expect } from 'vitest';
import type { ClusterNodeRow, EntitySeenAgg, NodeDisk } from '@/lib/types';
import { diskTrend, nodeMissing, nodeSentence, podServices, rootDiskPct } from './nodePage';

const NOW = 1_790_000_000;
/** 6 saat, 5 dk adım; f(0..1). */
const six = (f: (x: number) => number, from = 0) => Array.from({ length: 73 }, (_, i) => ({ bucket: NOW - 21_600 + i * 300, value: f(i / 72) })).slice(from);
const row = (o: Partial<ClusterNodeRow> = {}): ClusterNodeRow => ({ cluster: 'kume-a', node: 'worker-07', cpuCores: 15, memBytes: 1, cpuPct: 47, memPct: 57, ready: 'true', ...o });
const disk = (o: Partial<NodeDisk> = {}): NodeDisk => ({ sizeBytes: 120 * 2 ** 30, freeBytes: 14 * 2 ** 30, trend: [], recent: [], ...o });

describe('diskTrend', () => {
  it.each<[string, ReturnType<typeof six>, { over?: number; atLeast?: boolean; fill?: number }]>([
    ['düz artış: eşik geçişi ve dolma süresi', six(x => 78 + 10 * x), { over: 6480, atLeast: false, fill: 25_920 }],
    ['sabit yüksek: süre söylenmez, "en az"', six(() => 90), { over: 21_600, atLeast: true }],
    ['testere dişi (log döndürme)', six(x => 70 + 12 * ((x * 4) % 1)), {}],
    ['artıp duran', six(x => 70 + 10 * Math.min(1, x * 2)), {}],
    ['azalan', six(x => 80 - 5 * x), {}],
    ['gürültü (1 puandan az)', six(x => 50 + 0.5 * x), {}],
    ['kısa kapsama', six(x => 60 + 10 * x, 40), {}],
    ['çok yavaş: 7 günden uzak', six(x => 20 + 1.5 * x), {}],
    ['veri yok', [], {}],
  ])('%s', (_n, pts, want) => {
    const got = diskTrend(pts, NOW);
    expect(got.overAtLeast).toBe(want.atLeast);
    if (want.over == null) expect(got.overSec).toBeUndefined(); else expect(Math.abs((got.overSec ?? 0) - want.over)).toBeLessThanOrEqual(300);
    if (want.fill == null) expect(got.fillSec).toBeUndefined(); else expect(got.fillSec).toBeCloseTo(want.fill, 0);
  });
});

describe('nodeSentence', () => {
  const say = (o: Partial<Parameters<typeof nodeSentence>[0]>) => { const s = nodeSentence({ row: row(), rowFailed: false, disk: disk(), diskFailed: false, nowSec: NOW, ...o }, 'tr'); return [s.lead, ...s.rest].join(' '); };
  it('mockup cümlesi: dolan kök disk, eşik ve tahmin', () => {
    expect(say({ row: row({ diskUsedPct: 88 }), disk: disk({ recent: six(x => 78 + 10 * x) }) }))
      .toBe('Kök disk %88 dolu, 14,0 GiB boş. %85 sınırını 1,75 sa önce geçti. Bu hızla yaklaşık 7 sa sonra dolar. Node hazır, bellek ve CPU rahat.');
  });
  it.each<[string, Partial<Parameters<typeof nodeSentence>[0]>, string]>([
    ['sakin', { row: row({ diskUsedPct: 40 }) }, 'Dikkat isteyen bir şey yok. Node hazır, bellek, CPU ve kök disk rahat.'],
    ['hazır değil önce gelir', { row: row({ ready: 'false', diskUsedPct: 90, cpuPct: undefined, memPct: undefined }), disk: undefined }, 'Node hazır değil. Kök disk %90 dolu.'],
    ['cordon ve baskı', { row: row({ unschedulable: true, pressure: ['DiskPressure'], cpuPct: undefined, memPct: undefined }), disk: undefined }, "Node'da disk baskısı var. Yeni pod almıyor (cordon). Node hazır."],
    ['satır okunamadı', { row: undefined, rowFailed: true, disk: undefined, diskFailed: true }, "Durumu denetlenemedi. Okunamadı, denetlenmedi: node'un durumu ve kapasitesi ve kök disk."],
    ['yalnız disk okunamadı', { row: row(), disk: undefined, diskFailed: true }, 'Okunabilen ölçümlerde dikkat isteyen bir şey yok. Node hazır, bellek ve CPU rahat. Okunamadı, denetlenmedi: kök disk.'],
    ['hazır bilgisi gelmiyor: "sorun yok" denmez', { row: row({ ready: undefined, diskUsedPct: 40 }) }, 'Okunabilen ölçümlerde dikkat isteyen bir şey yok. Node\'da bellek, CPU ve kök disk rahat. Gelmiyor, denetlenmedi: hazır bilgisi.'],
    ['kök disk gelmiyor', { row: row(), disk: disk({ sizeBytes: undefined, freeBytes: undefined }) }, 'Okunabilen ölçümlerde dikkat isteyen bir şey yok. Node hazır, bellek ve CPU rahat. Gelmiyor, denetlenmedi: kök disk.'],
    ['hiç ölçüm yok', { row: undefined, disk: disk({ sizeBytes: undefined, freeBytes: undefined }) }, "Bu node'un ölçümü gelmiyor; durumu denetlenemedi."],
    ['eşiğin altında ama hızla doluyor', { row: row({ diskUsedPct: 80 }), disk: disk({ recent: six(x => 70 + 10 * x) }) }, 'Dikkat isteyen bir şey yok. Kök disk %80 dolu; bu hızla yaklaşık 12 sa sonra dolar. Node hazır, bellek ve CPU rahat.'],
  ])('%s', (_n, o, want) => { expect(say(o)).toBe(want); });
});

it('rootDiskPct: listenin değeri kazanır; yoksa boyuttan; o da yoksa bilinmiyor', () => {
  expect(rootDiskPct({ diskUsedPct: 88 }, disk())).toBe(88);
  expect(rootDiskPct({}, disk({ sizeBytes: 100, freeBytes: 25 }))).toBe(75);
  expect(rootDiskPct(undefined, undefined)).toBeUndefined();
});

it("podServices: çok span'li servis önce", () => {
  const r = (pod: string, service: string, spans: number) => ({ namespace: 'shop', pod, service, spans }) as EntitySeenAgg;
  expect(podServices([r('a', 'pay', 1), r('a', 'cart', 9), r('b', 'pay', 1)])).toEqual(new Map([['shop/a', ['cart', 'pay']], ['shop/b', ['pay']]]));
});

it('nodeMissing: okunamayan disk "toplanmıyor" sayılmaz', () => {
  const none = { sizeBytes: undefined, freeBytes: undefined };
  expect(nodeMissing(row({ cpuCapacityCores: 32, netInBps: 1 }), disk({ ...none, sizeFailed: true }), 'tr')).not.toContain('kök disk');
  expect(nodeMissing(row({ cpuCapacityCores: 32, netInBps: 1 }), disk(none), 'tr')).toContain('kök disk');
});
