// Trace saklama kartının saf yardımcıları (TraceThinningCard.tsx). Kural ve
// silme sunucuda: chstore/trace_thinning.go, trace_thinning_apply.go.
import type {
  TraceThinningClass, TraceThinningClassCount, TraceThinningDay, TraceThinningRunDay, TraceThinningSettings,
} from '@/lib/types';

export const THIN_CLASSES: ReadonlyArray<{ id: TraceThinningClass; label: string; hint: string }> = [
  { id: 'hash', label: 'yüzde payı', hint: 'cityHash64(trace_id) % 100 < saklama yüzdesi' },
  { id: 'error', label: 'hatalı', hint: 'en az bir span\'i hatalı (yüzde payına girmeyenler)' },
  { id: 'ref', label: 'bağlantılı', hint: 'bir problemin kanıtı, paylaşılan trace ya da CoSRE konuşması' },
  { id: 'slow', label: 'çok yavaş', hint: 'kök servis + operasyonun o günkü p99\'unun üstü (en az 100 örnek)' },
];

/** a / b yüzde (b=0 → 0), tek ondalık. */
export function pct(a: number, b: number): number {
  if (!b || b <= 0) return 0;
  return Math.round((a / b) * 1000) / 10;
}

/** Tutulanların sınıf payları (trace bazında), toplam tutulana oranla. */
export function classShares(
  byClass: Partial<Record<TraceThinningClass, TraceThinningClassCount>>,
  keepTraces: number,
): Array<{ id: TraceThinningClass; label: string; hint: string; traces: number; share: number }> {
  return THIN_CLASSES.map(c => {
    const traces = byClass[c.id]?.traces ?? 0;
    return { ...c, traces, share: pct(traces, keepTraces) };
  });
}

export interface ThinningForm { mode: TraceThinningSettings['mode']; fullDays: string; keepPercent: string; retentionDays: string }
export type ThinningFormErrors = Partial<Record<'fullDays' | 'keepPercent' | 'retentionDays', string>>;

const intIn = (v: string, min: number, max: number): boolean => /^\d+$/.test(v.trim()) && Number(v) >= min && Number(v) <= max;

/** Form doğrulaması — sunucu Validate'inin aynası + saklama süresi. */
export function validateThinning(f: ThinningForm): ThinningFormErrors {
  const e: ThinningFormErrors = {};
  if (!intIn(f.fullDays, 1, 89)) e.fullDays = '1 ile 89 arasında olmalı';
  if (!intIn(f.keepPercent, 1, 100)) e.keepPercent = '1 ile 100 arasında olmalı';
  if (!intIn(f.retentionDays, 1, 3650)) e.retentionDays = 'En az 1 gün olmalı';
  else if (!e.fullDays && f.mode !== 'off' && Number(f.retentionDays) <= Number(f.fullDays) + 1) {
    e.retentionDays = `${Number(f.fullDays) + 1} günden uzun olmalı`;
  }
  return e;
}

/** Kaydedince şu ankinden FAZLA veri silinir mi (onay sorulur). */
export function deletesMore(cur: TraceThinningSettings, curRetention: number, f: ThinningForm): { thin: boolean; retention: boolean } {
  return {
    thin: f.mode === 'on' && (cur.mode !== 'on' || Number(f.keepPercent) < cur.keepPercent || Number(f.fullDays) < cur.fullDays),
    retention: Number(f.retentionDays) < curRetention,
  };
}

/** "20261210" → "2026-12-10". */
export const partitionDay = (p: string): string => (p.length === 8 ? `${p.slice(0, 4)}-${p.slice(4, 6)}-${p.slice(6)}` : p);

export interface ThinRow { day: string; est?: TraceThinningDay; run?: TraceThinningRunDay }

/** Tahmin ve gerçek inceltme tek satırda; yeni → eski. */
export function thinRows(days: TraceThinningDay[], run: TraceThinningRunDay[]): ThinRow[] {
  const m = new Map<string, ThinRow>();
  for (const d of days) m.set(d.day, { day: d.day, est: d });
  for (const r of run) {
    const day = partitionDay(r.partition);
    m.set(day, { ...m.get(day), day, run: r });
  }
  return [...m.values()].sort((a, b) => (a.day < b.day ? 1 : -1));
}

/** Satırın sayıları: inceltildiyse gerçek, değilse tahmin; ölçülmediyse null. */
export function rowNumbers(r: ThinRow): { spans: number; bytes: number; keepPct: number; saved: number; real: boolean } | null {
  const d = r.run;
  if (d?.stage === 'done') {
    const spans = d.spansBefore ?? 0; const bytes = d.bytesBefore ?? 0;
    return { spans, bytes, keepPct: pct(d.spansAfter ?? 0, spans), saved: Math.max(0, bytes - (d.bytesAfter ?? 0)), real: true };
  }
  if (r.est && !r.est.failed) {
    return { spans: r.est.spans, bytes: r.est.bytes, keepPct: pct(r.est.keepSpans, r.est.spans), saved: r.est.bytesSaved, real: false };
  }
  return null;
}
