// detailsSummaries — v0.10.2132 (servis sekmeleri sadeleştirme S1,
// docs/frontend/service-tabs-plan.md §3). Details'in KAPALI bölüm satırlarının
// tek cümle özetleri. SAF: yalnız sayfada ZATEN yüklü veriden (bundle
// `info`, metrik kataloğu, Props şeridinin 7 günlük rollout okuması) kurulur;
// veri yoksa sabit açıklama. Yeni istek YOK (ana oturum kararı 2026-11-14).
// v0.10.2436 — Latency (heatmap) bölümü kalktı, Uygulama metrikleri açık
// bölüm oldu: ikisinin özeti ve kapanır kimliği de kalktı.
import type { Rollout } from '@/lib/types';
import { agoTR } from '@/lib/utils';

export const ENDPOINTS_SUMMARY = "HTTP route'ları: çağrı payı, hata oranı, p50 / p99.";
const DEPLOYS_STATIC = "Son 7 günün rollout'ları ve sürümleri.";

/** SAF: Dağıtımlar satırı. rollouts undefined = henüz okunmadı → sabit. */
export function deploysSummary(rollouts: ReadonlyArray<Pick<Rollout, 'timeUnixNs'>> | undefined, nowMs = Date.now()): string {
  if (!rollouts) return DEPLOYS_STATIC;
  if (rollouts.length === 0) return 'Son 7 günde rollout yok.';
  const last = Math.max(...rollouts.map(r => r.timeUnixNs));
  return `Son 7 günde ${rollouts.length} rollout, sonuncusu ${agoTR(last, nowMs)}.`;
}

// ── Aç/kapa hafızası (ana oturum kararı 2026-11-14, plan §7 S1/1) ────────
// Açılan bölüm sonraki ziyarette açık kalır: TEK localStorage anahtarı
// (`svc.details.open`, JSON kimlik dizisi), tarayıcı başına, servisten
// bağımsız. Okuma/yazma çağıranda try/catch'li `lib/storage` üstünden;
// burada yalnız SAF çözüm.

/** Kapanabilir bölümlerin kimlikleri (= başlık satırının id'si).
 *  v0.10.2154 — 'dtl-perf' (Performance) bölümüyle birlikte kalktı; saklı
 *  listede kalan eski kimlik parseOpenSections'ta bilinmeyen diye düşer. */
// CoSRE Faz E — 'dtl-cosre-notes': servisin ekip notları (tembel panel).
// v0.10.2436 — 'dtl-latency' (bölüm kalktı) ve 'dtl-metrics' (açık bölüm) düştü.
export const COLLAPSIBLE_SECTIONS = ['dtl-endpoints', 'dtl-runtime', 'dtl-cosre-notes'] as const;
export type CollapsibleSection = typeof COLLAPSIBLE_SECTIONS[number];

/** Windows servisinin Metrics sekmesinde Özellikler ve Uygulama metrikleri de kapanır
 *  (docs/frontend/mockups/windows-servis-metrikleri.html). */
export const WINDOWS_SECTIONS = ['dtl-props', 'dtl-metrics', ...COLLAPSIBLE_SECTIONS] as const;
export type WindowsSection = typeof WINDOWS_SECTIONS[number];
const DEFAULT_IDS: readonly string[] = COLLAPSIBLE_SECTIONS;

/** SAF: saklı ham değer → açık bölüm kümesi (bozuk / bilinmeyen kimlik yok sayılır). */
export function parseOpenSections<T extends string = CollapsibleSection>(raw: string | null | undefined, ids: readonly T[] = DEFAULT_IDS as readonly T[]): Set<T> {
  const out = new Set<T>();
  if (!raw) return out;
  try {
    const v: unknown = JSON.parse(raw);
    if (Array.isArray(v)) {
      for (const x of v) if ((ids as readonly string[]).includes(x)) out.add(x as T);
    }
  } catch { /* bozuk değer = hepsi kapalı */ }
  return out;
}

/** SAF: küme → saklanacak ham değer (sabit sıra). */
export function serializeOpenSections<T extends string = CollapsibleSection>(s: ReadonlySet<T>, ids: readonly T[] = DEFAULT_IDS as readonly T[]): string {
  return JSON.stringify(ids.filter(id => s.has(id)));
}

/** SAF: adres çapası → açılacak bölüm. `#deploys` Dağıtımlar'ın çapası. */
export function sectionForHash<T extends string = CollapsibleSection>(hash: string, ids: readonly T[] = DEFAULT_IDS as readonly T[]): T | null {
  const raw = hash.replace(/^#/, '');
  const id = raw === 'deploys' ? 'dtl-runtime' : raw;
  return ids.find(x => x === id) ?? null;
}
