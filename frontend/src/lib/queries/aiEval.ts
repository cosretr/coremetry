import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { AIToolset, EvalRunOptions, EvalRunSummary, PromoteTurnRequest } from '@/lib/types';

// queries/aiEval.ts — v0.10.940 (Settings › CoSRE › Değerlendirme). Evalset
// panelinin okuma + yazma kancaları.
//
// YOKLAMA: yalnız bir koşu `running` iken 10 s (ev kuralı ≥10 s); koşu
// bitince `false` — boşta duran bir ayar sekmesi sunucuyu dövmez. Gizli
// sekmede RQ zaten durur (refetchIntervalInBackground varsayılan false;
// focusManager `visibilitychange` dinler) — runbooks.ts useRunbookExecution
// emsali, elle document.hidden koruması gereksiz.
//
// Anahtar ailesi keys.ts'e girmedi: tek tüketici bu panel ve copilot.ts
// emsali gibi kendi dosyasında yaşıyor; `aiEvalKeys.all` tek seferde
// hepsini geçersizler.
//
// Okumalar signal'i iletir (queryFn `({ signal })`): sekme ya da çekmece
// kapanınca istek kesilir.

const EVAL_KEY = ['ai-evalset'] as const;
export const aiEvalKeys = {
  all: EVAL_KEY,
  catalog: () => [...EVAL_KEY, 'catalog'] as const,
  runs: () => [...EVAL_KEY, 'runs'] as const,
  run: (id: string) => [...EVAL_KEY, 'run', id] as const,
  compare: (base: string, head: string) => [...EVAL_KEY, 'compare', base, head] as const,
  candidates: () => [...EVAL_KEY, 'candidates'] as const,
  toolExamples: () => [...EVAL_KEY, 'tool-examples'] as const,
};

/** v0.10.940 — koşu sürerken yoklama aralığı (ev tabanı 10 s). */
export const EVAL_POLL_MS = 10_000;

const anyRunning = (runs: readonly EvalRunSummary[] | undefined) => (runs ?? []).some(r => r.status === 'running');

/** Katalog: yüzeyler + üretimin kullanacağı profil. Ayar değişmedikçe
 *  sabit — 60 s taze (aynı görünümde yeniden okumaz). v0.10.940 — ama
 *  `refetchOnMount: 'always'`: alt sekme dönüşü paneli yeniden bağlar ve
 *  kardeş sekmede (Sağlayıcı ve profiller) kaydedilen ayar — ready,
 *  varsayılan profil, yüzey eşlemesi — 60 s beklemeden başlığa düşer. */
export function useEvalsetCatalog() {
  return useQuery({
    queryKey: aiEvalKeys.catalog(),
    queryFn: ({ signal }) => api.aiEvalsetCatalog(signal),
    staleTime: 60_000,
    refetchOnMount: 'always',
  });
}

/** Son 20 koşu (en yeni önce). Sürmekte olan varsa 10 s'de bir. */
export function useEvalRuns() {
  return useQuery({
    queryKey: aiEvalKeys.runs(),
    queryFn: async ({ signal }) => (await api.aiEvalsetRuns(signal))?.runs ?? [],
    staleTime: 8_000,
    refetchInterval: q => (anyRunning(q.state.data) ? EVAL_POLL_MS : false),
  });
}

/** Tek koşu + vakaları. Koşu sürerken (bu sunucudaysa ara sonuçlarla) 10 s. */
export function useEvalRun(id: string | null) {
  return useQuery({
    queryKey: aiEvalKeys.run(id ?? ''),
    queryFn: ({ signal }) => api.aiEvalsetRun(id ?? '', signal),
    enabled: !!id,
    staleTime: 8_000,
    refetchInterval: q => (q.state.data?.run?.status === 'running' ? EVAL_POLL_MS : false),
  });
}

/** v0.10.940 — iki BİTMİŞ koşunun kıyası. Bitmiş koşu değişmez: 5 dk taze,
 *  yoklama yok; 400/404 yeniden denenmez (koşu seçimi yanlışsa tekrar
 *  sormak aynı cevabı verir). */
export function useEvalCompare(base: string | null, head: string | null) {
  return useQuery({
    queryKey: aiEvalKeys.compare(base ?? '', head ?? ''),
    queryFn: ({ signal }) => api.aiEvalsetCompare(base ?? '', head ?? '', signal),
    enabled: !!base && !!head && base !== head,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

/** v0.10.940 — koşuyu BAŞLAT (202). Başarıda yeni koşu listeye hemen
 *  yazılır (ilerleme satırı bir yoklama beklemeden görünsün); her sonuçta
 *  (409 "zaten sürüyor" dahil) liste tazelenir — başka sekmenin / pod'un
 *  başlattığı koşu böylece ekrana düşer ve yoklama başlar. Hatada katalog
 *  da tazelenir: 503 = `ready` değişti (AI kapandı), Koş'un sebebi yazsın. */
/** v0.10.2513 — seçimlerden en az biri dolu mu (boş takım = otomatik, '' düşünme = canlı). */
export function hasRunOptions(o?: EvalRunOptions): o is EvalRunOptions {
  return !!o && (!!o.team?.trim() || !!o.thinking || !!o.classicPath || !!o.evidence);
}

export function useStartEvalRun() {
  const qc = useQueryClient();
  return useMutation({
    // v0.10.1311 — araç seti seçimi ('' = otomatik) gövdeye.
    // v0.10.2323 — profiles yalnız akıcılık koşusunda (en çok iki, sırayla).
    // v0.10.2331 — style yalnız akıcılık koşusunda (undefined = canlı ayar).
    // v0.10.2468 — concurrency yalnız gerçek sorular koşusunda.
    // v0.10.2496 — conversationSet yalnız döngü-önce seti koşusunda ('loopfirst').
    // v0.10.2513 — opts (takım / düşünme / klasik yol) yalnız dolu alan varsa; yoksa çağrı eskisi gibi.
    mutationFn: ({ surfaces, toolset, profiles, style, concurrency, conversationSet, opts }: { surfaces: string[]; toolset: AIToolset; profiles?: string[]; style?: boolean; concurrency?: number; conversationSet?: string; opts?: EvalRunOptions }) =>
      hasRunOptions(opts) ? api.aiEvalsetStartRun(surfaces, toolset, profiles ?? [], style, concurrency, conversationSet, opts)
        : conversationSet ? api.aiEvalsetStartRun(surfaces, toolset, profiles ?? [], style, undefined, conversationSet)
        : concurrency !== undefined ? api.aiEvalsetStartRun(surfaces, toolset, profiles ?? [], style, concurrency)
        : style !== undefined ? api.aiEvalsetStartRun(surfaces, toolset, profiles ?? [], style)
        : profiles?.length ? api.aiEvalsetStartRun(surfaces, toolset, profiles) : api.aiEvalsetStartRun(surfaces, toolset),
    onSuccess: res => {
      if (!res?.run) return;
      qc.setQueryData<EvalRunSummary[]>(aiEvalKeys.runs(), old => [res.run, ...(old ?? []).filter(r => r.id !== res.run.id)]);
    },
    onError: () => qc.invalidateQueries({ queryKey: aiEvalKeys.catalog() }),
    onSettled: () => qc.invalidateQueries({ queryKey: aiEvalKeys.runs() }),
  });
}

/** v0.10.940 — koşuyu DURDUR. Sunucu yalnız kendi sürecindeki koşuyu
 *  durdurabilir (aksi 409); her sonuçta liste + detay tazelenir. */
export function useCancelEvalRun() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.aiEvalsetCancelRun(id),
    onSettled: (_d, _e, id) => {
      qc.invalidateQueries({ queryKey: aiEvalKeys.runs() });
      qc.invalidateQueries({ queryKey: aiEvalKeys.run(id) });
    },
  });
}

/** v0.10.2111 (kalite döngüsü D6) — aday vakalar. Gecede bir değişir:
 *  yoklama yok, 60 s taze. */
export function useEvalCandidates() {
  return useQuery({
    queryKey: aiEvalKeys.candidates(),
    queryFn: ({ signal }) => api.aiEvalsetCandidates(signal),
    staleTime: 60_000,
  });
}

/** v0.10.2111 — adayı KABUL et; her sonuçta liste tazelenir. */
export function useAcceptEvalCandidate() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.aiEvalsetAcceptCandidate(id),
    onSettled: () => qc.invalidateQueries({ queryKey: aiEvalKeys.candidates() }),
  });
}

/** Araç dizisi örnekleri havuzu (dilim 1). Gecede bir değişir: yoklama yok, 60 s taze. */
export function useToolExamples() {
  return useQuery({
    queryKey: aiEvalKeys.toolExamples(),
    queryFn: ({ signal }) => api.aiToolExamples(signal),
    staleTime: 60_000,
  });
}

/** Havuz satırını gizle / geri aç; her sonuçta liste tazelenir. */
export function useHideToolExample() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { id: string; hidden: boolean }) => api.aiToolExampleHide(v.id, v.hidden),
    onSettled: () => qc.invalidateQueries({ queryKey: aiEvalKeys.toolExamples() }),
  });
}

/** v0.10.2468 — /ai "Başarısız turlar": inceleme kuyruğu (sunucu 60 s önbellekli; yoklama yok). */
export function useFailedTurns(days: 1 | 7 | 30) {
  return useQuery({
    queryKey: [...EVAL_KEY, 'failed-turns', days] as const,
    queryFn: ({ signal }) => api.aiFailedTurns(days, signal),
    staleTime: 60_000,
  });
}

/** v0.10.2532 — /ai "Döngü sağlığı" (sunucu 5 dk önbellekli; yoklama yok). */
export function useLoopHealth(days: 1 | 7 | 30) {
  return useQuery({
    queryKey: [...EVAL_KEY, 'loop-health', days] as const,
    queryFn: ({ signal }) => api.aiLoopHealth(days, signal),
    staleTime: 300_000,
  });
}

/** replay dilim 1 — başarısız turları yeniden koş; koşu listesi tazelenir
 *  (sonuç oradan, koşu sürerken 10 s yoklamayla). */
export function useReplayFailedTurns() {
  const qc = useQueryClient();
  return useMutation({
    // replay dilim 2 (v0.10.2581) — noise: gürültülü kol da koşar.
    mutationFn: ({ exchangeIds, noise }: { exchangeIds: string[]; noise?: boolean }) => api.aiReplayFailedTurns(exchangeIds, { noise }),
    onSettled: () => qc.invalidateQueries({ queryKey: aiEvalKeys.runs() }),
  });
}

/** v0.10.2468 — turu gerçek sorulara terfi et; aday listesi ve katalog (vaka sayısı) tazelenir. */
export function usePromoteTurn() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: PromoteTurnRequest) => api.aiPromoteTurn(body),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: aiEvalKeys.candidates() });
      void qc.invalidateQueries({ queryKey: aiEvalKeys.catalog() });
    },
  });
}
