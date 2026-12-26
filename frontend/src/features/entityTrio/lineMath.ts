// lineMath — v0.10.2720: Genel sekmesinin iki cümlesinin SAF çekirdeği
// (en çok artan operasyon, çağıran servisler). Emin olunamayan yerde null: cümle yok.
import type { NeighborStat, OperationSummary, ServiceNeighborsResponse } from '@/lib/types';

const B5 = 300;
/** Bu süreden kısa pencerede 5 dakikalık kova payı kıyası bozar. */
const MIN_WINDOW_S = 600;
/** Sunucunun operasyon tavanı: tavandaki listede "önceki pencerede yoktu" denemez. */
const OPS_CAP = 500;
/** Önceki toplamın bu kadarından az artış cümle değildir. */
const MIN_GROWTH = 0.05;

/**
 * İki tarafın gerçekte kapsadığı süreler (sn). Sunucu önceki pencereyi
 * floor5(from)'da keser; ortam seçili değilken okuma 5 dakikalık kovalardandır,
 * yani iki taraf da başını aşağı yuvarlar (GetOperationSummaryCompared).
 */
export function comparedSeconds(fromS: number, toS: number, nowS: number, env: string): { cur: number; prior: number } {
  const fl = (x: number) => Math.floor(x / B5) * B5;
  const prStart = fromS - (toS - fromS);
  if (env) return { cur: toS - fromS, prior: fl(fromS) - prStart };
  return { cur: Math.min(Math.max(nowS, toS), Math.ceil(toS / B5) * B5) - fl(fromS), prior: fl(fromS) - fl(prStart) };
}

export interface TopIncrease { name: string; deltaMs: number }

/** Toplam süresi (çağrı × ortalama) önceki pencereye göre en çok artan operasyon. */
export function topIncrease(rows: readonly OperationSummary[], secs: { cur: number; prior: number }): TopIncrease | null {
  // Hiçbir satırın öncesi yoksa önceki pencere okunamamış ya da boştur: kıyas yok.
  if (secs.cur < MIN_WINDOW_S || secs.prior < MIN_WINDOW_S || !rows.some(r => r.hasPrior)) return null;
  let best: TopIncrease | null = null;
  for (const r of rows) {
    if (!r.hasPrior && rows.length >= OPS_CAP) continue;
    const prior = r.hasPrior ? (r.priorSpanCount ?? 0) * (r.priorAvgDurationMs ?? 0) * (secs.cur / secs.prior) : 0;
    const deltaMs = r.spanCount * r.avgDurationMs - prior;
    if (deltaMs > prior * MIN_GROWTH && deltaMs > (best?.deltaMs ?? 0)) best = { name: r.name, deltaMs };
  }
  return best;
}

export interface CallerSummary {
  n: number;
  top: NeighborStat;
  /** Çağrı payı 0..1; liste sunucuda kesildiyse null (toplam bilinmiyor). */
  share: number | null;
}

/** Bu servisi çağıran SERVİSLER (kuyruk, dış host ve servisin kendisi sayılmaz). */
export function callerSummary(d: ServiceNeighborsResponse | null | undefined, service: string): CallerSummary | null {
  const up = (d?.upstream ?? []).filter(x => x.kind === 'service' && x.name !== service && x.calls > 0);
  if (!d || !up.length) return null;
  const top = up.reduce((a, b) => (b.calls > a.calls ? b : a));
  const complete = d.upstreamTotal <= d.upstream.length;
  return { n: up.length, top, share: complete ? top.calls / up.reduce((t, x) => t + x.calls, 0) : null };
}
