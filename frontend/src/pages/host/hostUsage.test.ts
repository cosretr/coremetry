import { describe, it, expect } from 'vitest';
import type { ClusterNodeRow, HostRow } from '@/lib/types';
import { cpuCell, memCell, nodeUsage, usageOf } from './hostUsage';

const GiB = 1024 ** 3;
const host = (p: Partial<HostRow> = {}): HostRow => ({ host: 'h', services: [], cpuPct: 9.2, hasCpu: true, memBytes: 612 * 1024 ** 2, memPct: 0, up: true, lastSeen: 1, ...p });
const node = (p: Partial<ClusterNodeRow> = {}): ClusterNodeRow => ({ cluster: 'a', node: 'n', cpuCores: 15, cpuPct: 47, cpuCapacityCores: 32, memBytes: 146 * GiB, memPct: 57, memCapacityBytes: 256 * GiB, ...p });
const text = (c: { main: string; rest: string }) => [c.main, c.rest].filter(Boolean).join(' ');

describe('CPU ve bellek hücresi: payda ve kaynak yanında', () => {
  it.each<[string, HostRow, boolean, ClusterNodeRow | undefined, string, string]>([
    ['pod, sınırsız', host(), true, undefined, '%9 · uygulamadan', '612 MiB · uygulamadan'],
    ['pod, JVM heap sınırı', host({ memPct: 62, memLimitBytes: GiB, memLimitKind: 'heap' }), true, undefined, '%9 · uygulamadan', '%62 / 1 GiB heap'],
    ['pod, bildirilen sınır', host({ memPct: 68, memLimitBytes: 2.5 * GiB, memLimitKind: 'container' }), true, undefined, '%9 · uygulamadan', '%68 / 2,5 GiB sınır'],
    ['sunucu, makinenin tamamı', host({ hostLevel: true, cpuPct: 24, memBytes: 5.9 * GiB, memPct: 37, memTotalBytes: 16 * GiB }), false, undefined, '%24', '%37 / 16 GiB'],
    ['sunucu, yalnız uygulama ölçüyor', host(), false, undefined, '%9 · uygulamadan', '612 MiB · uygulamadan'],
    ['node ile birleşen host', host(), false, node(), '%47 / 32 çekirdek', '%57 / 256 GiB'],
  ])('%s', (_n, h, pod, n, cpu, mem) => {
    const u = usageOf(h, pod, n);
    expect(text(cpuCell(u, null, 'tr'))).toBe(cpu);
    expect(text(memCell(u, null, 'tr'))).toBe(mem);
  });

  it('pod satırı node’un sayısını göstermez', () => {
    const sys = { hostLevel: true, cpuPct: 71, memBytes: 200 * GiB, memPct: 78, memTotalBytes: 256 * GiB };
    const app = { cpuPct: 4, hasCpu: true, memBytes: GiB, memPct: 0 };
    expect(usageOf(host({ ...sys, app }), true)).toMatchObject({ cpuPct: 4, cpuApp: true, memUsed: GiB, memOf: null });
    const none = usageOf(host(sys), true);
    expect(none).toMatchObject({ cpuPct: null, memUsed: null });
    expect(cpuCell(none, null, 'tr')).toMatchObject({ main: '', title: expect.stringContaining("node'unun sayılarını") });
  });

  it('system.* yalnız CPU verdiyse bellek uygulamanındır', () => {
    const u = usageOf(host({ hostLevel: true, cpuPct: 50, app: { cpuPct: 9, hasCpu: true, memBytes: 612 * 1024 ** 2, memPct: 0 } }), false);
    expect(u).toMatchObject({ cpuPct: 50, cpuApp: false, memApp: true });
  });

  it('ölçülmeyen "—", ölçülen 0 sayıdır; uydurma payda yok', () => {
    const u = usageOf(host({ hasCpu: false, cpuPct: 0, memBytes: 0 }), false);
    expect(cpuCell(u, null, 'tr')).toMatchObject({ main: '', title: 'Bu ölçüm gelmiyor ya da okunamadı' });
    expect(memCell(u, null, 'tr').main).toBe('');
    expect(cpuCell(usageOf(host({ cpuPct: 0 }), false), null, 'tr').main).toBe('%0');
    expect(nodeUsage(node({ memPct: undefined }))).toMatchObject({ memPct: null, memOf: null, memUsed: 146 * GiB });
  });

  it('susmuş host’un eski değeri hücrede değil ipucunda', () => {
    expect(cpuCell(usageOf(host({ up: false }), false), 2520, 'tr')).toEqual({ main: '', rest: '', title: 'Son veri 42 dk önce: %9' });
  });

  it('eşik rengi yalnız sapmada', () => {
    const tone = (cpuPct: number) => cpuCell(usageOf(host({ cpuPct }), false), null, 'tr').tone;
    expect([tone(60), tone(61), tone(86)]).toEqual([undefined, 'warn', 'err']);
  });
});
