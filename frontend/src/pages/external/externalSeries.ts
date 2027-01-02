// externalSeries — v0.10.2671 (External audit Dilim 4). Detay grafiklerinin
// serileri ve liste sparkline'ı. SAF; tablo testi externalSeries.test.ts.
//
// KOVA GENİŞLİĞİ SUNUCUDAN: yanıtın `bucketSec`i (10, 60 ya da 300; host
// detayında v0.10.2673'ten beri `trendBucketSec`) — burada sabit kova yok. Sunucu yalnız
// ÇAĞRI OLAN kovaları döndürür (outbound MV; boş kova yok). Kural:
//   • Çağrı/s: pencere içindeki çağrısız TAM kova 0'dır (gerçek değer);
//     dolmakta olan son kova çizilmez (kısmi sayı düşüş değildir).
//   • Hata % ve gecikme (avg / p95 / p99): boş kovada değer uydurulmaz
//     (0 % / 0 ms yazılmaz). v0.10.2673: ızgara biliniyorsa boş kova DEĞERSİZ
//     (NaN) olarak ızgarada durur; kısa sessizliği panel köprüler
//     (dbTrendBridgeBuckets: en az 5 dk — 10 sn kovada 30 kova), uzunu boşluk
//     kalır (/database trendGrid kuralı). Izgara yoksa yalnız çağrı olan
//     kovalar (çizgi bir sonraki ölçüme bağlanır).
//   • Kaynakta olmayan kuantil (eski topoloji kaynağında p95) seri olarak
//     hiç çizilmez — boş lejant girdisi yok.
import type { ExternalSparkPoint, ExternalTrendPoint, SpanMetricSeries } from '@/lib/types';

/** Izgara tavanı: bunun üstünde sıfır doldurma yapılmaz, yalnız gelen kovalar çizilir. */
const MAX_GRID = 40_000;

/**
 * Kayan pencere (sn) — 2026-12-20 operatör: "Grafana 10 sn'lik grafikte daha
 * smooth, Coremetry kesik". Grafana değeri rate(...[1m]) gibi son 1 dk'dan
 * hesaplar; 10 sn kovayı tek başına çizmek seyrek trafikte 0 ↔ tepe zıplatır.
 * Adım bundan küçükse çağrı/s ve hata % son SMOOTH_WINDOW_SEC'in toplamından
 * (Σ çağrı / pencere, Σ hata / Σ çağrı); gecikme kova başına kalır.
 */
export const SMOOTH_WINDOW_SEC = 60;

export interface ExternalTrendSeries {
  calls: SpanMetricSeries[];
  errors: SpanMetricSeries[];
  latency: SpanMetricSeries[];
}

const finite = (v: number | undefined): v is number => typeof v === 'number' && Number.isFinite(v);

/**
 * Sunucu kovaları → üç grafik (zaman ns, kova ORTASI — Endpoint sayfasının
 * bucketsToSeries kuralı ve 2026-12-20 sayfasının davranışı). fromSec/toSec sorgu
 * penceresi (unix sn); çağrı ızgarası `floor(from/step)·step`'ten `< to`
 * son kovaya (sunucunun `>= bucketStart AND < to` sınırı).
 */
export function externalTrendSeries(
  points: ReadonlyArray<ExternalTrendPoint> | undefined,
  bucketSec: number | undefined,
  fromSec: number,
  toSec: number,
  /** Sunucunun settledToSec'i: bitişi bunu aşan kovanın sayısı eksiktir, çağrı / hata çizgisine girmez. */
  settledSec: number = toSec,
  /** p99 serisinin adı; yedek kaynakta "en yüksek 5 dk p99". */
  p99Name = 'P99',
): ExternalTrendSeries {
  const pts = [...(points ?? [])].sort((a, b) => a.bucket - b.bucket);
  if (pts.length === 0) return { calls: [], errors: [], latency: [] };
  const step = bucketSec && bucketSec > 0 ? bucketSec : 0;
  const ns = (t: number) => (t + step / 2) * 1e9;
  const rpsOf = (p: ExternalTrendPoint) => (finite(p.rps) ? p.rps : step > 0 ? p.calls / step : NaN);

  // Çağrı/s: pencere ızgarası (çağrısız tam kova 0, son kısmi kova yok).
  const bySec = new Map(pts.map(p => [p.bucket, p] as const));
  const callPts: { time: number; value: number }[] = [];
  const canFill = step > 0 && toSec > fromSec && (toSec - Math.floor(fromSec / step) * step) / step <= MAX_GRID;
  const smoothW = canFill && step < SMOOTH_WINDOW_SEC ? Math.ceil(SMOOTH_WINDOW_SEC / step) : 1;
  const smoothErr = new Map<number, number>();
  if (canFill && smoothW > 1) {
    const ring: { c: number; e: number }[] = [];
    let sc = 0;
    let se = 0;
    for (let t = Math.floor(fromSec / step) * step; t + step <= settledSec; t += step) {
      const p = bySec.get(t);
      const c = p ? p.calls : 0;
      const e = p ? p.errors : 0;
      ring.push({ c, e });
      sc += c;
      se += e;
      if (ring.length > smoothW) {
        const o = ring.shift()!;
        sc -= o.c;
        se -= o.e;
      }
      callPts.push({ time: ns(t), value: sc / (ring.length * step) });
      smoothErr.set(t, sc > 0 ? (se * 100) / sc : NaN);
    }
  } else if (canFill) {
    for (let t = Math.floor(fromSec / step) * step; t + step <= settledSec; t += step) {
      const p = bySec.get(t);
      callPts.push({ time: ns(t), value: p ? rpsOf(p) : 0 });
    }
  } else {
    for (const p of pts) callPts.push({ time: ns(p.bucket), value: rpsOf(p) });
  }

  const real = pts.filter(p => p.calls > 0);
  // v0.10.2673 — ızgara biliniyorsa değer serileri de ızgarada: çağrısız
  // kova NaN (köprü / boşluk kararı panelde, bridgeNullRuns).
  const gridTimes: number[] = [];
  if (canFill) {
    for (let t = Math.floor(fromSec / step) * step; t < toSec; t += step) gridTimes.push(t);
  }
  const realBy = new Map(real.map(p => [p.bucket, p] as const));
  const onGrid = (pick: (p: ExternalTrendPoint) => number | undefined) => {
    if (!canFill) {
      return real.filter(p => finite(pick(p))).map(p => ({ time: ns(p.bucket), value: pick(p) as number }));
    }
    const out: { time: number; value: number }[] = [];
    for (const t of new Set([...gridTimes, ...realBy.keys()])) {
      const p = realBy.get(t);
      const v = p ? pick(p) : undefined;
      out.push({ time: ns(t), value: finite(v) ? v : NaN });
    }
    return out.sort((a, b) => a.time - b.time);
  };
  const hasValue = (pick: (p: ExternalTrendPoint) => number | undefined) => real.some(p => finite(pick(p)));
  const errOf = (p: ExternalTrendPoint) => (finite(p.errorRate) ? p.errorRate : (p.errors * 100) / p.calls);
  const errPts = !real.length ? []
    : smoothErr.size
      ? [...smoothErr].map(([t, v]) => ({ time: ns(t), value: v }))
      : onGrid(errOf);
  const latency: SpanMetricSeries[] = [];
  for (const [name, pick] of [
    ['Avg', (p: ExternalTrendPoint) => p.avgMs], // v0.10.2689 (operatör: "P50 yerine average olsun")
    ['P95', (p: ExternalTrendPoint) => p.p95Ms],
    [p99Name, (p: ExternalTrendPoint) => p.p99Ms],
  ] as const) {
    if (hasValue(pick)) latency.push({ groupKey: [name], points: onGrid(pick) });
  }
  return {
    calls: callPts.length ? [{ groupKey: ['calls'], points: callPts }] : [],
    errors: errPts.length ? [{ groupKey: ['errors'], points: errPts }] : [],
    latency,
  };
}

/**
 * Liste satırının sparkline değerleri: adım başına çağrı sayısı, pencere
 * boyunca (çağrısız adım 0). stepSec yoksa (eski kaynak) yalnız gelen
 * noktalar. Boş girdi → [] (hücre boş kalır).
 */
export function sparkValues(
  spark: ReadonlyArray<ExternalSparkPoint> | undefined,
  stepSec: number | undefined,
  fromSec: number,
  toSec: number,
): number[] {
  const pts = spark ?? [];
  if (pts.length === 0) return [];
  const step = stepSec && stepSec > 0 ? stepSec : 0;
  if (!step || !(toSec > fromSec) || (toSec - fromSec) / step > 500) {
    return [...pts].sort((a, b) => a.t - b.t).map(p => p.calls);
  }
  const by = new Map<number, number>();
  for (const p of pts) by.set(p.t, (by.get(p.t) ?? 0) + p.calls);
  const grid = (start: number, end: number) => {
    const out: number[] = [];
    for (let t = start; t < end; t += step) out.push(by.get(t) ?? 0);
    return out;
  };
  // v0.10.2687 — pencere kenarındaki yarım adımlar çizilmez: dolmakta olan
  // son adım her satırın sonunda düşüş gibi görünüyordu (detay grafiğiyle
  // aynı kural). Çağrı yalnız yarım adımdaysa bütün ızgara çizilir.
  const full = grid(Math.ceil(fromSec / step) * step, Math.floor(toSec / step) * step);
  return full.some(v => v > 0) ? full : grid(Math.floor(fromSec / step) * step, toSec);
}
