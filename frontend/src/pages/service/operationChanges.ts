/**
 * operationChanges — Operations tablosunun "önceki döneme göre" işaretleri.
 * Hesap saf; yalnız belirgin değişim işaretlenir, normal satırda hiçbir şey yoktur.
 */
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { isUnread } from '@/lib/unreadParts';
import { comparedSeconds } from '@/features/entityTrio/lineMath';
import type { OperationRow, OperationSummary } from '@/lib/types';

export interface OperationChange {
  /** Çağrı hızının kaç kat arttığı / azaldığı. */
  calls?: { up: boolean; times: number };
  /** Önceki dönemin hata yüzdesi. */
  errorsWere?: number;
  /** P99'un kaç katına çıktığı. */
  p99Times?: number;
}

const MIN_TIMES = 2;
const MIN_CALLS = 100;      // altında P99 ve hız rastlantıyla iki katına çıkar
const MIN_ERRORS = 10;
const MIN_ERROR_POINTS = 1; // yüzde puanı
const MIN_P99_RISE_MS = 20;
const MIN_WINDOW_S = 30 * 60;     // kısa aralıkta 5 dakikalık kovaların ucu sayıyı oynatır
const MAX_WINDOW_S = 7 * 86_400;  // daha uzununda önceki dönem silinmiş veriye taşabilir

export function operationChange(r: OperationSummary, secs: { cur: number; prior: number }): OperationChange | null {
  if (!r.hasPrior) return null;
  const was = r.priorSpanCount ?? 0;
  const out: OperationChange = {};
  if (secs.cur > 0 && secs.prior > 0 && was > 0 && r.spanCount > 0 && Math.max(was, r.spanCount) >= MIN_CALLS) {
    const k = (r.spanCount / secs.cur) / (was / secs.prior);
    if (k >= MIN_TIMES || k <= 1 / MIN_TIMES) out.calls = { up: k > 1, times: k > 1 ? k : 1 / k };
  }
  const errWas = r.priorErrorRate ?? 0;
  if (was >= MIN_CALLS && r.errorCount >= MIN_ERRORS && r.errorRate - errWas >= MIN_ERROR_POINTS && r.errorRate >= errWas * MIN_TIMES) out.errorsWere = errWas;
  const p99Was = r.priorP99DurationMs ?? 0;
  if (Math.min(was, r.spanCount) >= MIN_CALLS && p99Was > 0 && r.p99DurationMs >= p99Was * MIN_TIMES && r.p99DurationMs - p99Was >= MIN_P99_RISE_MS) {
    out.p99Times = r.p99DurationMs / p99Was;
  }
  return Object.keys(out).length ? out : null;
}

export interface OperationChanges {
  of: (op: OperationRow) => OperationChange | null;
  /** Neden işaret yok: kıyas okunamadı ya da bu seçimde yapılmıyor. */
  note?: 'unread' | 'env' | 'window';
}

/** Tablo satırları geldikten SONRA okur; tabloyu bekletmez. */
export function useOperationChanges({ service, from, to, env, normalized, ready }: {
  service: string; from: number; to: number; env: string; normalized: boolean; ready: boolean;
}): OperationChanges {
  const windowS = (to - from) / 1e9;
  // Ortam seçiliyken özet tablo yoktur, kıyas ham kayıtları iki kez daha tarardı.
  const skip = env ? 'env' as const : windowS < MIN_WINDOW_S || windowS > MAX_WINDOW_S ? 'window' as const : undefined;
  const q = useQuery({
    queryKey: keys.services.operations(service, { from, to }, normalized, true, env),
    queryFn: () => api.serviceOperations(service, { from, to }, normalized, true, env),
    enabled: ready && !!service && !skip, staleTime: 60_000, retry: 1, placeholderData: undefined,
  });
  const byName = useMemo(() => {
    const secs = comparedSeconds(from / 1e9, to / 1e9, q.dataUpdatedAt / 1000, env);
    return new Map((q.data ?? []).map(r => [r.name, operationChange(r, secs)] as const));
  }, [q.data, q.dataUpdatedAt, from, to, env]);
  // Sunucu önceki dönemi okuyamazsa hiçbir satırda öncesi yoktur.
  const unread = isUnread(q) || (!!q.data?.length && !q.data.some(r => r.hasPrior));
  return useMemo(() => ({
    // Rotasına bölünmüş satırın öncesi bilinmez: bütün GET'lerin farkı ona yazılmaz.
    of: op => (skip || op.route || op.splitResidual ? null : byName.get(op.name) ?? null),
    note: !ready ? undefined : skip ?? (unread ? 'unread' : undefined),
  }), [byName, skip, unread, ready]);
}
