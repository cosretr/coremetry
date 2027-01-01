// problemHistory — Problem detayının "Kısa geçmiş" kutusu (2026-12-31, operatör
// onaylı): deploy ve rollout satırlarını kutu KENDİSİ, hafif annotations
// çağrısıyla okur. Eskiden rollout yalnız kapalı "Teknik kanıt"taki kök neden
// paneli açılınca geliyordu; kutu o zamana dek eksikti ve eksik olduğunu
// söylemiyordu. Ağır kök neden okuması kapalı bölümde kalır.
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { subjectKind } from '@/lib/problemSubject';
import type { AnnotationItem, AnnotationsResponse, Problem } from '@/lib/types';

/** Başlangıçtan bu kadar önceki değişiklik de görünür. */
export const HISTORY_LEAD_NS = 30 * 60e9;
/** Uzun süren Problem'de okuma başlangıçtan sonra bununla sınırlı (sunucu tavanı en eskileri tutar). */
export const HISTORY_TAIL_NS = 24 * 3600e9;
const STEP_NS = 5 * 60e9;

type HistoryProblem = Pick<Problem, 'service' | 'kind' | 'startedAt' | 'resolvedAt' | 'recentDeploy' | 'priorDeploy'>;

/** SAF: okunacak pencere; bitiş 5 dakikaya yuvarlanır (açık Problem her çizimde yeni istek atmasın). */
export function historyWindow(p: Pick<Problem, 'startedAt' | 'resolvedAt'>, nowNs: number): { fromNs: number; toNs: number } {
  const end = Math.min(p.resolvedAt || nowNs, p.startedAt + HISTORY_TAIL_NS);
  return {
    fromNs: Math.round(p.startedAt - HISTORY_LEAD_NS),
    toNs: Math.max(Math.ceil(end / STEP_NS) * STEP_NS, Math.round(p.startedAt)),
  };
}

/**
 * SAF: annotation yanıtından kutunun değişiklik satırları. Aynı sürüm deploy ve
 * rollout (cluster başına da) olarak gelir: ilki kalır. Problem'in kendi deploy
 * satırı (recentDeploy / priorDeploy) zaten çizilir, tekrarlanmaz. `max` aşılırsa
 * başlangıca en yakın olanlar kalır; sonuç zaman sırasında.
 */
export function historyChanges(items: AnnotationItem[] | null | undefined, p: HistoryProblem, max: number): AnnotationItem[] {
  const own = p.recentDeploy ?? p.priorDeploy;
  const ownTs = own ? p.startedAt - own.ageSeconds * 1e9 : 0;
  let last = '';
  return (items ?? [])
    .filter(a => (a.kind === 'deploy' || a.kind === 'rollout') && !(p.resolvedAt && a.ts > p.resolvedAt))
    .sort((a, b) => a.ts - b.ts)
    .filter(a => { if (!a.version) return true; const same = a.version === last; last = a.version; return !same; })
    .filter(a => !own || !(own.version && a.version ? a.version === own.version : Math.abs(a.ts - ownTs) < 60e9))
    .sort((a, b) => Math.abs(a.ts - p.startedAt) - Math.abs(b.ts - p.startedAt))
    .slice(0, Math.max(0, max))
    .sort((a, b) => a.ts - b.ts);
}

/** SAF: satırların yeri: Problem'in kendi deploy satırından önce · onunla tespit arası · tespitten sonra. */
export function splitHistory(rows: AnnotationItem[], p: HistoryProblem) {
  const own = p.recentDeploy ?? p.priorDeploy;
  const ownTs = own ? p.startedAt - own.ageSeconds * 1e9 : p.startedAt;
  return {
    early: rows.filter(a => a.ts <= ownTs),
    late: rows.filter(a => a.ts > ownTs && a.ts <= p.startedAt),
    after: rows.filter(a => a.ts > p.startedAt),
  };
}

/** Değişiklikler sunucuda okunurken yeniden sorma aralıkları: önce sık, sonra seyrek.
 *  Toplamı sunucunun okuma tavanını (20 sn) aşar. */
export const PENDING_WAITS_MS = [2_000, 3_000, 5_000, 10_000, 10_000];
/** Bu kadar yanıtta hâlâ gelmediyse sorma durur ve kutu "okunamadı" der. */
export const PENDING_MAX = PENDING_WAITS_MS.length + 1;

export type HistoryAnswer = AnnotationsResponse & { pendingTries: number };

/** SAF: yanıta art arda kaçıncı kez "sürüyor" geldiğini yazar; durduktan sonraki deneme baştan sayar. */
export function withPendingTries(res: AnnotationsResponse, prev: HistoryAnswer | undefined): HistoryAnswer {
  return { ...res, pendingTries: res.changesPending ? ((prev?.pendingTries ?? 0) % PENDING_MAX) + 1 : 0 };
}

/** SAF: sürüyor · okunamadı · tamam. */
export function changesState(a: HistoryAnswer | undefined): 'pending' | 'failed' | 'ok' {
  if (a?.changesPending && a.pendingTries < PENDING_MAX) return 'pending';
  return a?.changesPending || a?.changesFailed || a?.failed?.length ? 'failed' : 'ok';
}

/** Yalnız servis özneli Problem'de istek atar (`enabled` = öznesi sunucu değil). */
export function useProblemHistory(p: HistoryProblem, enabled: boolean) {
  const { fromNs, toNs } = historyWindow(p, Date.now() * 1e6);
  const on = enabled && !!p.service && p.startedAt > 0 && subjectKind(p.service, p.kind) === 'service';
  const queryKey = ['problem-history', p.service, fromNs, toNs];
  const q = useQuery({
    queryKey,
    queryFn: async ({ client }) => {
      const prev = client.getQueryData<HistoryAnswer>(queryKey);
      // Sunucu hatalı yanıtı 30 sn saklar; yeniden deneme onu atlar.
      return withPendingTries(await api.annotations(p.service, fromNs, toNs, !!(prev?.changesFailed || prev?.failed?.length), true), prev);
    },
    staleTime: 60_000,
    retry: 1,
    enabled: on,
    placeholderData: prev => prev,
    refetchInterval: x => (x.state.status !== 'error' && changesState(x.state.data) === 'pending' ? PENDING_WAITS_MS[x.state.data!.pendingTries - 1] : false),
  });
  const state = changesState(q.data);
  const failed = on && (q.isError || state === 'failed');
  const loading = on && (q.isPending || (state === 'pending' && !q.isError) || (failed && q.isFetching));
  return { items: q.data?.items, loading, failed: failed && !loading, retry: () => { void q.refetch(); } };
}
