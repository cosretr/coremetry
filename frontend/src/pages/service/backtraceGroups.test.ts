import { describe, it, expect } from 'vitest';
import type { CallerRow, CallerServiceSummary, ServiceBacktrace } from '@/lib/types';
import { backtraceView, callerIdentity } from './backtraceGroups';

const row = (callerService: string, callerHost: string, calls: number, errors = 0, x: Partial<CallerRow> = {}): CallerRow => ({
  callerService, callerHost, callerInstance: '', callerCluster: 'c1', clientAddress: '10.0.0.1', userAgent: 'okhttp/4',
  calls, errors, errorRate: calls ? errors * 100 / calls : 0, avgMs: 10, max5mP95Ms: 20, max5mP99Ms: 30, lastSeenNs: 1, ...x,
});
const svc = (callerService: string, calls: number, rows: number, x: Partial<CallerServiceSummary> = {}): CallerServiceSummary => ({
  callerService, clusters: ['c1'], instances: 2, calls, errors: 0, errorRate: 0, avgMs: 12, max5mP95Ms: 21, max5mP99Ms: 31, lastSeenNs: 2, rows, errorRows: 0, ...x,
});
const data = (x: Partial<ServiceBacktrace>): ServiceBacktrace => ({
  service: 't', from: 0, to: 1, callers: [], services: [], truncated: false,
  totals: { calls: 0, errors: 0, services: 0, instances: 0, rows: 0 }, ...x,
});
// web: 2 satırın ikisi, batch: 5 satırın biri geldi; rare hiç satır getirmedi.
const CUT = data({
  callers: [row('web', 'web-1', 70, 7, { avgMs: 10 }), row('web', 'web-2', 30, 0, { avgMs: 20 }), row('batch', 'batch-1', 20)],
  services: [svc('web', 100, 2, { errors: 7, errorRate: 7, errorRows: 1 }), svc('batch', 60, 5), svc('rare', 3, 4)],
  truncated: true, totals: { calls: 163, errors: 7, services: 3, instances: 6, rows: 11 },
});

describe('backtraceView', () => {
  it('süzgeçsiz: servis ve genel toplam sunucudan; listeye satırı girmeyen servis de görünür', () => {
    const v = backtraceView(CUT, '');
    expect(v.groups.map(g => [g.service, g.calls, g.rows.length, g.rowsMissing])).toEqual([['web', 100, 2, 0], ['batch', 60, 1, 4], ['rare', 3, 0, 4]]);
    expect(v.totals).toEqual({ calls: 163, errors: 7, services: 3, instances: 6, rows: 11, partial: false });
    expect(v.cut).toEqual({ total: 11, shown: 3 });
  });
  it('servis adı eşleşmesi sunucu toplamını korur ve satırları kendiliğinden açmaz', () => {
    const [g] = backtraceView(CUT, 'BATCH').groups.filter(x => x.service === 'batch');
    expect([g.calls, g.partial]).toEqual([60, false]);
  });
  it('satır eşleşmesi: yalnız eşleşen satırlar, ortalama çağrı ağırlıklı, servis açılır', () => {
    const d = data({ callers: CUT.callers.slice(0, 2), services: CUT.services.slice(0, 1), totals: { ...CUT.totals, rows: 2 } });
    const v = backtraceView(d, 'web-2');
    expect(v.groups[0]).toMatchObject({ hit: true, partial: false, calls: 30, avgMs: 20, errorRows: 0, rowsTotal: 2 });
    expect(v.totals).toMatchObject({ calls: 30, services: 1, partial: false });
    const all = backtraceView(d, 'okhttp'); // bütün satırlar uydu → sunucu toplamı
    expect(all.groups[0]).toMatchObject({ hit: false, calls: 100, avgMs: 12 });
  });
  it('satırları eksik servis aramada kısmi sayılır', () => {
    const v = backtraceView(CUT, 'batch-1');
    expect(v.groups).toHaveLength(1);
    expect(v.groups[0]).toMatchObject({ service: 'batch', partial: true, calls: 20 });
    expect(v.totals.partial).toBe(true);
  });
  it('servis tavanı ayrıca söylenir; veri yokken boş', () => {
    expect(backtraceView(data({ services: [svc('a', 1, 1)], totals: { calls: 9, errors: 0, services: 700, instances: 1, rows: 1 } }), '').servicesCut).toEqual({ total: 700, shown: 1 });
    expect(backtraceView(undefined, 'x').groups).toEqual([]);
  });
  it('host ve instance aynıysa bir kez', () => {
    expect(callerIdentity(row('a', 'h', 1, 0, { callerInstance: 'h' }))).toEqual(['h']);
    expect(callerIdentity(row('a', 'h', 1, 0, { callerInstance: 'i' }))).toEqual(['h', 'i']);
  });
});
