// podFold — Altyapı'nın pod listesi: ilk 10 satır + sapan her pod. Sapma: yeniden başlatma, hata %,
// P95, CPU ya da bellek ortancanın 1,5 katını aşar (lib/normalFold) ya da pod çalışır durumda değildir. SAF.
import { foldNormalRows } from '@/lib/normalFold';
import type { MergedPodRow } from './podsMerge';

export const POD_ROWS = 10;
const OK_PHASES = new Set(['Running', 'Succeeded']);

/** `keep`: açık satır ve ?jpod= satırı normal olsa da görünür. Sıra korunur. */
export function foldPods(rows: readonly MergedPodRow[], keep: readonly (string | null)[] = []): MergedPodRow[] {
  const shown = new Set(foldNormalRows(rows, [
    r => r.restarts, r => (r.spans ? (r.errors ?? 0) / r.spans : null), r => r.p95Ms, r => r.cpuCores, r => r.memBytes,
  ], POD_ROWS).shown);
  return rows.filter(r => shown.has(r) || keep.includes(r.key) || (r.statusKnown && !!r.phase && !OK_PHASES.has(r.phase)));
}
