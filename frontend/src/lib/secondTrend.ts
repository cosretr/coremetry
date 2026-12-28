// secondTrend — 2026-12-28 (operatör: "saniyelik yapsak çok mu yük gelir" →
// ölçüldü → "Aç"). ≤ 10 dakikalık pencerede istek ve hata çizgisi 1 saniyelik:
// /api/trend/seconds ekrandaki tek öğenin ham span'lerini sayar (chstore
// trend_seconds.go). Süre grafikleri 10 saniyede kalır: saniyede birkaç on
// çağrının p99'u o saniyenin en yavaş çağrısıdır.
//
// Yanıt boşsa (seyrek, ağır, hata) çağıran kendi 10 saniyelik serisini çizer;
// bu okuma hiçbir grafiği bekletmez ve boşaltmaz.
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { SecondTrend, SpanMetricSeries } from '@/lib/types';

/** 1 saniyelik çizimin en uzun penceresi (sn, dahil); sunucudaki secondTrendMaxWindow. */
export const SECOND_TREND_MAX_SEC = 600;

/** Hata yüzdesinin 1 saniyede çizilmesi için ortalama çağrı (sn başına). Altında tek hata
 *  %10-20 zıplama çizer; hata yüzdesi 10 saniyede kalır (sunucunun kova başına 50 çağrı kuralı). */
export const SECOND_ERROR_PCT_MIN = 50;

export interface SecondTrendParams {
  kind: 'service' | 'endpoint' | 'db';
  service?: string; env?: string; entry?: boolean;
  path?: string; rpc?: boolean; method?: string;
  system?: string; instance?: string; dbName?: string;
}

type Pts = SpanMetricSeries['points'];
export interface SecondSeries {
  /** İstek / sn. */
  calls: Pts;
  /** Hata / sn ve başarılı / sn (toplam calls). */
  errors: Pts; ok: Pts;
  /** Hata %; null = saniyelik çizmek için seyrek. */
  errorPct: Pts | null;
}

/** Pencere 1 saniyeye uygun mu (ns). */
export function secondTrendWindow(fromNs: number, toNs: number): boolean {
  const sec = (toNs - fromNs) / 1e9;
  return sec > 0 && Math.round(sec) <= SECOND_TREND_MAX_SEC;
}

/**
 * secondSeries — SAF: saniye ızgarası. Çağrısız saniye 0'dır (ölçülmüş);
 * settledToSec'ten sonraki saniye çizilmez (span'leri daha yazılmamış olabilir).
 * Yanıt yok / boş → null.
 */
export function secondSeries(trend: SecondTrend | null | undefined): SecondSeries | null {
  if (!trend || trend.points.length === 0) return null;
  const at = new Map(trend.points.map(p => [p.s, p]));
  const end = Math.min(trend.toSec, trend.settledToSec);
  const out: SecondSeries = { calls: [], errors: [], ok: [], errorPct: [] };
  let total = 0;
  for (let s = trend.fromSec; s < end; s++) {
    const p = at.get(s);
    const c = p?.c ?? 0, e = p?.e ?? 0, time = s * 1e9;
    total += c;
    out.calls.push({ time, value: c });
    out.errors.push({ time, value: e });
    out.ok.push({ time, value: Math.max(0, c - e) });
    out.errorPct!.push({ time, value: c > 0 ? (e / c) * 100 : NaN });
  }
  if (out.calls.length < 2) return null;
  if (total < SECOND_ERROR_PCT_MIN * out.calls.length) out.errorPct = null;
  return out;
}

/** Saniyelik seri; pencere uzunsa, params null ise ya da yanıt boşsa null. */
export function useSecondTrend(params: SecondTrendParams | null, fromNs: number, toNs: number): SecondTrend | null {
  const on = !!params && secondTrendWindow(fromNs, toNs);
  const q = useQuery({
    queryKey: ['trend-seconds', params, fromNs, toNs],
    queryFn: ({ signal }) => api.trendSeconds(params!, fromNs, toNs, signal),
    enabled: on,
    staleTime: 10_000,
    retry: false,
  });
  return on ? q.data ?? null : null;
}
