import { keepPreviousData, useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { BusinessCodeEntry, BusinessCodeImportInput, BusinessCodeKind, BusinessCodeResolved } from '@/lib/types';

// businessCodes — v0.10.2514 (operatör kararı 2026-11-30): iş kodları sözlüğü.
//
// Ad çözümü (`useBusinessCodeName`): her (tür, kod) kendi React Query
// girdisidir (5 dk taze — sözlük dakikada değişmez; admin yazımı anahtarı
// düşürür), ama ağ tarafında TEK istek: aynı tikte (≤15 ms) istenen kodlar
// toplanır ve GET /api/business-codes/resolve'a 100'lük gruplarla gider.
// Bir ekran 30 kod gösterse de istek bir tanedir; sunucu ETag'le 304 döner.

const BATCH_MS = 15;
const BATCH_MAX = 100;

interface Pending { kind: BusinessCodeKind; code: string; resolve: (r: BusinessCodeResolved) => void; reject: (e: unknown) => void }
let queue: Pending[] = [];
let timer: ReturnType<typeof setTimeout> | null = null;

const keyOf = (kind: string, code: string) => `${kind}\u0000${code.trim().toLowerCase()}`;

async function flush(): Promise<void> {
  const batch = queue;
  queue = [];
  timer = null;
  const uniq = new Map<string, { kind: BusinessCodeKind; code: string }>();
  for (const p of batch) if (!uniq.has(keyOf(p.kind, p.code))) uniq.set(keyOf(p.kind, p.code), { kind: p.kind, code: p.code });
  const pairs = [...uniq.values()];
  const got = new Map<string, BusinessCodeResolved>();
  try {
    for (let i = 0; i < pairs.length; i += BATCH_MAX) {
      const r = await api.resolveBusinessCodes(pairs.slice(i, i + BATCH_MAX));
      for (const it of r?.items ?? []) got.set(keyOf(it.kind, it.code), it);
    }
  } catch (e) {
    for (const p of batch) p.reject(e);
    return;
  }
  for (const p of batch) p.resolve(got.get(keyOf(p.kind, p.code)) ?? { kind: p.kind, code: p.code, found: false });
}

/** Toplu yükleyici (test için dışa açık): aynı tikteki çağrılar tek istekte. */
export function loadBusinessCodeName(kind: BusinessCodeKind, code: string): Promise<BusinessCodeResolved> {
  return new Promise((resolve, reject) => {
    queue.push({ kind, code, resolve, reject });
    if (!timer) timer = setTimeout(() => { void flush(); }, BATCH_MS);
  });
}

const NAME_KEY = 'business-code-name';
const LIST_KEY = 'business-codes';

/** Kodun sözlük adı; kod boşsa istek yok. data.found false = sözlükte yok. */
function nameQuery(kind: BusinessCodeKind, code: string | null | undefined) {
  const c = (code ?? '').trim();
  return {
    queryKey: [NAME_KEY, kind, c.toLowerCase()],
    queryFn: () => loadBusinessCodeName(kind, c),
    enabled: c !== '',
    staleTime: 5 * 60_000,
    gcTime: 30 * 60_000,
    retry: false,
  };
}

export function useBusinessCodeName(kind: BusinessCodeKind, code: string | null | undefined) {
  return useQuery(nameQuery(kind, code));
}

/** v0.10.2525 — kod listesi için aynı çözüm (aynı anahtar, aynı toplu istek); kodlarla aynı sırada. */
export function useBusinessCodeNames(kind: BusinessCodeKind, codes: readonly string[] | null | undefined) {
  return useQueries({ queries: (codes ?? []).map(c => nameQuery(kind, c)) });
}

/** Admin listesi: sunucu araması + sayfalama (önceki sayfa yeni gelene dek kalır). */
export function useBusinessCodeList(p: { q: string; kind: '' | BusinessCodeKind; page: number; pageSize: number }) {
  return useQuery({
    queryKey: [LIST_KEY, p.q, p.kind, p.page, p.pageSize],
    queryFn: ({ signal }) => api.businessCodes({ q: p.q, kind: p.kind, offset: p.page * p.pageSize, limit: p.pageSize }, signal),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}

function useInvalidate() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: [LIST_KEY] });
    void qc.invalidateQueries({ queryKey: [NAME_KEY] });
  };
}

export function useSaveBusinessCode() {
  const inv = useInvalidate();
  return useMutation({
    mutationFn: (v: { orig?: { kind: string; code: string }; entry: BusinessCodeEntry }) =>
      v.orig ? api.updateBusinessCode(v.orig, v.entry) : api.createBusinessCode(v.entry),
    onSuccess: inv,
  });
}

export function useDeleteBusinessCode() {
  const inv = useInvalidate();
  return useMutation({ mutationFn: (k: { kind: string; code: string }) => api.deleteBusinessCode(k.kind, k.code), onSuccess: inv });
}

export function useImportBusinessCodes() {
  const inv = useInvalidate();
  return useMutation({
    mutationFn: (in_: BusinessCodeImportInput) => api.importBusinessCodes(in_),
    onSuccess: r => { if (r?.applied) inv(); },
  });
}
