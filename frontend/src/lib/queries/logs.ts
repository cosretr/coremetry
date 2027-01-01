import { readErrorRaw } from '@/lib/readError';
import { keepPreviousData, useQuery, type QueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { LogsParams, LogsTemplatesParams } from '@/lib/api';
import type { LogsResponse, LogsMyTeam, LogsScope, LogPatternsResult, LogPatternsCompareResult, LogTemplate, LogsSearchSettings, LogRow, LogFieldsError } from '@/lib/types';
import { parseServerTiming } from '@/lib/serverTiming';
import { useDebouncedValue } from '@/lib/perf/useDebouncedValue';

// /api/logs query — keyed on the full filter object so a
// pagination click or filter change caches separately.
//
// v0.8.3 (operator-reported ES incident) — /api/logs is UNCACHED on
// the backend and the Elasticsearch path opens a fresh Point-in-Time
// per call. staleTime:0 + the default refetchOnWindowFocus meant every
// tab focus / reconnect re-fired the list query → another PIT opened
// (and leaked for 2m if the operator didn't page to the end). At ES
// scale this was a measurable amplifier of the api-pod CPU climb.
// staleTime 15s keeps back-nav freshness "good enough" while collapsing
// focus refires; an explicit Next / filter change still refetches
// because the queryKey (params incl. cursor) changes. refetchOnWindowFocus
// off stops the tab-focus PIT churn outright. (No effect on CH backend
// correctness — it just fetches less.)
// v0.9.286 — this hook IS the paging surface (/logs, the only list with
// a Load-more), so it declares paging intent here rather than at each
// call site. Everything else reaches /api/logs through api.logs()
// directly, reads one page and drops the cursor; those callers now cost
// the ES cluster no retained Point-in-Time.
// v0.10.420 — opts.enabled: /logs canlı kuyruktayken statik sorgu KOŞMAZ
// (yorum yıllardır öyle diyordu; hook seçeneği yoktu → her filtre dokunuşu
// ES'te ~2 dk PIT pinliyordu).
export function useLogs(params: LogsParams, opts?: { enabled?: boolean }) {
  const pagingParams: LogsParams = { ...params, paging: true };
  return useQuery<LogsResponse>({
    queryKey: ['logs', 'list', pagingParams],
    // v0.10.1834 — akışlı yükleme göstergesi: yanıtın Server-Timing'i + tarayıcı
    // süresi yanıta iliştirilir (loadTiming; yalnız istemci alanı).
    queryFn: async ({ signal }) => {
      const t0 = performance.now();
      let header: string | null = null;
      const r = await api.logs(pagingParams, signal, h => { header = h; });
      if (!r) return r;
      return { ...r, loadTiming: { ...parseServerTiming(header), clientMs: performance.now() - t0 } };
    },
    enabled: opts?.enabled ?? true,
    staleTime: 15_000,
    refetchOnWindowFocus: false,
    // v0.8.260 — "Load more" accumulation on /logs: a cursor change
    // is a NEW query key; without a placeholder the page flashed the
    // skeleton on every append. Previous data holds the table stable
    // while the next page loads (isPlaceholderData guards the
    // accumulator from ingesting the stand-in).
    placeholderData: keepPreviousData,
  });
}

// v0.10.297 — /logs "Desenler" paneli. YALNIZ panel açıkken (enabled) —
// v0.8.270 ES-maliyet disiplini: liste prefetch'i yok, açılışta fetch.
// staleTime = sunucu TTL (30 s); anahtar TÜM parametreler.
export function useLogsPatterns(params: LogsParams & { limit?: number; sample?: number; baseline?: 1; insights?: 1 }, enabled: boolean) {
  return useQuery<LogPatternsResult>({
    queryKey: ['logs', 'patterns', params],
    queryFn: ({ signal }) => api.logsPatterns(params, signal),
    staleTime: 30_000,
    refetchOnWindowFocus: false,
    placeholderData: keepPreviousData,
    enabled,
  });
}

// v0.10.1897 (Faz 4 dilim 4.4) — iki aralık karşılaştırması. YALNIZ kullanıcı
// "Karşılaştır"da bir aralık seçince (enabled); staleTime = sunucu TTL (30 s).
export function useLogsPatternsCompare(params: LogsParams & { bfrom: number; bto: number }, enabled: boolean) {
  return useQuery<LogPatternsCompareResult>({
    queryKey: ['logs', 'patterns-compare', params],
    queryFn: ({ signal }) => api.logsPatternsCompare(params, signal),
    staleTime: 30_000,
    refetchOnWindowFocus: false,
    enabled,
  });
}

// v0.10.310 — /logs "Şablonlar" sekmesi (Drain kalıcı). YALNIZ sekme
// açıkken; staleTime = sunucu TTL (30 s); anahtar TÜM parametreler.
export function useLogsTemplates(params: LogsTemplatesParams, enabled: boolean) {
  return useQuery<LogTemplate[]>({
    queryKey: ['logs', 'templates', params],
    queryFn: ({ signal }) => api.logsTemplates(params, signal),
    staleTime: 30_000,
    refetchOnWindowFocus: false,
    placeholderData: keepPreviousData,
    enabled,
  });
}

// v0.10.1477 — /logs "Takımım" otomatik varsayılanı: kullanıcının takımı +
// özelliğin açık olup olmadığı. Ucuz uç (ES'e gitmez; sunucu 60 s cache) —
// staleTime = sunucu TTL. Hata = takımsız davranış (sayfa bugünkü gibi).
export function useLogsMyTeam() {
  return useQuery<LogsMyTeam>({
    queryKey: ['logs', 'my-team'],
    queryFn: ({ signal }) => api.logsMyTeam(signal),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// v0.10.1883 (Log Search Faz 3 dilim 3.4) — görünen sayfanın trace çipleri için
// TEK önizleme isteği (ClickHouse MV). Anahtar sıralı kimlikler; staleTime =
// sunucu TTL (30 s). Satırlar yüklendikten SONRA (akış sırası: satırlar →
// önizleme). Kimlik yoksa istek yok.
export function useLogsTracePreview(items: { id: string; tsNs: number }[], enabled: boolean) {
  const key = items.map(i => i.id).sort().join(',');
  return useQuery({
    queryKey: ['logs', 'trace-preview', key, items.length ? Math.min(...items.map(i => i.tsNs)) : 0, items.length ? Math.max(...items.map(i => i.tsNs)) : 0],
    queryFn: ({ signal }) => api.logsTracePreview(items, signal),
    enabled: enabled && items.length > 0,
    staleTime: 30_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// v0.10.1855 (Log Search Faz 2 dilim 2.4) — /logs kapsamı: kullanıcının
// servisleri + seçici sağlığı. Ucuz uç (ES'e gitmez; sunucu 60 s cache) —
// staleTime = sunucu TTL. Hata = kapsamsız (bugünkü) davranış.
export function useLogsScope() {
  return useQuery<LogsScope>({
    queryKey: ['logs', 'scope'],
    queryFn: ({ signal }) => api.logsScope(signal),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// v0.10.1831 (Log Search Faz 1 dilim 1.8) — /logs örnek boyu üst sınırı
// (system_settings logs_search). Ucuz uç (ES'e gitmez); sunucu ayarı 30 sn
// tazelenir — staleTime 60 sn. Hata = varsayılan tavan (istemci 2000 varsayar).
export function useLogsSearchSettings() {
  return useQuery<LogsSearchSettings>({
    queryKey: ['logs', 'search-settings'],
    queryFn: ({ signal }) => api.getLogsSearchSettings(signal),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// v0.10.1831 — dar `_source` satırının TAM dokümanı; YALNIZ satır açılınca
// (queryClient.fetchQuery ile, ES-maliyet disiplini: liste boyunca ön-yükleme
// yok). Sunucu ve RQ 60 sn önbellekte tutar; aynı satır yeniden açılınca istek yok.
export function logsDocQuery(ref: string) {
  return {
    queryKey: ['logs', 'doc', ref] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) => api.logsDoc(ref, signal),
    staleTime: 60_000,
    retry: false as const,
  };
}
export type LogsDocRow = LogRow;

// ── Logs yan panelleri + SpanDetail log bölümü (2026-11-21) ─────────────
// Eski effect-fetch'lerin hook karşılıkları. Ortak kurallar: signal geçer
// (panel kapanınca / girdi değişince ES isteği kesilir), retry YOK (eski
// effect'ler tek atıştı; hata durumları çağıranda aynı çiziliyor),
// odaklanmada yeniden çekme yok (ES-maliyet disiplini).

export type LogsContextParams = Parameters<typeof api.logsContext>[0];

// Pivot ±n bağlam (LogContextModal, /logs ?doc= çözümü). null = kapalı.
// staleTime = sunucu önbelleği (15 s).
export function useLogsContext(params: LogsContextParams | null) {
  return useQuery({
    queryKey: ['logs', 'context-window', params],
    queryFn: ({ signal }) => api.logsContext(params!, signal),
    enabled: !!params,
    staleTime: 15_000,
    retry: false,
    refetchOnWindowFocus: false,
  });
}

// SpanDetail "Logs" bölümü: trace'in TÜM logları (≤50), trace penceresine
// sınırlı (v0.8.180 — trace_id ile tam indeks taraması yok). Trace
// değişince önceki liste yenisi gelene dek kalır (eski effect de state'i
// sıfırlamıyordu).
export function useTracePanelLogs(traceId: string, from: number | undefined, to: number | undefined) {
  const params: LogsParams = { traceId, from, to, limit: 50 };
  return useQuery<LogsResponse>({
    queryKey: ['logs', 'trace-panel', params],
    queryFn: ({ signal }) => api.logs(params, signal),
    enabled: !!traceId,
    staleTime: 15_000,
    retry: false,
    refetchOnWindowFocus: false,
    placeholderData: keepPreviousData,
  });
}

// /logs alan kenar çubuğu — CompactLogSearch ile AYNI anahtar (tek istek).
export function useLogsFields(enabled = true) {
  return useQuery({
    queryKey: ['logs', 'fields'],
    queryFn: ({ signal }) => api.logsFields(signal),
    enabled,
    // Okunamayan liste taze sayılmaz: sonraki açılış yeniden sorar.
    staleTime: q => (q.state.data?.error ? 0 : 300_000),
    retry: false,
    refetchOnWindowFocus: false,
  });
}

/**
 * "İptal": süren log okumaları kesilir. Alan listesi ve alan araması HARİÇ:
 * ilk okuması kesilen liste hatasız ve verisiz kalır, kendiliğinden dönmez.
 */
export function cancelLogSearches(qc: QueryClient): void {
  void qc.cancelQueries({
    queryKey: ['logs'],
    predicate: q => q.queryKey[1] !== 'fields' && q.queryKey[1] !== 'fields-search',
  });
}

/** Alan listesinin durumu — kenar çubuğu yükleniyor / hata + Yeniden dene çizer. */
export interface LogFieldsStatus { loading: boolean; error: LogFieldsError | null; onRetry: () => void }

export function logFieldsStatus(q: ReturnType<typeof useLogsFields>): LogFieldsStatus {
  return {
    loading: q.isFetching && !q.data?.fields.length,
    error: q.isError ? { kind: 'error', message: readErrorRaw(q.error) } : (q.data?.error ?? null),
    onRetry: () => { void q.refetch(); },
  };
}

/** Sunucu tarafı alan araması bu uzunluktan sonra başlar. */
export const FIELD_SEARCH_MIN = 2;

/**
 * Kesilmiş listede arama: `cut` değilse ya da kutu boşken istek YOK. Sunucu
 * saklı eşlemede arar (belge aranmaz), en çok 100 yol döner.
 */
export function useLogFieldSearch(needle: string, cut: boolean) {
  const n = needle.trim().toLowerCase();
  const settled = useDebouncedValue(n, 300);
  const on = cut && n.length >= FIELD_SEARCH_MIN;
  const q = useQuery({
    queryKey: ['logs', 'fields-search', settled],
    queryFn: ({ signal }) => api.logsFieldSearch(settled, signal),
    enabled: on && settled === n,
    staleTime: s => (s.state.data?.error ? 0 : 60_000),
    retry: false,
    refetchOnWindowFocus: false,
  });
  const current = on && settled === n;
  return {
    active: on,
    data: current && !q.isError && !q.data?.error ? q.data : undefined,
    loading: on && (!current || q.isFetching),
    failed: current && !q.isFetching && (q.isError || !!q.data?.error),
    retry: () => { void q.refetch(); },
  };
}

// Kibana derin-link ayarı (v0.5.236): kapalı/eksikse buton çizilmez.
export function useKibanaSettings() {
  return useQuery({
    queryKey: ['settings', 'kibana'],
    queryFn: async ({ signal }) => (await api.getKibanaSettings(signal)) ?? null,
    // 0: her /logs açılışı tazeler (eski mount-effect'i) — Settings'te
    // kaydedilen değişiklik bir sonraki açılışta görünür.
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
}
