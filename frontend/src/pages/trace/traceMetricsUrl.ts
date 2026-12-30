// traceMetricsUrl.ts — v0.10.968 — Trace › Metrics URL durumu (SAF okuma + yazma).
//
// v0.10.968 — URL görünümün tek kaynağı (frontend-design-system §4 (eski frontend-conventions)): seçim
// (mpod), pencere (mwin), süzgeç (mf), arama (mq), gruplama (mgrp). Hepsi
// replace:true ile yazılır. v0.10.2207 — karşılaştırma (mpod listesi), kardeş
// çizgileri (msib) ve odak görünümü (mview) kalktı: mpod TEK pod.
//
// YAZICI ÜST KÜMEDEN kurar: Trace.tsx `span`/`tab`/`xn`i ham
// `history.replaceState` ile yazar ve router'ı haberdar ETMEZ — router'ın
// `prev`i bayat bir ALT KÜME olur. `prev`i kopyalayan bir yazıcı `tab=metrics`
// ve `span`i sessizce silerdi (v0.8.256 sınıfı; eski panel de bu kusuru
// taşıyordu). Bu yüzden `next` `window.location.search`ten kurulur
// (applyTraceMetricsPatch'e çağıran onu verir).
import {
  TRACE_METRICS_DEFAULT_WINDOW, TRACE_METRICS_URL_PARAMS, TRACE_METRICS_WINDOWS,
  type TraceMetricsFilter, type TraceMetricsGrouping, type TraceMetricsMode, type TraceMetricsWindow,
} from './traceMetricsModel';
import { readUrlParams, urlSpec, writeUrlParams, z, zParam, type UrlSchema } from '@/lib/urlSchema';
import type { TraceMetricsView } from './traceRuntime';

export { TRACE_METRICS_URL_PARAMS };

// v0.10.2516 — pod tablosunun görünümü (Runtime | Kaynak) lib/urlSchema ile:
// varsayılan 'runtime' yazılmaz; `mset=res` Kaynak. Runtime yalnız en az bir
// pod'un sinyali çözülünce geçerli (traceRuntime.effectiveView).
const VIEWS: readonly TraceMetricsView[] = ['runtime', 'res'];
const zView: UrlSchema<TraceMetricsView> = z.pipe(z.string(), z.transform(s => s as TraceMetricsView))
  .check(z.refine(v => VIEWS.includes(v)));
export const TRACE_METRICS_VIEW_SPEC = urlSpec({ mset: zParam<TraceMetricsView>(zView, 'runtime') });

// 2026-12-30 — sekmenin görünümü. URL'de yoksa: tabloya ait bir parametre (süzgeç, arama,
// gruplama, Kaynak) taşıyan link ayrıntılı açılır; yoksa tarayıcıda hatırlanan, o da yoksa sade.
const zMode: UrlSchema<TraceMetricsMode | ''> = z.pipe(z.string(), z.transform(s => s as TraceMetricsMode | ''))
  .check(z.refine(v => v === '' || v === 'simple' || v === 'table'));
export const TRACE_METRICS_MODE_SPEC = urlSpec({ mview: zParam<TraceMetricsMode | ''>(zMode, '') });
export function traceMetricsMode(sp: URLSearchParams, remembered: string | null): TraceMetricsMode {
  const m = readUrlParams(sp, TRACE_METRICS_MODE_SPEC).mview;
  if (m) return m;
  if (['mf', 'mq', 'mgrp', 'mset'].some(k => sp.get(k))) return 'table';
  return remembered === 'table' ? 'table' : 'simple';
}

const FILTERS: readonly TraceMetricsFilter[] = ['err', 'crit', 'slow'];

export interface TraceMetricsUrlState {
  /** Seçili pod; kapalıysa ya da pod yoksa ''. */
  pod: string;
  /** `mpod=-`: panel AÇIKÇA kapatıldı. */
  closed: boolean;
  /** `mpod` URL'de yoktu → varsayılan seçim kullanıldı. */
  isDefault: boolean;
  win: TraceMetricsWindow;
  filter: TraceMetricsFilter;
  query: string;
  grouping: TraceMetricsGrouping;
  /** v0.10.2516 — istenen tablo görünümü (çözülen sinyal yoksa Kaynak'a düşer). */
  view: TraceMetricsView;
}

/** v0.10.968 — `mpod` doğrulaması: bilinmeyen ad → varsayılan; `-` kapalı;
 *  yok → varsayılan. v0.10.2207 — tek pod (eski virgüllü linkte ilk bilinen ad). */
export function parseMpod(
  raw: string | null, byPod: ReadonlyMap<string, { service: string }>,
): { kind: 'default' } | { kind: 'closed' } | { kind: 'pod'; pod: string } {
  const v = (raw ?? '').trim();
  if (!v) return { kind: 'default' };
  if (v === '-') return { kind: 'closed' };
  const known = v.split(',').map(s => s.trim()).find(p => p && byPod.has(p));
  return known ? { kind: 'pod', pod: known } : { kind: 'default' };
}

/** v0.10.968 — URL → görünüm durumu. `defaultPod` = modelin varsayılan seçimi. */
export function parseTraceMetricsUrl(
  sp: URLSearchParams, byPod: ReadonlyMap<string, { service: string }>, defaultPod: string,
): TraceMetricsUrlState {
  const m = parseMpod(sp.get('mpod'), byPod);
  const pod = m.kind === 'pod' ? m.pod : m.kind === 'default' ? defaultPod : '';
  const winRaw = Number(sp.get('mwin'));
  const win = (TRACE_METRICS_WINDOWS as readonly number[]).includes(winRaw)
    ? (winRaw as TraceMetricsWindow) : TRACE_METRICS_DEFAULT_WINDOW;
  const f = sp.get('mf') ?? '';
  const filter: TraceMetricsFilter = (FILTERS as readonly string[]).includes(f) ? (f as TraceMetricsFilter) : 'all';
  return {
    pod,
    closed: m.kind === 'closed',
    isDefault: m.kind === 'default',
    win,
    filter,
    query: sp.get('mq') ?? '',
    grouping: sp.get('mgrp') === 'flat' ? 'flat' : 'service',
    view: readUrlParams(sp, TRACE_METRICS_VIEW_SPEC).mset,
  };
}

export interface TraceMetricsUrlPatch {
  /** pod adı · 'closed' = `mpod=-` · null = sil (varsayılan). */
  pod?: string | 'closed' | null;
  win?: TraceMetricsWindow;
  filter?: TraceMetricsFilter;
  query?: string;
  grouping?: TraceMetricsGrouping;
  view?: TraceMetricsView;
  mode?: TraceMetricsMode;
}

/** v0.10.968 — yazıcı: ÜST KÜME aramadan (window.location.search) yama
 *  uygulanmış yeni parametreler. Yabancı parametreler (id, span, tab, xn,
 *  range…) aynen kalır; varsayılan değerler URL'e yazılmaz. */
export function applyTraceMetricsPatch(search: string, patch: TraceMetricsUrlPatch): URLSearchParams {
  const next = new URLSearchParams(search);
  const put = (k: string, v: string | null) => { if (v) next.set(k, v); else next.delete(k); };
  if (patch.pod !== undefined) put('mpod', patch.pod === 'closed' ? '-' : patch.pod || null);
  if (patch.win !== undefined) put('mwin', patch.win === TRACE_METRICS_DEFAULT_WINDOW ? null : String(patch.win));
  if (patch.filter !== undefined) put('mf', patch.filter === 'all' ? null : patch.filter);
  if (patch.query !== undefined) put('mq', patch.query.trim() ? patch.query : null);
  if (patch.grouping !== undefined) put('mgrp', patch.grouping === 'flat' ? 'flat' : null);
  if (patch.mode !== undefined) put('mview', patch.mode);
  if (patch.view !== undefined) return writeUrlParams(next, TRACE_METRICS_VIEW_SPEC, { mset: patch.view });
  return next;
}

/** v0.10.968 — sekmeden çıkarken (Trace.tsx) Metrics'in bütün parametreleri silinir. */
export function clearTraceMetricsParams(sp: URLSearchParams): void {
  for (const k of TRACE_METRICS_URL_PARAMS) sp.delete(k);
}
