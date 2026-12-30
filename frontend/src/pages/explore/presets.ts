// pages/explore — shared constants + types for the Explore workspace.
//
// Phase-1 mechanical extraction (explore-v2): these lived inline in
// Explore.tsx; pulled into a leaf module so the extracted result
// components (TracesResult / RepeatsResult) and QuestionCards can
// import them without a circular dependency back to Explore.tsx.
// Verbatim moves — no behaviour change.

import type { DataTableColumn } from '@/lib/dataTable';
import type { FilterExpr, SpanAgg, RepeatedSpanRow } from '@/lib/types';
import { uiT } from '@/lib/i18n';

export type ResultMode = 'metric' | 'traces' | 'repeats';
export type Source = 'spans' | 'metrics' | 'logs';
export type Viz = 'line' | 'bar' | 'topN' | 'kpi' | 'heatmap' | 'red';

// BubbleUpMode — chooses the (baseline, selection) predicate
// pair for the BubbleUp investigator.
//   off     — panel hidden, no fetch
//   errors  — selection = status_code='error'
//   slow1s  — selection = duration_ms > 1000
//   slow5s  — selection = duration_ms > 5000
//   custom  — selection = the last filter chip the user added;
//             everything before it is the baseline. Legacy
//             behaviour for power users who already know the
//             "stage 2 chips" trick.
export type BubbleUpMode = 'off' | 'errors' | 'slow1s' | 'slow5s' | 'custom';

export const AGG_OPTIONS: { v: SpanAgg; label: string; unit?: string }[] = [
  { v: 'count',      get label() { return uiT('ui.m.count'); },           unit: '' },
  { v: 'rate',       get label() { return uiT('ui.m.ratePerSec'); },  unit: '/s' },
  { v: 'per_min',    get label() { return uiT('ui.m.ratePerMin'); },  unit: '/min' },
  { v: 'errors',     label: 'Error count',     unit: '' },
  { v: 'error_rate', label: 'Error rate (%)',  unit: '%' },
  { v: 'apdex',      label: 'Apdex',           unit: '' },
  { v: 'avg',        get label() { return uiT('ui.m.avg3'); },             unit: 'ms' },
  { v: 'p50',        get label() { return uiT('ui.m.p50Median'); },    unit: 'ms' },
  { v: 'p90',        label: 'P90',             unit: 'ms' },
  { v: 'p95',        label: 'P95',             unit: 'ms' },
  { v: 'p99',        label: 'P99',             unit: 'ms' },
  { v: 'p999',       label: 'P99.9',           unit: 'ms' },
  // v0.8.411 — Tempo/Grafana-style duration band: p50/p90/p95/p99 in
  // ONE resolver call, exemplars riding the p99 line.
  { v: 'band',       get label() { return uiT('ui.m.percentileBandP50P99'); }, unit: 'ms' },
  { v: 'min',        get label() { return uiT('ui.m.min'); },             unit: 'ms' },
  { v: 'max',        get label() { return uiT('ui.m.max3'); },             unit: 'ms' },
  { v: 'sum',        get label() { return uiT('ui.m.sum'); },             unit: 'ms' },
];

// v0.9.567 — `peer` ve `messaging.destination` BİRLEŞİK anahtarlar:
// backend bunları coalesce ediyor (spanmetric.go groupKeyExpr), yani
// tek bir attribute'a bağlı kalmıyorlar.
//
// `peer.service` listede KALDI ama artık ikinci sırada: tek başına
// çoğu kurulumda boş, çünkü ingest'te türetilmiyor — OTel javaagent
// onu varsayılan basmaz. `peer` onun yerine server.address ve
// net.peer.name'e de düşer.
//
// `messaging.destination` semconv'de ad değiştirdi (.name eklendi) ve
// iki yazım da sahada yaşıyor; birleşik anahtar ikisini birden görür.
// Tek yazıma bağlanmak filonun yarısını görünmez yapıyordu (canlı
// ClickHouse'ta doğrulanmış: .name sıfır satır, eski ad 1280).
export const SUGGESTED_GROUPBY = [
  'service.name', 'cluster', 'name', 'op_group', 'kind', 'status_code',
  'http.method', 'http.route', 'http.status_code',
  'db.system', 'rpc.method',
  'peer', 'peer.service', 'messaging.destination',
  'resource.host.name', 'resource.deployment.environment',
];

// READY_VIEWS — "Görünümler ▾" menüsündeki hazır sorular (mockup:
// docs/frontend/mockups/explore-trace.html). Biri seçilince sorgu satırının
// tamamı dolar ve Boyutlar tablosu açılır; servis seçiliyse kalır. Ad ve
// açıklama katalogda: exploreP.ready.<key> / .<key>Tip. Eski METRIC_PRESETS
// listesinin yerine geçti (hiçbir ekranda kullanılmıyordu).
export interface ReadyView {
  key: string;
  agg: SpanAgg;
  splitBy: string[];
  filters: FilterExpr[];
}
const ENTRY: FilterExpr = { k: 'kind', op: 'IN', v: ['server', 'consumer'] };
export const READY_VIEWS: readonly ReadyView[] = [
  { key: 'busy',   agg: 'count',      splitBy: ['name', 'service.name'], filters: [ENTRY] },
  { key: 'slow',   agg: 'p95',        splitBy: ['name', 'service.name'], filters: [ENTRY] },
  { key: 'errors', agg: 'error_rate', splitBy: ['service.name'],         filters: [ENTRY] },
  { key: 'db',     agg: 'sum',        splitBy: ['db.statement', 'db.system'], filters: [{ k: 'db.statement', op: 'EXISTS', v: [] }] },
  // exception.resolved: tür span olayındadır, sunucu Exceptions sayfasının hazır kolonundan okur.
  { key: 'exceptions', agg: 'count',  splitBy: ['exception.resolved', 'service.name'], filters: [{ k: 'exception.resolved', op: 'EXISTS', v: [] }] },
];

// REPEAT_PRESETS — one-click pick of (groupBy, minRepeats) that
// turn the Repeats mode into a question. "SQL N+1" groups by
// db.statement at ≥5 (typical ORM offender). "Chatty RPC"
// groups by name+peer.service at ≥3 (matches the user's
// example: 3 gRPC calls to the same operation in one trace
// surface as a row). "Endpoint fan-out" groups by http.route
// at ≥5 (a service hammering its own endpoint).
export type RepeatPreset = {
  key: string;
  label: string;
  hint: string;
  groupBy: string[];
  minRepeats: number;
  // Optional filter pins added to the chip list when the preset
  // fires. "Chatty RPC" sets kind=client so we count caller-side
  // outbound spans only — otherwise each duplication double-
  // counts (3 caller client spans + 3 callee server spans → two
  // rows for the same root issue). Filters are AND-merged with
  // whatever the operator already has.
  filters?: FilterExpr[];
};
export const REPEAT_PRESETS: RepeatPreset[] = [
  { key: 'rpc',     label: 'Chatty RPC',
    get hint() { return uiT('ui.m.x3ClientSideCallsWithThe'); },
    groupBy: ['name', 'peer.service'], minRepeats: 3,
    filters: [{ k: 'kind', op: '=', v: ['client'] }] },
  { key: 'sql',     label: 'SQL N+1',
    get hint() { return uiT('ui.m.x5SpansWithTheSameDb'); },
    groupBy: ['db.statement'], minRepeats: 5 },
  { key: 'route',   label: 'Endpoint fan-out',
    get hint() { return uiT('ui.m.x5SpansOnTheSameHttp'); },
    groupBy: ['http.route'], minRepeats: 5 },
  { key: 'op',      get label() { return uiT('ui.m.sameOperation'); },
    get hint() { return uiT('ui.m.x3SpansWithTheSameName'); },
    groupBy: ['name'], minRepeats: 3 },
];

// Top-N split-by — when split is set, cap the chart to the busiest N
// series by total count. Anything past N is silently dropped client-
// side. Prevents the chart from drowning under 200 services on a
// "split by service.name" with a fresh deploy. Default 10.
export const TOPN_OPTIONS = [5, 10, 20, 50];

// v0.5.259 — sub-10s steps. See Metrics.tsx for the rationale.
export const STEP_OPTIONS = [
  { v: 0,    get label() { return uiT('ui.m.auto'); } },
  { v: 1,    label: '1 s' },
  { v: 5,    label: '5 s' },
  { v: 10,   label: '10 s' },
  { v: 30,   label: '30 s' },
  { v: 60,   label: '1 min' },
  { v: 300,  label: '5 min' },
  { v: 1800, label: '30 min' },
];

// Per-series summary row — one line of the split-by metric
// breakdown table (Series / Last / Avg / Max / Buckets).
export type SummaryRow = { key: string[]; count: number; last: number; max: number; avg: number };

// SUMMARY_COLS — column defs for the per-series summary table,
// adopted onto the shared sortable+resizable primitive (v0.7.53).
// Default sort is Max desc so the heaviest series surfaces first,
// matching the chart's Top-N intent. The Series text column is
// ascending-natural; the four numeric columns right-align via
// numeric:true. Body-cell order below must match this order.
export const SUMMARY_COLS: DataTableColumn<SummaryRow>[] = [
  { id: 'series',  label: 'Series',  sortValue: r => r.key.join(' / '), naturalDir: 'asc', width: 280 },
  { id: 'last',    label: 'Last',    sortValue: r => r.last,  numeric: true, width: 130 },
  { id: 'avg',     label: 'Avg',     sortValue: r => r.avg,   numeric: true, width: 130 },
  { id: 'max',     label: 'Max',     sortValue: r => r.max,   numeric: true, width: 130 },
  { id: 'buckets', label: 'Buckets', sortValue: r => r.count, numeric: true, width: 110 },
];

// REPEATS_COLS — column defs for the N+1 / fan-out finder table.
// The backend already returns heaviest-first (by repeat count);
// the consumer preserves that as the initial client sort (count
// desc). The "Repeated shape" column label is dynamic (tracks the
// active split-by) so the column set is built per-render inside the
// component via this helper.
export function repeatCols(groupBy: string[]): DataTableColumn<RepeatedSpanRow>[] {
  return [
    { id: 'trace',   label: 'Trace',   sortValue: r => r.traceId, naturalDir: 'asc', width: 130, keepWidth: true },
    { id: 'service', label: 'Service · root', sortValue: r => `${r.service}${r.rootName ? ' · ' + r.rootName : ''}`, naturalDir: 'asc', width: 240 },
    { id: 'shape',   label: `Repeated shape (${groupBy.length ? groupBy.join(' + ') : 'db.statement'})`, sortValue: r => (r.groupValues ?? []).join(' · '), naturalDir: 'asc', width: 360 },
    { id: 'count',   label: 'Repeats',    sortValue: r => r.count,           numeric: true, width: 100 },
    { id: 'total',   label: 'Total time', sortValue: r => r.totalDurationMs, numeric: true, width: 120 },
    { id: 'started', label: 'Started',    sortValue: r => r.startedAt,                      width: 180, keepWidth: true },
  ];
}

// needsField — latency-style aggs measure a field (duration_ms),
// count-style aggs don't. Drives the "of <field>" picker visibility.
export function needsField(agg: SpanAgg): boolean {
  return !['count', 'rate', 'errors', 'error_rate'].includes(agg);
}

/** Explore'un sabit değer tohumları (istemcide süzülür). */
export const EXPLORE_STATIC_SEEDS: Readonly<Record<string, readonly string[]>> = {
  'kind': ['internal', 'server', 'client', 'producer', 'consumer'],
  'status_code': ['ok', 'error', 'unset'],
  'http.method': ['GET', 'POST', 'PUT', 'DELETE', 'PATCH'],
  'db.system': ['postgresql', 'mysql', 'redis', 'mongodb', 'elasticsearch'],
};
