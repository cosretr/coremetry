import { describe, expect, it } from 'vitest';
import { podSignals, restText, simpleSentence, splitSimpleRows, type SimplePodRow } from './tracePodSignals';
import { traceMetricsMode } from './traceMetricsUrl';
import type { RtCell, RtCellState } from './traceRuntime';
import type { PodMetricState, TracePodInfo } from './traceMetricsModel';

const res = (cpu: number, cpuLevel: string, mem: number, memLevel: string) => ({
  kind: 'ok', data: { cpuAt: cpu, cpuLimit: 1, cpuLevel, memAt: mem, memLimit: 100, memLevel },
}) as unknown as PodMetricState;
const okCell = (value: number, ref: number | null, level: string): RtCellState => ({ kind: 'ok', value, ref, level, series: [], source: 'jmx' }) as unknown as RtCellState;
const none = (): RtCellState => ({ kind: 'none' });
const row = (pod: string, sig: SimplePodRow['sig'], errors = 0): SimplePodRow => ({ pod: { pod, errors } as TracePodInfo, sig });

describe('podSignals', () => {
  it('eşiği aşanları ağırdan hafife sıralar; eşik altı ve limitsiz değer girmez', () => {
    const cells: Record<RtCell, RtCellState> = { heap: okCell(80, 100, 'warn'), gc: okCell(0.02, null, 'none'), db: okCell(20, 20, 'err') };
    const s = podSignals(res(0.95, 'err', 20, 'none'), w => cells[w], 'tr');
    expect(s.read).toBe('read');
    expect(s.over.map(o => o.id)).toEqual(['db', 'cpu', 'heap']);
    expect(s.over[0].text).toBe('20/20');
  });
  it('okunuyor / okunamadı "normal" sayılmaz', () => {
    expect(podSignals({ kind: 'loading' }, none, 'tr')).toEqual({ over: [], read: 'pending' });
    expect(podSignals({ kind: 'error', message: 'x', timeout: false }, none, 'tr').read).toBe('unread');
  });
});

describe('sade görünüm', () => {
  const normal = { over: [], read: 'read' as const };
  const over = podSignals(res(0.95, 'err', 80, 'warn'), none, 'tr');
  it('hatalı, sınırı aşan ve açık pod listede; kalanı sayılır', () => {
    const rows = [row('a', normal, 1), row('b', over), row('c', normal), row('d', { over: [], read: 'unread' }), row('e', normal)];
    const { main, rest } = splitSimpleRows(rows, 'e');
    expect(main.map(r => r.pod.pod)).toEqual(['a', 'b', 'e']);
    expect(restText(rest, 'tr')).toBe("Diğer 2 pod: 1 pod normal, 1 pod'un metriği henüz okunmadı");
  });
  it('cümle: bir pod adıyla ve iki metrikle, çok pod sayıyla, hiçbiri okunmadıysa "normal" demez', () => {
    expect(simpleSentence([row('b', over)], 'tr')).toEqual({ head: "Bir pod'da uyarı sınırı aşıldı.", pod: 'b', tail: 'CPU %95 · Bellek %80' });
    expect(simpleSentence([row('b', over), row('c', over)], 'tr').head).toBe("2 pod'da uyarı sınırı aşıldı.");
    expect(simpleSentence([row('d', { over: [], read: 'unread' })], 'tr').head).toBe('Pod metrikleri okunamadı.');
    expect(simpleSentence([row('d', normal)], 'tr').head).toMatch(/aşan yok/);
  });
});

describe('traceMetricsMode', () => {
  const m = (q: string, r: string | null = null) => traceMetricsMode(new URLSearchParams(q), r);
  it('URL > tablo parametresi taşıyan link > hatırlanan > sade', () => {
    expect(m('')).toBe('simple');
    expect(m('', 'table')).toBe('table');
    expect(m('mf=err')).toBe('table');
    expect(m('mset=res')).toBe('table');
    expect(m('mview=simple&mf=err', 'table')).toBe('simple');
    expect(m('mview=pod')).toBe('simple');
  });
});
