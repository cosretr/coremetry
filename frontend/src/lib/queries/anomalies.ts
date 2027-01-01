import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { keys } from './keys';
import type { MLMeasureGap,
  LogPatternAnomaly, AnomalyEvent, AnomalySilence, Problem, LogPatternSeries, UnifiedAnomaliesPage, AnomalyView,
} from '@/lib/types';

// /anomalies is the heaviest fan-out page in the app — five
// independent feeds (log patterns, trace ops, metric anomalies,
// history, silences) all polled together. With React Query each
// gets its own background poll + own cache key + own retry
// state, so a transient failure in one feed doesn't blank the
// page; the others keep rendering their cached data.

export function useLogPatternAnomalies() {
  return useQuery<LogPatternAnomaly[]>({
    queryKey: keys.anomalies.logPatterns,
    queryFn: async () => (await api.logPatternAnomalies()) ?? [],
    refetchInterval: 60_000,
    // staleTime matches refetchInterval so a re-mount inside the
    // poll window doesn't fire a duplicate refetch on top of the
    // already-scheduled background poll. Pre-v0.4.79 we had
    // staleTime=50s < refetchInterval=60s which double-fetched
    // any time the operator switched tabs near the 50-60s mark.
    staleTime: 60_000,
  });
}

export function useMetricAnomalies() {
  return useQuery<Problem[]>({
    queryKey: keys.anomalies.metrics,
    queryFn: async () => (await api.metricAnomalies()) ?? [],
    refetchInterval: 60_000,
    // staleTime matches refetchInterval so a re-mount inside the
    // poll window doesn't fire a duplicate refetch on top of the
    // already-scheduled background poll. Pre-v0.4.79 we had
    // staleTime=50s < refetchInterval=60s which double-fetched
    // any time the operator switched tabs near the 50-60s mark.
    staleTime: 60_000,
  });
}

const HOUR_NS = 3600e9;
/** SAF: pencere başının saati → `since` (en az 24 saat; Go gün birimi tanımaz). */
export const eventsSince = (fromHour: number, nowMs: number): `${number}h` =>
  `${Math.max(24, Math.ceil(nowMs * 1e6 / HOUR_NS - fromHour))}h`;

// v0.10.162 — `enabled`: bant çizmeyen sayfa (servissiz pod) 60 s'lik
// zenginleştirilmiş /events sorgusunu HİÇ atmasın (fetch-on-need disiplini).
// v0.10.2721 — `scope`: servis sayfası. Sunucu o servise süzer ve pencerenin
// başına kadar geri gider (en az 24 saat); bütün servislerin son 24 saatteki 200
// olayından süzmek 7 günlük aralıkta "anomali yok" yazdırıyordu. Başlangıç saat
// başına yuvarlanır: anahtar sayısı sınırlı kalır.
export function useAnomalyEvents(enabled = true, scope?: { service: string; fromNs: number }) {
  const fromHour = scope ? Math.floor(scope.fromNs / HOUR_NS) : 0;
  // v0.9.465 — zarf; null gövde boş-dürüst zarfa normalize edilir.
  return useQuery<{ items: AnomalyEvent[]; activeTotal: number; clearedTotal: number; truncated: boolean; failed?: string[] }>({
    queryKey: scope ? keys.anomalies.serviceEvents(scope.service, fromHour) : keys.anomalies.events,
    queryFn: async () => (await (scope ? api.anomalyEvents(eventsSince(fromHour, Date.now()), 200, scope.service) : api.anomalyEvents())) ?? { items: [], activeTotal: 0, clearedTotal: 0, truncated: false },
    enabled,
    // Başka pencerenin listesi bu pencerenin "anomali yok"u gibi okunmasın.
    ...(scope ? { placeholderData: undefined } : {}),
    refetchInterval: 60_000,
    // staleTime matches refetchInterval so a re-mount inside the
    // poll window doesn't fire a duplicate refetch on top of the
    // already-scheduled background poll. Pre-v0.4.79 we had
    // staleTime=50s < refetchInterval=60s which double-fetched
    // any time the operator switched tabs near the 50-60s mark.
    staleTime: 60_000,
  });
}

/** Servis alarmlarının ölçülemediği süreler: "anomali yok" ile "ölçülemedi" ayrılsın. */
export function useMeasureGaps() {
  return useQuery<MLMeasureGap[]>({
    queryKey: keys.anomalies.measureGaps,
    queryFn: async () => (await api.mlMeasureGaps())?.gaps ?? [],
    refetchInterval: 60_000,
    staleTime: 60_000,
  });
}

const EMPTY_UNIFIED: UnifiedAnomaliesPage = { items: [], total: 0, openTotal: 0, doneTotal: 0, offset: 0, limit: 0, truncated: false };

// useUnifiedAnomalies — v0.10.2051: /anomalies birleşik listesinin bir bölüm
// sayfası (sunucu birleştirir, sıralar, sayfalar). Yoklama eski olay ucuyla
// aynı (60 sn, RQ gizli sekmede durur); staleTime = sunucu TTL'i (30 sn).
// Sayfa/süzgeç değişince önceki sayfa yerinde kalır (placeholderData).
// v0.10.2083 — sort/dir sunucuya gider ve anahtarda (lib/unifiedAnomalySort.ts).
export function useUnifiedAnomalies(p: { section: 'open' | 'done'; signal: string; offset: number; limit: number; sort?: string; dir?: 'asc' | 'desc'; view?: AnomalyView; unattached?: boolean; service?: string }, enabled = true) {
  return useQuery<UnifiedAnomaliesPage>({
    queryKey: keys.anomalies.unified(p),
    queryFn: async ({ signal }) => (await api.anomaliesUnified(p, signal)) ?? EMPTY_UNIFIED,
    enabled,
    refetchInterval: 60_000,
    staleTime: 30_000,
    placeholderData: prev => prev,
  });
}

// useUnifiedAnomalyRow — v0.10.2051: eski olayın birleşik satırı (üyeleriyle;
// detay sayfasının kanıt satırları). Yoklama yok; staleTime = sunucu TTL'i.
export function useUnifiedAnomalyRow(eventId: string) {
  return useQuery<UnifiedAnomaliesPage>({
    queryKey: keys.anomalies.unifiedRow(eventId),
    queryFn: async ({ signal }) => (await api.anomalyUnifiedRow(eventId, signal)) ?? EMPTY_UNIFIED,
    enabled: !!eventId,
    staleTime: 30_000,
  });
}

// useAnomalyEventByID — v0.10.1032 (operatör: "Anomali ve alert rule'lara
// girdiğimde drawer çıkıyor. Exception gibi detay gözükmüyor."). Problems
// kuyruğundaki tam sayfa anomali detayının okuması: tek kayıt, id ile
// (GET /api/anomalies/event?id=, v0.9.465 deep-link kurtarma ucu — yeni uç
// YOK). Sayfa açıkken bir kez; yoklama YOK (SSE anomali olayı 'anomalies'
// ağacını zaten tazeler).
//
// placeholderData: undefined BİLİNÇLİ — main.tsx küresel keepPreviousData
// koyuyor; anahtar (id) değişince `data` ÖNCEKİ olayın gövdesi olurdu ve
// detay sayfası A olayının içeriğini B'nin adresi altında gösterirdi.
//
// data === null → kayıt gerçekten yok (sunucu 404). undefined → henüz
// yüklenmedi. Ayrı tutulur: "kayıt yok" ekranını yalnız null çizmeli
// (useProblemByID sözleşmesi). 404 dışındaki her hata fırlatır.
export function useAnomalyEventByID(id: string, opts?: { enabled?: boolean }) {
  return useQuery<AnomalyEvent | null>({
    queryKey: keys.anomalies.event(id),
    queryFn: async () => {
      try {
        return (await api.anomalyEvent(id)) ?? null;
      } catch (err) {
        if (err instanceof Error && err.message.startsWith('HTTP 404')) return null;
        throw err;
      }
    },
    enabled: (opts?.enabled ?? true) && !!id,
    staleTime: 30_000,
    placeholderData: undefined,
    // Yok olan bir kimlik yeniden denemekle var olmaz.
    retry: (count, err) => (err instanceof Error && err.message.startsWith('HTTP 404') ? false : count < 2),
  });
}

// useLogPatternSeries — v0.10.1060 (operatör: "Bunu doğru yakalamış ama
// artışın ne zaman başladığını göstermiyor. Elastic'e gidip bakınca barlardan
// net görüyorum."). Log deseni anomalisi detayının bar grafiği.
//
// ES-maliyet disiplini: yalnız detay sayfası açıkken (args null → sorgu yok,
// liste ön-yüklemesi yok); staleTime = sunucu TTL'i (60 s); yoklama YALNIZ
// aktif olayda ve 60 s — refetchIntervalInBackground varsayılanı (false)
// gizli sekmede durdurur. Aktif olayda toNs = null: anahtar yoklamada sabit,
// sunucu "şimdi"yi kovaya hizalar.
//
// data === null → sunucu 404 (desen tanımı artık yok — eski satır).
// placeholderData: undefined — başka desenin barları bu olayın altında
// görünmesin (küresel keepPreviousData tuzağı, useAnomalyEventByID ile aynı).
export function useLogPatternSeries(
  args: { pattern: string; fromNs: number; toNs: number | null } | null,
  opts: { live: boolean },
) {
  return useQuery<LogPatternSeries | null>({
    queryKey: keys.anomalies.logPatternSeries(args?.pattern ?? '', args?.fromNs ?? 0, args?.toNs ?? 0),
    queryFn: async ({ signal }) => {
      if (!args) return null;
      try {
        return (await api.anomalyLogPatternSeries(
          { pattern: args.pattern, fromNs: args.fromNs, toNs: args.toNs ?? undefined }, signal)) ?? null;
      } catch (err) {
        if (err instanceof Error && err.message.startsWith('HTTP 404')) return null;
        throw err;
      }
    },
    enabled: !!args,
    staleTime: 60_000,
    refetchInterval: opts.live ? 60_000 : false,
    placeholderData: undefined,
    retry: (count, err) => (err instanceof Error && err.message.startsWith('HTTP 404') ? false : count < 1),
  });
}

export function useAnomalySilences(enabled = true) {
  return useQuery<AnomalySilence[]>({
    queryKey: keys.anomalies.silences,
    queryFn: async () => (await api.anomalySilences()) ?? [],
    enabled,
    refetchInterval: 60_000,
    // staleTime matches refetchInterval so a re-mount inside the
    // poll window doesn't fire a duplicate refetch on top of the
    // already-scheduled background poll. Pre-v0.4.79 we had
    // staleTime=50s < refetchInterval=60s which double-fetched
    // any time the operator switched tabs near the 50-60s mark.
    staleTime: 60_000,
  });
}

// Mutations — the create / delete silence calls. Both
// invalidate the anomaly feed cache so the muted item drops
// out of the live sections on the next refresh, without us
// having to manage the optimistic state by hand.
export function useCreateAnomalySilence() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: api.createAnomalySilence,
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.anomalies.all });
    },
  });
}

// v0.10.181 — karar mutasyonu; events listesi kararı taşıdığı için anomali
// sorguları tazelenir (önbellek sunucuda da düşer).
export function usePutAnomalyVerdict() {
  const qc = useQueryClient();
  return useMutation({
    // v0.10.2080 — ML olayı da eski satır şeklinde gelir (kind "ml:<dedektör>");
    // kararı ML karar ucuna yazılır (anomaly_verdicts 'ml:' önekli kimlik).
    mutationFn: async (v: { id: string } & Parameters<typeof api.putAnomalyVerdict>[1]) => {
      if (v.kind.startsWith('ml:')) {
        await api.putMlVerdict(v.id, { verdict: v.verdict, detector: v.kind.slice(3), service: v.service });
        return;
      }
      await api.putAnomalyVerdict(v.id, v);
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.anomalies.all });
    },
  });
}

export function useDeleteAnomalySilence() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: api.deleteAnomalySilence,
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.anomalies.all });
    },
  });
}

export function useBulkDeleteAnomalySilences() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: api.bulkDeleteAnomalySilences,
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.anomalies.all });
    },
  });
}
