import type { Service } from './types';
import type { DataTableColumn, SortState } from './dataTable';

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
  // P99 kalır). name: yıldız 26 + sağlık noktası 16 + dil ipucu ~49 = adornPx 91.
  { id: 'name',      label: 'Service',    width: 280, sortValue: s => s.name, naturalDir: 'asc',
    type: 'entity', adornPx: 91, priority: 1 },
  { id: 'spanCount', label: 'Spans',      width: 130, sortValue: s => s.spanCount, type: 'number', priority: 3 },
  // Mini-grafik 80 + aralık 8 = adornPx 88.
  { id: 'errorRate', label: 'Error rate', width: 130, sortValue: s => s.errorRate, type: 'number', adornPx: 88, priority: 2 },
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
  { id: 'lastSeen',  label: 'Last seen', width: 130, sortValue: s => s.lastSeen ?? 0, type: 'time', minChars: 10, priority: 3 },
];

// P99 Δ is drawn only while the prior-window comparison is on; without it
// every cell would read "—". `headerHidden` keeps the column sortable but
// out of <colgroup>/<thead>, and the page skips the body cell to match.
const SERVICE_COLS_NO_DELTA: DataTableColumn<Service>[] =
  SERVICE_COLS.map(c => (c.id === 'p99Delta' ? { ...c, headerHidden: true } : c));

export function serviceColumns(showDelta: boolean): DataTableColumn<Service>[] {
  return showDelta ? SERVICE_COLS : SERVICE_COLS_NO_DELTA;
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
