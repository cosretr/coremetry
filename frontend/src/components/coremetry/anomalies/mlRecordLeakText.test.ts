// 2026-12-18 — bellek sızıntısı kaydı (pod_mem_leak) "beklenen ≈" / "normal
// aralık" demez: referansı adıyla yazar (limit + doluluk; limit yoksa pencere
// başındaki değer). Operatörün prod ekranında başlık "Value now 4.35 GiB;
// expected ≈ 4.4 GiB" yazıyordu: 4,4 GiB eğilim uyumunun ucu, bant 0 – limitti.
import { describe, it, expect } from 'vitest';
import type { MLRecordView } from '@/lib/types';
import { leakRef, isLimitBand, measureKey } from './mlRecord';
import { recordHeadline } from './mlRecordText';

const GiB = 1024 ** 3;
const T0 = 1_800_000_000;
const lv = Array.from({ length: 12 }, (_, i) => (3.4 + 0.08 * i) * GiB);
const leak = (over: Partial<MLRecordView> = {}): MLRecordView => ({
  v: 1, subject: { service: 'content-api', pod: 'pod-a', resolved: true },
  series: { source: 'thanos:c1', query: 'q', aggregation: 'sum', unit: 'bytes', stepSec: 300 },
  baseline: { expected: 4.4 * GiB, lo: 0, hi: 8 * GiB, method: 'mem_limit', stepSec: 300 },
  direction: 'up', onsetAt: T0 * 1e9, detectedAt: (T0 + 3600) * 1e9,
  peakValue: 4 * GiB, valueAtDetection: 4 * GiB, expectedValue: 4.4 * GiB, volume: 0, evidence: [], class: 'service_anomaly',
  snapshot: { t0: T0, step: 300, aggregation: 'sum', v: lv, lo: lv.map(() => 0), hi: lv.map(() => 8 * GiB) },
  title: '', detector: 'pod_mem_leak', ...over,
} as MLRecordView);
const noLimit = () => leak({ baseline: { expected: 4.4 * GiB, lo: 0, hi: 3.4 * GiB, method: 'mem_window_start', stepSec: 300 } as MLRecordView['baseline'] });

describe('leakRef', () => {
  it('limitli kayıt: limit; limitsiz kayıt: pencere başı; başka dedektör ya da yöntem: yok', () => {
    expect(leakRef(leak())).toEqual({ kind: 'limit', value: 8 * GiB });
    expect(isLimitBand(leak())).toBe(true);
    expect(leakRef(noLimit())).toEqual({ kind: 'start', value: 3.4 * GiB });
    expect(isLimitBand(noLimit())).toBe(false);
    expect(leakRef(leak({ detector: 'op_latency' }))).toBeNull();
    expect(leakRef(leak({ baseline: { ...leak().baseline, method: 'mad' } }))).toBeNull();
    expect(leakRef(leak({ baseline: { ...leak().baseline, lo: 1 } }))).toBeNull();
    expect(leakRef(leak({ baseline: { ...leak().baseline, hi: 0 } }))).toBeNull();
  });
  it('ölçü adı "değer" değil pod belleği', () => {
    expect(measureKey(leak())).toBe('mlRecord.measure.podMemory');
  });
});

describe('recordHeadline — sızıntı', () => {
  const ended = { endedAt: (T0 + 7200) * 1e9, endReason: 'recovered' } as Partial<MLRecordView>;
  it('limitli, süren kayıt: şimdiki değer, limit ve doluluk; "beklenen" yok', () => {
    const en = recordHeadline(leak(), 'pod memory', 'en');
    expect(en).toBe('Pod memory now 4.28 GiB; limit 8.00 GiB (53.5% used).');
    const tr = recordHeadline(leak(), 'pod belleği', 'tr');
    expect(tr).toBe('Pod belleği şu an 4,28 GiB; limit 8,00 GiB (%53,5 dolu).');
    expect(en).not.toContain('expected');
    expect(tr).not.toContain('beklenen');
  });
  it('limitli, biten kayıt: tespit anındaki değer', () => {
    expect(recordHeadline(leak(ended), 'pod memory', 'en')).toBe('Pod memory at detection 4.00 GiB; limit 8.00 GiB (50% used).');
    expect(recordHeadline(leak(ended), 'pod belleği', 'tr')).toBe('Pod belleği tespit anında 4,00 GiB; limit 8,00 GiB (%50 dolu).');
  });
  it('limitsiz: pencere başındaki değer', () => {
    expect(recordHeadline(noLimit(), 'pod memory', 'en')).toBe('Pod memory now 4.28 GiB; 3.40 GiB at the start of the window.');
    expect(recordHeadline(noLimit(), 'pod belleği', 'tr')).toBe('Pod belleği şu an 4,28 GiB; pencere başında 3,40 GiB.');
  });
  it('başka dedektör eski cümlede kalır', () => {
    const r = leak({ detector: 'op_memory', baseline: { ...leak().baseline, method: 'mad' } });
    expect(recordHeadline(r, 'memory', 'en')).toContain('expected ≈');
  });
});
