// cosreChartSpec — sohbete gömülen ```chart``` çitinin SAF yarısı
// (v0.9.1186, AI Faz 4.4). Testi cosreChartSpec.test.ts.
//
// Ayrı dosya, çünkü buradaki üç karar da tamamen saf ve tamamen kenar
// durumdan ibaret: DSL'in kaçışı, kırılımlı yanıtın seri→item eşlemesi ve
// seri tavanı. React içine gömülü kalsalardı hiçbiri koşturularak
// denenemezdi — oysa DSL kaçışı yanlışsa sorgu sessizce servis-geneline
// düşer (v0.9.187'nin dersi) ve tavan yanlışsa operatör eksik bir kırılıma
// "evren bu" diye bakar.

import type { CosreRouteRED, ServiceMetricRED, SpanMetricSeries } from '@/lib/types';
import type { CorePanelMultiItem } from '@/components/chart/corePanelEntry';
import { isSafeAppPath } from '@/lib/safeAppPath';

export interface CosreChartSpec {
  title?: string;
  service: string;
  // operation (v0.9.184) — verilirse grafik tek span-name'e daralır
  // (DSL: name = "..."). Boşsa servis-geneli.
  operation?: string;
  // v0.10.1032 — 'errors' (kova başına hata SAYISI; spanmetric.go aggToSQL
  // "errors" = countIf(status_code='error')): anomali tam sayfasının
  // trace_op grafiği — dedektör hata sayısını kıyaslar, oranı değil.
  agg: 'rate' | 'error_rate' | 'errors' | 'p50' | 'p95' | 'p99';
  unit?: string;
  rangeS?: number; // pencere (saniye); default 1800 (30 dk)
  // v0.9.1186 — TEK anahtar kırılım: her farklı değer için bir çizgi.
  // Tek, çünkü sohbet balonundaki ~560px kartta iki anahtarlı kırılım
  // seri sayısını çarpar ve kırılım tam da okunabilirlik için var.
  groupBy?: string;
  // v0.10.547 (Faz 3.5) — karşılaştırma: aynı pencere shiftS saniye önce, KESİKLİ
  // ikinci seri ("dün aynı saat"); source: 'metric' = metrik deposu (VM) /metric-red,
  // boş/'span' = span rollup (spanMetricBatch). Operatör kararı: karşılaştırma VM'den.
  compare?: { kind?: string; shiftS: number };
  source?: 'span' | 'metric' | 'route' | 'error_rate';
  // 2026-12-19 — source 'error_rate': sunucunun deterministik hata oranı grafiği
  // (api/chat_error_rate_chart.go). Veri GÖMÜLÜ (istemci okuma yapmaz): cari pencere
  // noktaları, önceki pencere (zamanı kaydırılmış), pencere oranları, servis linki.
  points?: { time: number; value: number }[];
  baseline?: { time: number; value: number }[];
  current?: number;
  baselineValue?: number;
  deltaPt?: number;
  href?: string;
  stepS?: number;
  /** ortam soruldu ama uygulanmadı (grafik hükümle aynı kapsamda: tüm ortamlar). */
  allEnvs?: boolean;
  /** döngü yolu: pencere bir span'in çevresi (±s), sorulan pencere değil. */
  spanHalfS?: number;
  /** kıyas penceresinin boyu farklı (kesikli çizgi cari pencerede kırpıldı). */
  unequal?: boolean;
  // v0.10.1738 — source 'route': CoSRE v2 rota incelemesi (GET /api/cosre/v2/route-red).
  // agg 'rate' = Throughput (toplam + 5xx req/s), 'p95' = Response time (p50 + p95 ms);
  // src = okunan kaynağın etiketi (VM / CH), sunucu yazar.
  route?: string;
  method?: string;
  env?: string;
  src?: 'VM' | 'CH';
  // Mutlak pencere (unix ns). Doluysa rangeS'i EZER — guided/insight
  // yolları olayın penceresini zaten biliyor, "son 30dk" cevabı kaydırırdı.
  fromNs?: number;
  toNs?: number;
}

// COSRE_SERIES_CAP — kırılımda çizilecek en fazla seri.
//
// 8: sohbet balonundaki lejant bundan sonrası için kartı yükseltmeye
// başlıyor ve 20 çizgili bir spagetti, kırılımsız tek çizgiden DAHA az
// bilgi taşıyor. Tavan ısırdığında SÖYLENİR (bkz. CosreChart) — sessizce
// ilk N'i çizmek operatöre "evren bu" dedirtirdi.
export const COSRE_SERIES_CAP = 8;

const AGG_UNIT: Record<CosreChartSpec['agg'], string> = {
  rate: 'req/s', error_rate: '%', errors: '', p50: 'ms', p95: 'ms', p99: 'ms',
};

/** dslQuote — DSL string literali için kaçış. */
function dslQuote(v: string): string {
  return v.replace(/[\\"]/g, '\\$&');
}

/**
 * cosreChartDSL — spec'ten span seçim DSL'i.
 *
 * operation yalnız TEMİZ bir string ise eklenir (v0.9.187): ParseDSL
 * satırları \n ile böldüğü için kontrol karakteri taşıyan bir değer
 * sorguyu bozar. Bozuksa servis-geneli çizeriz — yanlış bir daraltmayla
 * boş grafik göstermektense geniş ama doğru bir grafik.
 *
 * Alan `name`, http.route DEĞİL (dsl_test.go:61 ile doğrulanmıştı).
 */
export function cosreChartDSL(spec: CosreChartSpec): string {
  let dsl = `service.name = "${dslQuote(spec.service)}"`;
  const op = spec.operation;
  const clean =
    typeof op === 'string' && op !== '' &&
    ![...op].some(c => c.charCodeAt(0) < 32);
  if (clean) {
    dsl += ` AND name = "${dslQuote(op as string)}"`;
  }
  return dsl;
}

/**
 * cosreChartItems — spanMetricBatch yanıtı → CorePanel item'ları.
 *
 * Kırılımsız yanıt tek seri taşır; kırılımlı yanıt her değer için bir
 * seri. Sıralama BÜYÜKLÜĞE göre (en yüksek toplam önce), çünkü tavan
 * ısırdığında kesilenler EN AZ ilgi çekenler olmalı — alfabetik kesmek
 * "z" ile başlayan patlayan endpoint'i düşürürdü.
 */
export function cosreChartItems(
  spec: CosreChartSpec,
  series: SpanMetricSeries[] | null | undefined,
): { items: CorePanelMultiItem[]; unit: string; truncated: boolean; total: number } {
  const unit = AGG_UNIT[spec.agg] ?? '';
  const all = series ?? [];
  if (all.length === 0) {
    return { items: [], unit, truncated: false, total: 0 };
  }
  const withMag = all.map(s => ({
    s,
    // Toplam büyüklük: null noktalar atlanır (oran serilerinde istek
    // olmayan kovalar boş gelir; onları 0 saymak seriyi haksız yere aşağı
    // çekerdi).
    mag: (s.points ?? []).reduce((acc, p) => acc + (typeof p?.value === 'number' ? p.value : 0), 0),
  }));
  withMag.sort((a, b) => b.mag - a.mag);
  const total = withMag.length;
  const kept = withMag.slice(0, COSRE_SERIES_CAP);
  return {
    items: kept.map(({ s }, i) => ({
      series: [s],
      name: seriesLabel(spec, s, i, total),
      // error_rate tek seriyken hata rengini hak eder; kırılımda rol
      // vermeyiz — 8 kırmızı çizgi rolün taşıdığı anlamı yok eder.
      role: !spec.groupBy && (spec.agg === 'error_rate' || spec.agg === 'errors') ? 'error' : 'data',
    })),
    unit,
    truncated: total > COSRE_SERIES_CAP,
    total,
  };
}

/**
 * cosreEmptyNoteTR — BOŞ GRAFİK NE DEMEK (v0.10.46).
 *
 * ⚠ Bu, çitin KÖKENİ sorununun operatöre değen yarısı. `render_chart`
 * aracının kurduğu meşru bir çit ile modelin kendi yazdığı bir çit
 * arayüzde AYNI görünüyor. Model var olmayan bir servis adı uydurursa
 * sorgu geçerli çalışır, sıfır seri döner ve operatör BOŞ BİR TUVAL
 * görür — okunuşu "bu servis sessiz", yani sağlık beyanı.
 *
 * Sessiz boşluk, yanlış bir sayıdan daha tehlikeli: yanlış sayı
 * sorgulanır, boş grafik onaylanır.
 *
 * Metin bu yüzden İKİ okumayı da adıyla söylüyor ve hangisi olduğuna
 * KARAR VERMİYOR — arayüzün elinde ayırt edecek bilgi yok. Ayırmak
 * sunucunun çiti işaretlemesini gerektirir; o gelene dek doğru davranış
 * belirsizliği ilan etmek, birini seçmek değil.
 */
export function cosreEmptyNoteTR(spec: CosreChartSpec): string {
  if (!spec.service) {
    return 'Bu grafik çiti servis adı taşımıyor — kapsam kurulamadı, ' +
      'hiçbir sorgu çalıştırılmadı. Boşluk veri yokluğu değil, çit hatası.';
  }
  const scope = spec.operation ? `${spec.service} · ${spec.operation}` : spec.service;
  return `${scope} için seçilen pencerede veri dönmedi. Bu tek başına ` +
    `"servis sessiz" DEMEK DEĞİL: grafiğin kapsamı cevabın kendisinden ` +
    `geliyor ve ad yanlışsa sorgu da boş döner. Adı servis listesinden doğrula.`;
}

/**
 * seriesLabel — lejant adı.
 *
 * Kırılımsızken agg'ın kendisi (tek çizgi, "rate" yeter). Kırılımda
 * grup değeri; boş değer "(boş)" olur — Prometheus/CH boş etiketi gerçek
 * bir kova ve adsız bir çizgi lejantta okunamaz.
 */
function seriesLabel(spec: CosreChartSpec, s: SpanMetricSeries, i: number, total: number): string {
  if (!spec.groupBy) return spec.agg;
  const key = (s.groupKey ?? []).filter(Boolean).join(' · ').trim();
  if (key) return key;
  // groupKey boş geldiyse (sunucu kırılımı uygulayamadı) indeksle ayır:
  // aynı adlı iki çizgi lejantta birbirinin üstüne biner.
  return total > 1 ? `(boş) ${i + 1}` : '(boş)';
}

// ── v0.10.547 — karşılaştırma + metrik kaynağı yardımcıları (SAF) ─────────

/** Kesikli seri etiketi. */
export function compareLabelTR(shiftS: number): string {
  if (shiftS === 86400) return 'dün aynı saat';
  if (shiftS === 604800) return 'geçen hafta aynı saat';
  return `${Math.round(shiftS / 3600)} saat önce`;
}

/** Geçmiş pencerenin noktalarını şimdiki pencereye hizalar (time + shift). */
export function shiftSeries(series: SpanMetricSeries[] | null | undefined, shiftNs: number): SpanMetricSeries[] {
  return (series ?? []).map(s => ({ ...s, points: (s.points ?? []).map(p => ({ ...p, time: p.time + shiftNs })) }));
}

/** /metric-red yanıtından agg serisi (rate | error_rate | p50 | p95 | p99). */
export function metricRedSeries(resp: ServiceMetricRED | null | undefined, agg: CosreChartSpec['agg']): SpanMetricSeries[] {
  return resp?.series?.[agg] ?? [];
}

/** /metric-red serilerinin çizim birimi. v0.10.2564 (operatör: 38 ms 38 sn çiziliyordu):
 *  sunucu gecikme serilerini HER ZAMAN ms'ye çevirir (latencyScaleMs); `latencyUnit`
 *  KAYNAK metriğin birimidir (Explore bağlantısı / not için), serinin birimi değil. */
export function metricRedUnit(resp: ServiceMetricRED | null | undefined, agg: CosreChartSpec['agg']): string {
  void resp;
  return AGG_UNIT[agg] ?? '';
}

// ── v0.10.1738 — rota RED grafikleri (source 'route') ──────────────────

/** Rota grafiğinin türü: agg 'rate' → Throughput, gecikme agg'leri → Response time. */
export function routeChartKind(spec: Pick<CosreChartSpec, 'agg'>): 'throughput' | 'latency' {
  return spec.agg === 'rate' ? 'throughput' : 'latency';
}

/** Başlık SPEC'TEN DEĞİL (v0.10.43 kuralı): tür + kaynak etiketi (cevap > spec). */
export function routeChartTitle(spec: CosreChartSpec, source?: string): string {
  const t = routeChartKind(spec) === 'throughput' ? 'Throughput' : 'Response time';
  const src = source === 'VM' || source === 'CH' ? source : spec.src;
  return src ? `${t} · ${src}` : t;
}

/** Birim türden (model ya da spec belirlemez). */
export function routeChartUnit(spec: Pick<CosreChartSpec, 'agg'>): string {
  return routeChartKind(spec) === 'throughput' ? 'req/s' : 'ms';
}

/** Cevap → çizgiler (5xx çizgisi hata rolünde). Boş/biçimsiz çizgi düşer. */
export function routeChartItems(resp: CosreRouteRED | null | undefined, spec: Pick<CosreChartSpec, 'agg'>): CorePanelMultiItem[] {
  const lines = (routeChartKind(spec) === 'throughput' ? resp?.throughput : resp?.latency) ?? [];
  return lines
    .filter(l => l && typeof l.name === 'string' && Array.isArray(l.points) && l.points.length > 0)
    .map(l => ({ series: [{ groupKey: [l.name], points: l.points }], name: l.name, role: l.name === '5xx' ? 'error' as const : 'data' as const }));
}

/** Uç çağrısının parametreleri (mutlak pencere; yoksa son rangeS — çağıran tıklama/sorgu anında). */
export function routeChartParams(spec: CosreChartSpec, nowNs: number): { service: string; route: string; method?: string; env?: string; from: number; to: number } {
  const abs = !!(spec.fromNs && spec.toNs && spec.toNs > spec.fromNs);
  const to = abs ? spec.toNs! : nowNs;
  const from = abs ? spec.fromNs! : to - (spec.rangeS && spec.rangeS > 0 ? spec.rangeS : 3600) * 1e9;
  return { service: spec.service, route: spec.route ?? '', from, to,
    ...(spec.method ? { method: spec.method } : {}), ...(spec.env ? { env: spec.env } : {}) };
}

// ── 2026-12-19 — hata oranı grafiği (source 'error_rate') ──────────────

/** Biçimli nokta dizisi mi (zaman + sonlu değer). */
function cleanPoints(ps: unknown): { time: number; value: number }[] {
  if (!Array.isArray(ps)) return [];
  return ps.filter((p): p is { time: number; value: number } =>
    !!p && typeof p.time === 'number' && typeof p.value === 'number' && Number.isFinite(p.value));
}

/** Gömülü veriden çizgiler: cari (hata rolü) + önceki pencere (kesikli, soluk). Cari boşsa []. */
export function errRateChartItems(spec: CosreChartSpec, names: { current: string; baseline: string }): CorePanelMultiItem[] {
  const cur = cleanPoints(spec.points);
  if (cur.length === 0) return [];
  const items: CorePanelMultiItem[] = [{ series: [{ groupKey: [names.current], points: cur }], name: names.current, role: 'error' }];
  const base = cleanPoints(spec.baseline);
  if (base.length > 0) items.push({ series: [{ groupKey: [names.baseline], points: base }], name: names.baseline, role: 'muted', dashed: true });
  return items;
}

/** Kapsam çipi: ortam / tüm ortamlar / span çevresi penceresi (yoksa null). Metin çağırandan (i18n). */
export function errRateChartScope(spec: CosreChartSpec): { kind: 'env'; env: string } | { kind: 'allEnvs' } | { kind: 'span'; min: number } | null {
  if (typeof spec.spanHalfS === 'number' && spec.spanHalfS > 0) return { kind: 'span', min: Math.max(1, Math.round(spec.spanHalfS / 60)) };
  if (typeof spec.env === 'string' && spec.env) return { kind: 'env', env: spec.env };
  if (spec.allEnvs) return { kind: 'allEnvs' };
  return null;
}

/** Bağlantı yalnız uygulama içi yol (sunucu yazar; yine de doğrulanır). */
export function errRateChartHref(spec: CosreChartSpec): string | undefined {
  return typeof spec.href === 'string' && isSafeAppPath(spec.href) ? spec.href : undefined;
}
