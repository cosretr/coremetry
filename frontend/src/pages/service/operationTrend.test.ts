import { describe, it, expect } from 'vitest';
import { aggregateTrend, operationSeries, settleOperation } from './operationTrend';
import { settledSlots, sparkGridWindow } from '@/lib/sparkline';
import type { OperationSummary } from '@/lib/types';

// v0.10.2717 — Operations trendi sonda aşağı iniyordu: dolmamış son dilim tam
// dilim gibi çiziliyordu (Endpoints/External için v0.10.2706'da düzelen sınıf).
const op = (o: Partial<OperationSummary>): OperationSummary => ({
  name: 'GET /a', spanCount: 0, errorCount: 0, errorRate: 0, avgDurationMs: 0,
  p50DurationMs: 0, p95DurationMs: 0, p99DurationMs: 0, apdex: 0, ...o,
});
const grid = { sparkFromSec: 1000, sparkStepSec: 300, settledToSec: 1000 + 300 * 3 + 40 };

describe('dolmamış son dilim', () => {
  it('üç diziden de atılır, tam dilimler kalır', () => {
    const s = settleOperation(op({ ...grid, sparkline: [9, 9, 9, 1], errorsSparkline: [1, 0, 2, 0], p99Sparkline: [5, 6, 7, 1] }));
    expect(s.sparkline).toEqual([9, 9, 9]);
    expect(s.errorsSparkline).toEqual([1, 0, 2]);
    expect(s.p99Sparkline).toEqual([5, 6, 7]);
  });
  it('gerçek düşüş (tam dilimde 0) silinmez', () => {
    expect(settledSlots(grid, [9, 9, 0, 0])).toEqual([9, 9, 0]);
  });
  it('ızgarasız yanıt ve hiç tam dilimi olmayan pencere aynen kalır', () => {
    expect(settledSlots({}, [1, 2])).toEqual([1, 2]);
    expect(settledSlots({ ...grid, settledToSec: 1100 }, [4])).toEqual([4]);
  });
});

describe('All satırı', () => {
  it('dilim dilim toplar; bir satır bir dilim uzunsa ortak dilimlerde durur', () => {
    const a = aggregateTrend([
      op({ ...grid, sparkline: [1, 2, 3], errorsSparkline: [0, 1, 0], p99Sparkline: [5, 9, 1] }),
      op({ ...grid, sparkline: [10, 20, 30, 40], p99Sparkline: [7, 2, 3, 4] }),
      op({}),
    ]);
    expect(a.calls).toEqual([11, 22, 33]);
    expect(a.errs).toEqual([0, 1, 0]);
    expect(a.p99).toEqual([7, 9, 3]);
    expect(a.grid?.sparkFromSec).toBe(1000);
  });
  it('ızgarasız yanıtta en uzun dizi esastır (eski davranış)', () => {
    expect(aggregateTrend([op({ sparkline: [1] }), op({ sparkline: [1, 1] })]).calls).toEqual([2, 1]);
  });
  it('satır yoksa boş', () => expect(aggregateTrend([]).calls).toEqual([]));
});

describe('saatler ızgaradan', () => {
  it('okuma penceresi çizilen dilimleri kapsar', () => {
    expect(sparkGridWindow(grid, 3, { fromMs: 1, toMs: 2 })).toEqual({ fromMs: 1_000_000, toMs: 1_900_000 });
    expect(sparkGridWindow(undefined, 3, { fromMs: 1, toMs: 2 })).toEqual({ fromMs: 1, toMs: 2 });
  });
  it('satır altı grafik: nokta dilimin ortasında, çağrısız dilimin süresi yok', () => {
    const s = operationSeries(op({ ...grid, sparkline: [9, 0, 9, 1], p99Sparkline: [5, 0, 7, 1] }), 1100e9, 2300e9);
    expect(s.calls[0].points.map(p => p.time / 1e9)).toEqual([1150, 1450, 1750]);
    expect(s.p99[0].points.map(p => p.value)).toEqual([5, NaN, 7]);
    expect(s.errors).toEqual([]);
  });
});
