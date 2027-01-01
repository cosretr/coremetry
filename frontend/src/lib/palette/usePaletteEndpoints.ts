// lib/palette/usePaletteEndpoints — v0.10.1658 (etkileşim dilimi P2, plan §1.1).
// v0.10.1653 gövdesinin endpoint (operation) ve Oracle operasyon aramaları
// AYNEN: sunucu taraflı, 200 ms debounce + stale guard; endpoint ≥2 karakter,
// Oracle ≥3 (oracleOperationQuery); trace id ise ikisi de boş.
import { useEffect, useState } from 'react';
import { api } from '@/lib/api';
import { operationTracesHref } from '@/lib/pivotHref';
import { currentRange } from '@/lib/useUrlRange';
import { oracleOperationQuery, oraclePaletteResults } from '@/lib/paletteOracle';
import type { PaletteResult } from './pages';
import { TRACE_ID_RE } from './results';
import { PALETTE_DEBOUNCE_MS, paletteServiceQuery } from './usePaletteServices';
import { timeRangeToNs } from '@/lib/utils';
import { t, currentLang } from '@/lib/i18n';
import { externalHostHref } from '@/pages/external/externalHostHref';

/** `failed`: arama düştü; boş `rows` "kayıt yok" demek değil. */
interface PaletteRead { rows: PaletteResult[]; failed: boolean }

export const PALETTE_ENDPOINT_LIMIT = 6;
export const PALETTE_ORACLE_LIMIT = 6;

/** Oracle araması için sorgu (pure): ≥3 karakter ve trace id değil. */
export function paletteOracleQuery(query: string): string | null {
  const q = oracleOperationQuery(query);
  return !q || TRACE_ID_RE.test(q) ? null : q;
}

export function usePaletteEndpoints(query: string, open: boolean, locationSearch: string): PaletteRead {
  const [endpoints, setEndpoints] = useState<PaletteResult[]>([]);
  const [failed, setFailed] = useState(false);
  // Endpoint search — server-debounced operation lookup WITHOUT eager-loading
  // the operation catalogue (10k+ ops; picker = server-side search constraint).
  useEffect(() => {
    const q = paletteServiceQuery(query);
    setFailed(false);
    if (!open || !q) { setEndpoints([]); return; }
    let cancelled = false;
    const t = window.setTimeout(() => {
      api.operationNames(undefined, q, PALETTE_ENDPOINT_LIMIT)
        .then(r => {
          if (cancelled) return;
          // v0.9.855 (UX denetimi K4) — kesin isim filtresi + pencere
          // (pivotHref ailesi); `?operation=` /traces'te SİLİNİYORDU.
          setEndpoints((r?.names ?? []).map(name => ({
            kind: 'endpoint' as const,
            label: name,
            hint: 'Endpoint',
            to: operationTracesHref({ window: currentRange(locationSearch), operation: name }),
          })));
        })
        .catch(() => { if (!cancelled) { setEndpoints([]); setFailed(true); } });
    }, PALETTE_DEBOUNCE_MS);
    return () => { cancelled = true; clearTimeout(t); };
  }, [query, open, locationSearch]);
  return { rows: endpoints, failed };
}

export function usePaletteOracleOps(query: string, open: boolean, locationSearch: string): PaletteRead {
  const [oracleOps, setOracleOps] = useState<PaletteResult[]>([]);
  const [failed, setFailed] = useState(false);
  // v0.10.1002 — Oracle operasyon adı araması: "TRANSFER_SERVICE" yazan
  // operatör o operasyonun trace'lerine gider. Etkin Oracle kaynağı yoksa
  // sunucu CH'ye gitmeden boş döner.
  useEffect(() => {
    const q = paletteOracleQuery(query);
    setFailed(false);
    if (!open || !q) { setOracleOps([]); return; }
    let cancelled = false;
    const t = window.setTimeout(() => {
      api.oracleOperations(q, PALETTE_ORACLE_LIMIT)
        .then(r => { if (!cancelled) setOracleOps(oraclePaletteResults(r, currentRange(locationSearch))); })
        .catch(() => { if (!cancelled) { setOracleOps([]); setFailed(true); } });
    }, PALETTE_DEBOUNCE_MS);
    return () => { cancelled = true; clearTimeout(t); };
  }, [query, open, locationSearch]);
  return { rows: oracleOps, failed };
}

export const PALETTE_EXTERNAL_LIMIT = 5;

/** Dış host araması için sorgu (pure): ≥3 karakter ve trace id değil. */
export function paletteExternalQuery(query: string): string | null {
  const q = query.trim();
  return q.length < 3 || TRACE_ID_RE.test(q) ? null : q;
}

/**
 * v0.10.2671 (External audit Dilim 4) — ⌘K'den /external/host: sunucu
 * tarafı host araması (/api/external?q=, MV + 30 sn serveCached), mevcut
 * pencere, varsayılan "Dış" kapsamı. ≥3 karakter (liste okuması host
 * kümesini tarar; endpoint aramasından bir harf daha seçici), 200 ms
 * debounce + bayat yanıt bekçisi; en çok 5 satır.
 */
export function usePaletteExternalHosts(query: string, open: boolean, locationSearch: string): PaletteRead {
  const [hosts, setHosts] = useState<PaletteResult[]>([]);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const q = paletteExternalQuery(query);
    setFailed(false);
    if (!open || !q) { setHosts([]); return; }
    let cancelled = false;
    const tm = window.setTimeout(() => {
      const win = currentRange(locationSearch);
      const { from, to } = timeRangeToNs(win);
      api.external({ from, to, q })
        .then(r => {
          if (cancelled) return;
          const hint = t('outb.palette.hint', currentLang());
          setHosts((r?.hosts ?? []).slice(0, PALETTE_EXTERNAL_LIMIT).map(h => ({
            kind: 'endpoint' as const,
            group: 'external' as const,
            label: h.display ? `${h.display} (${h.host})` : h.host,
            hint,
            to: externalHostHref(h.host),
          })));
        })
        .catch(() => { if (!cancelled) { setHosts([]); setFailed(true); } });
    }, PALETTE_DEBOUNCE_MS);
    return () => { cancelled = true; clearTimeout(tm); };
  }, [query, open, locationSearch]);
  return { rows: hosts, failed };
}
