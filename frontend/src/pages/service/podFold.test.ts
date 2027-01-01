// Altyapı pod listesinin kısa hali: sapan, çalışmayan, açık ya da bağlantıyla istenen pod gizlenmez.
import { describe, it, expect } from 'vitest';
import { foldPods } from './podFold';
import type { MergedPodRow } from './podsMerge';

const pod = (i: number, o: Partial<MergedPodRow> = {}) => ({
  key: `k${i}`, pod: `app-${i}`, cluster: 'c1', namespace: 'n', workload: null, statusKnown: true, phase: 'Running',
  restartsUnknown: false, restarts: 0, cpuCores: 1, memBytes: 100, spans: 100, errors: 0, p95Ms: 50, source: 'both', ...o,
}) as MergedPodRow;
const many = (o: Record<number, Partial<MergedPodRow>> = {}) => Array.from({ length: 20 }, (_, i) => pod(i, o[i]));

describe('foldPods', () => {
  it.each([
    ['hepsi normal', many(), [], 10],
    ['yeniden başlatma', many({ 15: { restarts: 1 } }), [], 11],
    ['hata', many({ 15: { errors: 3 } }), [], 11],
    ['P95', many({ 15: { p95Ms: 200 } }), [], 11],
    ['CPU ve bellek', many({ 14: { cpuCores: 4 }, 15: { memBytes: 900 } }), [], 12],
    ['çalışmıyor', many({ 15: { phase: 'Pending' } }), [], 11],
    ['açık satır + ?jpod=', many(), ['k17', 'k12', null], 12],
    ['10 satır katlanmaz', many().slice(0, 10), [], 10],
  ] as const)('%s', (_, rows, keep, n) => { expect(foldPods(rows, keep)).toHaveLength(n); });
  it('sıra korunur', () => {
    expect(foldPods(many({ 15: { restarts: 1 } }), ['k12']).slice(-2).map(r => r.key)).toEqual(['k12', 'k15']);
  });
});
