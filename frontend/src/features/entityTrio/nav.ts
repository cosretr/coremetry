// entityTrio/nav — klasik rota adresi → durum, ve durumdan adres üreten yardımcılar.
// v0.10.2498: kimlik klasik parametrelerden (model.idFromSearch); aynı varlıkta
// durum yaması YABANCI parametreleri korur (lib/urlParams writeUrlParams:
// ?cluster / ?dbmode / ?op / ?hc / ?compare / ?lat / ?at … olduğu gibi kalır).
import { useMemo } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { writeUrlParams } from '@/lib/urlSchema';
import { crumbTarget, effectiveScope, hop, idFromSearch, trioHref, trioPath, validId, type Kind, type TrioState, type TrioTab } from './model';
import { readTrio, TRIO_SPECS, type TrioQuery } from './url';

export interface TrioNav {
  state: TrioState;
  keep: { range: string | null; env: string | null; bands?: string | null };
  /** Aynı varlık, durum yaması (panel, sekme, an …). */
  href: (patch: Partial<TrioQuery>) => string;
  /** Başka varlığa geçiş (kapsam taşıma kuralı). */
  hopHref: (kind: Kind, id: string, extra?: Partial<TrioState>) => string;
  crumbHref: (i: number) => string;
  go: (to: string, replace?: boolean) => void;
  /** Başka sayfalara giden bağlantılar için range/env sorgusu. */
  keepQs: string;
}

/** Metrik'te `?op=` eski derin bağlantıdır (Operasyonlar'a götürür). Operasyon süzgeci açıkken
 *  Metrik'e geçen adres onu `opkeep`'e taşır ki yenilenince ya da kopyalanınca Metrik açılsın;
 *  başka sekmeye dönünce `op` geri gelir. */
function keepOp(kind: Kind, tab: TrioTab, p: URLSearchParams): URLSearchParams {
  if (kind !== 'service') return p;
  const [from, to] = tab === 'metrik' ? ['op', 'opkeep'] : ['opkeep', 'op'];
  const v = p.get(from);
  if (v != null) { p.delete(from); if (!p.has(to) || tab === 'metrik') p.set(to, v); }
  return p;
}

/** SAF: adres → gezinme durumu (kanca dışı; testler doğrudan çağırır). */
export function trioNavFrom(kind: Kind, sp: URLSearchParams, go: TrioNav['go']): TrioNav | null {
  const id = idFromSearch(kind, sp);
  if (!id || !validId(kind, id)) return null;
  const q = readTrio(kind, sp);
  const state: TrioState = { kind, id, ...q, scope: effectiveScope(kind, id, q.scope) };
  // ?bands=1 (klasik anomali bantları anahtarı) sekme / varlık geçişinde korunur.
  const keep = { range: sp.get('range'), env: sp.get('env'), bands: sp.get('bands') };
  const kq = new URLSearchParams();
  if (keep.range) kq.set('range', keep.range);
  if (keep.env) kq.set('env', keep.env);
  return {
    state, keep,
    href: patch => `${trioPath(kind)}?${keepOp(kind, patch.tab ?? q.tab, writeUrlParams(sp, TRIO_SPECS[kind], patch)).toString()}`,
    hopHref: (k, i, extra) => trioHref(hop(state, k, i, extra), keep),
    crumbHref: i => trioHref(crumbTarget(state, i), keep),
    go,
    keepQs: kq.toString(),
  };
}

export function useTrioNav(kind: Kind): TrioNav | null {
  const [sp] = useSearchParams();
  const navigate = useNavigate();
  return useMemo(() => trioNavFrom(kind, sp, (to, replace) => navigate(to, { replace: !!replace })), [kind, sp, navigate]);
}
