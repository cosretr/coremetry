import type { Service } from './types';
import type { DataTableColumn, SortState } from './dataTable';
import { t, type Lang } from './i18n';

// servicesTable — pure column defs + URL-sort helpers for pages/Services.tsx
// (v0.8.251). /services was the primitive's resize-only adopter (v0.7.54)
// with a hand-rolled SortKey/NATURAL_DIR/SortTh header on the side; the page
// now runs useDataTable in serverSort mode instead, and everything the node
// vitest harness should pin — column ids that double as the backend's ?sort=
// keys, the old-link bridge, the ORDER BY sanitizer — lives here, out of the
// page file.

// SERVICE_COLS — column defs for the shared DataTable primitive. The page
// runs serverSort mode (clicking a header re-fetches a sorted page off
// service_summary_5m — CH does the ORDER BY before LIMIT/OFFSET, so the page
// reflects the GLOBAL rank), so each `sortValue` accessor is never invoked
// for ordering: it marks the column click-sortable and carries the naturalDir
// click semantics. Ids mirror the backend's ?sort= keys 1:1 — the same keys
// the pre-v0.8.251 SortKey union enumerated.
//
// Natural directions (unchanged from the old NATURAL_DIR map): name is
// alphabetical so 'asc'; apdex is a satisfaction score so 'asc' surfaces the
// WORST services first; the volume/latency columns keep the default 'desc'
// (biggest first).
export const SERVICE_COLS: DataTableColumn<Service>[] = [
  // Liste şablonu FAZ 3 — kolon türü (lib/columnType.ts): taban, hiza, font ve
  // kırpma türden; id + width beyanları DEĞİŞMEDİ (columnLayoutSig sabit, kayıtlı
  // genişlikler geçerli). Öncelik mockup'ın dar ekran tercihini izler (Error rate +
  // P99 kalır). name: yıldız 26 + sağlık noktası 16 + dil ipucu ~49 = adornPx 91; Yer varken ad
  // 345 px ister (uzun ad kırpılmadan okunsun); dar kapta tabana iner, sütun düşürmez.
  { id: 'name',      label: 'Service',    width: 280, sortValue: s => s.name, naturalDir: 'asc',
    // Geniş ekranda ad 460 px'te durur, kalan boşluk diğer sütunlara dağılır.
    type: 'entity', adornPx: 91, prefPx: 345, priority: 1, maxAutoPx: 460 },
  // 2026-12-18 (operatör onaylı mockup services-kolonlar.html) — en yüksek
  // açık öncelik + açık Problem sayısı. Sıra SUNUCUDA, tüm sayfalarda
  // (/api/services-metric-rank sort=problems, internal/api/
  // services_problem_sort.go): P1 önce, eşitlikte çok Problem önce,
  // Problem'siz servisler iki yönde de sonda. naturalDir desc = en acil önce.
  { id: 'problems',  label: 'Problems',   width: 100, type: 'status', minChars: 5, priority: 2,
    sortValue: s => (s.openProblems ?? 0) > 0 ? (4 - prioRank(s.worstPriority)) * 1e6 + (s.openProblems ?? 0) : -Infinity },
  { id: 'spanCount', label: 'Spans',      width: 130, sortValue: s => s.spanCount, type: 'number', priority: 3 },
  // Mini-grafik 80 + aralık 8 + hata hapının dolgusu 14 (ErrRate) = adornPx 102.
  { id: 'errorRate', label: 'Error rate', width: 130, sortValue: s => s.errorRate, type: 'number', minChars: 7, adornPx: 117, priority: 2 },
  { id: 'avg',       label: 'Avg',        width: 120, sortValue: s => s.avgDurationMs, type: 'duration', priority: 3 },
  // 2026-12-18 (operatör: "kolonlar arası çok boşluk, p50'yi getirelim") —
  // span medyanı. Apdex gibi kaynak anahtarından bağımsız: değer iki kaynakta
  // da span, sıra /api/services?sort=p50 (METRIC_SORT_COLS / FLEET_SORT_COLS
  // dışında). Yeni id düzen imzasını değiştirir: kayıtlı sürüklenmiş
  // genişlikler bir kez düşer, sıra / gizli seçimi kalır (columnModel).
  { id: 'p50',       label: 'P50',        width: 120, sortValue: s => s.p50DurationMs ?? -Infinity, type: 'duration', priority: 3 },
  { id: 'p99',       label: 'P99',        width: 120, sortValue: s => s.p99DurationMs, type: 'duration', priority: 2 },
  // v0.9.1111 (Faz 5 "en çok kötüleşenler") — önceki pencereye göre göreli
  // p99 değişimi. Sıralama SUNUCUDA (sort=p99Delta aday-havuzu deseni;
  // backend compare'i zorlar); sortValue yalnız kolonu tıklanabilir kılar.
  // naturalDir desc = en çok kötüleşen önce.
  { id: 'p99Delta',  label: 'P99 Δ',      width: 110, type: 'number', minChars: 7, priority: 3,
    sortValue: s => (s.priorP99Ms ?? 0) > 0 ? (s.p99DurationMs - (s.priorP99Ms as number)) / (s.priorP99Ms as number) : -Infinity },
  { id: 'apdex',     label: 'Apdex',      width: 100, sortValue: s => s.apdex, naturalDir: 'asc', type: 'number', minChars: 4, priority: 3 },
  // v0.9.1317 (entity-model A2) — service_seen MV'sinden "Son görülme".
  //
  // v0.10.2631 (operatör: "tüm kolonlara göre sıralama olmalı") — artık
  // sıralanabilir. v0.9.1317'de sortValue bilinçli yoktu: değer sayfalamadan
  // SONRA Go'da damgalanıyor, CH'nin ORDER BY'ı (servicesAggSortExpr) onu
  // göremiyor ve bilinmeyen anahtarı sessizce `spans DESC`'e düşürüyordu.
  // Sıra şimdi /api/services-metric-rank'in evren deseninde kurulur
  // (internal/api/services_last_seen_sort.go): eşleşen tüm servisler +
  // service_seen anlık görüntüsü Go'da sıralanır, sonra sayfa kesilir. Bu
  // yüzden sayfa bu sütunda /api/services'i DEĞİL o ucu çağırır
  // (FLEET_SORT_COLS, lib/servicesMetricRed.ts). naturalDir desc = en yeni önce.
  //
  // v0.9.1329 — başlık 'Son görülme' iken bu sayfanın DİĞER YEDİ başlığı
  // İngilizceydi (Service/Spans/Error rate/Avg/P99/P99 Δ/Apdex). Operatör
  // kararı: tek Türkçe başlık tutarsızlık, 'Last seen' olsun. Hücre gövdesi
  // de agoTR → fmtAgoNs (aynı dosyadaki İngilizce kardeş; yeni kopya YOK).
  // Göreli zaman ("5m ago"): minChars 10.
  // 2026-12-18 — son rollout'un imaj etiketi + yaşı (sayfa geldikten sonra
  // tek istek: /api/services-last-deploy). Sıralanmaz.
  // minChars 20: 1440'ta Δ açıkken de sığar; dar kalırsa yalnız etiket kırpılır, nokta ve yaş kalır (.svc-deploy; tarayıcıda görüldü 2026-12-18).
  { id: 'lastDeploy', label: 'Last deploy', width: 180, type: 'status', minChars: 20, priority: 3,
    // Team ve Last seen 1440'ta düşünce "+N sütun" bu başlığa biner; hücre başlıktan geniş.
    hiddenAffordPx: 14 },
  // 2026-12-18 — sahip takım (sayfanın zaten çektiği servis kataloğundan).
  // Varsayılan açık (operatör, 2026-12-29). Sıralanmaz.
  { id: 'team',      label: 'Team',       width: 140, type: 'status', minChars: 10, priority: 3 },
  // 2026-12-18'de varsayılan görünümden çıkmıştı; operatör 2026-12-29'da geri
  // istedi. Dar ekranda önce bu, sonra Team düşer ("+N sütun"). minChars 14:
  // başlığın sağındaki menü düğmesi "Last seen" yazısını kırpmasın.
  { id: 'lastSeen',  label: 'Last seen', width: 130, sortValue: s => s.lastSeen ?? 0, type: 'time', minChars: 14, priority: 3 },
];

function prioRank(p: string | undefined): number {
  return p === 'P1' ? 1 : p === 'P2' ? 2 : p === 'P3' ? 3 : 4;
}

// Çevrilen başlıklar (yeni sütunlar; diğer başlıklar v0.9.1329'dan beri İngilizce).
const COL_LABEL_KEY: Record<string, string> = {
  problems: 'services.col.problems',
  lastDeploy: 'services.col.lastDeploy',
  team: 'services.col.team',
};

// 2026-12-19 (audit S4, D1 a) — hata sütunu kaynağını yazar: span kaynağında
// hatalı span payı (4xx dahil), metrik kaynağında 5xx oranı. Tam ad hücre ipucunda.
function errColKey(metricSource: boolean): string {
  return metricSource ? 'err.col.metric' : 'err.col.span';
}

/** Sütun başlığı (dile göre; anahtarı olmayan sütunda tanımdaki etiket). */
export function serviceColLabel(id: string, lang: Lang, metricSource = false): string {
  if (id === 'errorRate') return t(errColKey(metricSource), lang);
  const key = COL_LABEL_KEY[id];
  if (key) return t(key, lang);
  return SERVICE_COLS.find(c => c.id === id)?.label ?? id;
}

// P99 Δ is drawn only while the prior-window comparison is on; without it
// every cell would read "—". `headerHidden` keeps the column sortable but
// out of <colgroup>/<thead>, and the page skips the body cell to match.
// Dil başına bir kez kurulur (kimlik sabit: useDataTable kolon dizisini memo'luyor).
const COLS_CACHE = new Map<string, DataTableColumn<Service>[]>();

export function serviceColumns(showDelta: boolean, lang: Lang = 'en', metricSource = false): DataTableColumn<Service>[] {
  const k = `${showDelta ? 1 : 0}:${lang}:${metricSource ? 'm' : 's'}`;
  let cols = COLS_CACHE.get(k);
  if (!cols) {
    cols = SERVICE_COLS.map(c => {
      const label = c.id === 'errorRate' ? t(errColKey(metricSource), lang)
        : COL_LABEL_KEY[c.id] ? t(COL_LABEL_KEY[c.id], lang) : c.label;
      if (c.id === 'p99Delta') {
        // İnceleme bulgusu (2026-12-18): operatör Δ'yı AÇIKÇA açınca P99 Δ dar
        // kapta (1280) "+N sütun"a düşmesin — öncelik 2; yerine sağdaki
        // öncelik-3 sayı sütunu (P50) düşer.
        return showDelta ? { ...c, label, priority: 2 } : { ...c, label, headerHidden: true };
      }
      return label === c.label ? c : { ...c, label };
    });
    COLS_CACHE.set(k, cols);
  }
  return cols;
}

// SORTABLE_SERVICE_COL_IDS — backend'in ?sort= olarak KABUL ETTİĞİ id'ler,
// yani sortValue taşıyan kolonlar. sanitizeServicesSort bunun üzerinden
// doğrular. v0.10.2631'den beri SERVICE_COLS'un tamamı; küme yine sortValue
// üzerinden türetilir — sıralanamayan bir kolon eklenirse kapı kendiliğinden
// daralır.
const SORTABLE_SERVICE_COL_IDS = new Set(
  SERVICE_COLS.filter(c => !!c.sortValue).map(c => c.id),
);

// The landing sort — span volume first (operator request, v0.8.259;
// error-rate-first had been the default since v0.3.0). Busiest
// services top the list; the error-rate column stays one click away.
export const DEFAULT_SERVICES_SORT: SortState = { id: 'spanCount', dir: 'desc' };

// sanitizeServicesSort — dt.sort → the ?sort=/&dir= pair /api/services
// accepts. The hook's state survives in localStorage + the URL, so a stale
// entry (an id from an older column schema, or a hand-edited link) can carry
// an id that isn't a Services column; falling back to the default pair keeps
// an unknown ORDER BY key from ever reaching the backend. Falls back as a
// PAIR — an unknown id's dir is just as untrusted as the id.
// v0.9.1317 — kapı ÜYELİK'ten SIRALANABİLİRLİK'e daraltıldı. Önceden
// "SERVICE_COLS'ta var mı" diye bakıyordu; o gün her kolon sıralanabilir
// olduğu için ikisi aynı kümeydi. 'lastSeen' bunu bozdu: listede var ama
// backend'in whitelist'inde yok, ve oradaki eşleşmeyen dal sessizce
// `spans DESC` üretiyor. Elle düzenlenmiş bir ?sort=lastSeen linki ya da
// eski bir localStorage kaydı tam olarak o sessiz yanlış sıralamayı
// verirdi.
export function sanitizeServicesSort(sort: SortState): { sort: string; dir: 'asc' | 'desc' } {
  if (sort.id && SORTABLE_SERVICE_COL_IDS.has(sort.id)) {
    return { sort: sort.id, dir: sort.dir };
  }
  return { sort: DEFAULT_SERVICES_SORT.id as string, dir: DEFAULT_SERVICES_SORT.dir };
}

// decodeLegacyServicesSort — back-compat bridge for pre-v0.8.251 links.
// Before the page adopted the primitive's `s_services` URL param, the
// deep-link shape for a sorted /services view was the backend's own
// `?sort=<col>&dir=<asc|desc>` pair. Decode that into a SortState the hook
// seeds from via urlSortFallback: it ranks BELOW `s_services` (new schema
// wins when both are present) but ABOVE the viewer's localStorage — a shared
// link's intent beats the recipient's personal default. Returns null when
// the legacy param is absent or names an unknown column; a missing /
// malformed dir falls back to the column's natural direction, matching what
// a header click on that column would have produced. READ-only: new writes
// always use `s_services`, so the old params age out of circulating links.
//
// v0.9.1317 — "unknown column" burada da SIRALANAMAYAN'ı kapsar. Bir
// legacy link zaten 'lastSeen' taşıyamaz (kolon o sürümden önce yoktu),
// ama elle yazılmış bir ?sort=lastSeen'i hook'un sort state'ine
// tohumlamanın hiçbir faydası yok: sanitizeServicesSort onu nasılsa
// varsayılana düşürür, arada UI sıralanamayan bir kolonu aktif sıralama
// sanmış olur. İki kapı aynı kümeyi kullansın.
export function decodeLegacyServicesSort(search: string): SortState | null {
  const p = new URLSearchParams(search);
  const id = p.get('sort');
  if (!id) return null;
  const col = SERVICE_COLS.find(c => c.id === id && !!c.sortValue);
  if (!col) return null;
  const dir = p.get('dir');
  return { id, dir: dir === 'asc' || dir === 'desc' ? dir : (col.naturalDir ?? 'desc') };
}
