import { Fragment, useEffect, useMemo, useState } from 'react';
import { TabStrip } from '@/components/ui/TabStrip'; // v0.10.456 (D5)
import { rowActivation } from '@/lib/a11y';
import { Link } from 'react-router';
import { CopyButton } from './CopyButton';
import {
  useDataTable, DataTableColgroup, DataTableHead, DataTableState, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { highlightSegments } from '@/lib/logFilters';
import { podOfLog, podEntryOfLog } from '@/lib/logPod';
import { clusterEntryOfLog } from '@/lib/logCluster'; // v0.10.501 (B4)
import { tsCompact, tsCompactMs, tsLong, tsLongMs, sevName, sevClass, isoStampLocal } from '@/lib/utils';
import type { DataTableColumn } from '@/lib/dataTable';
import { logMessageText } from '@/lib/logMessageText';
import type { LogRow, LogsLines, LogsDensity, LogsSortKey } from '@/lib/types';
import type { ColumnModel } from '@/lib/columnModel';
import { isSortableLogColumn, logsSortBadge, logsSortAriaLabel } from '@/lib/logsSort';
import { traceHref } from '@/lib/traceHref';
import { canonicalLogColumns, logColumnIdOf } from '@/lib/logColumnAlias';
import { logLineSubjectOf } from '@/lib/logLineSubject'; // v0.10.1291 — ✨ log satırı
import { AIExplainButton } from './ai/AIExplainButton';
import { ExceptionBadge, StackBlock } from '@/components/coremetry/logs/StackBlock'; // v0.10.1882
import { LogFieldSearch } from '@/components/coremetry/logs/LogFieldSearch';
import { coreFieldEntries, coreFieldFilter, filterFieldEntries } from '@/lib/logDetail';
import { exceptionStackText } from '@/lib/logException';
import { IconSparkles } from './icons';
import { useT, useLang, t, tf, uiT } from '@/lib/i18n'; // v0.10.1338
import { getRaw, setRaw } from '@/lib/storage'; // v0.10.1502 — doc viewer sekme hafızası
import { Button, IconButton } from '@/components/ui';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';

// Column model (Discover revamp step 3): Time is fixed left, Message
// is fixed right (flexes), the Trace deep-link column trails when
// visible — and everything in between is a DYNAMIC field column
// driven by the `columns` prop. Well-known ids (level / service /
// cluster / pod) get bespoke renderers; any other id resolves
// through attributes → resourceAttributes, which is how the fields
// panel (step 2) adds arbitrary mapping fields as columns.
//
// RESIZE-ONLY (v0.7.54): /logs and the trace Logs tab are SERVER-paged
// (100/page, time-desc order off ClickHouse), so client-side sort would
// only reorder the visible page — misleading. Every column intentionally
// omits `sortValue`, which makes DataTableHead render a plain,
// non-clickable label that still carries the resize grip, and makes
// dt.sortedRows === the input rows in server order.
const TRACE_COL: DataTableColumn<LogRow> = { id: 'trace', label: 'Trace', width: 120, keepWidth: true, priority: 1, hiddenAffordPx: 20 };
// v0.9.489 (operatör: "level kalkabilir; TIME cluster Message service ve
// pod şeklinde olabilir, trace de sonda") — 'message' artık SIRALANABİLİR
// bir işaretçi: columns listesinde nereye konursa Message oraya gelir.
// Level varsayılandan çıktı (renderer yaşıyor — fields panelinden geri
// eklenebilir). Listede 'message' yoksa eski anatomi korunur (dinamiklerin
// arkasına eklenir) — kayıtlı kullanıcı tercihleri / eski ?cols= linkleri
// aynen çalışır.
export const DEFAULT_LOG_COLUMNS = ['cluster', 'message', 'service', 'pod'];
// Ids reserved by the fixed frame — a dynamic column may not shadow them.
const FRAME_COL_IDS = new Set(['time', 'trace']);
// Message konumlanabilir ama KALDIRILAMAZ (header ×'i almaz).
const NON_REMOVABLE_COL_IDS = new Set(['time', 'message', 'trace']);

// normalizeLogColumns — sıralı orta-kolon listesi (v0.9.489). Frame id'leri
// (time/trace) düşer; 'message' listede yoksa SONA eklenir — eski kayıtlı
// tercihler / eski ?cols= linkleri eski anatomiyle (dinamikler + Message)
// çalışmaya devam eder. Pure — vitest pini logTableColumns.test.ts.
export function normalizeLogColumns(columns?: string[]): string[] {
  const ids = canonicalLogColumns(columns ?? DEFAULT_LOG_COLUMNS).filter(id => !FRAME_COL_IDS.has(id));
  return ids.includes('message') ? ids : [...ids, 'message'];
}
const COL_LABELS: Record<string, string> = {
  level: 'Level', service: 'Service', cluster: 'Cluster', pod: 'Pod',
};
// v0.10.1502 (/logs Columns ▾ seçicisi, pages/logs/LogsColumnPicker.tsx) —
// başlıkla AYNI ad/kaldırılabilirlik kuralı tek yerden.
export const BUILTIN_LOG_COLUMNS: readonly string[] = ['level', 'service', 'cluster', 'pod'];
export function logColumnLabel(id: string): string {
  return id === 'message' ? 'Message' : (COL_LABELS[id] ?? id);
}
export function isRemovableLogColumn(id: string): boolean {
  return !NON_REMOVABLE_COL_IDS.has(id);
}
const COL_WIDTHS: Record<string, number> = {
  level: 80, service: 140, cluster: 120, pod: 140,
};
const COL_MIN: Record<string, number> = { level: 80, service: 120, cluster: 120, pod: 130 };
/** Dar kapta önce pod ve cluster, sonra servis gizlenir ("+N sütun"); zaman, mesaj ve
 *  Trace kalır. Kullanıcının eklediği alan ve onunla birlikte servis hiç gizlenmez:
 *  sığmazsa tablo kabında kayar. */
export function logColumnPriority(id: string, colIds: readonly string[]): number {
  if (id === 'cluster' || id === 'pod') return 3;
  if (id !== 'service') return 1;
  return colIds.some(c => !DEFAULT_LOG_COLUMNS.includes(c)) ? 1 : 2;
}

// v0.10.1502 — doc viewer sekme hafızası (localStorage, try/catch'li
// lib/storage). Bilinmeyen/boş değer → 'table' (bugünkü varsayılan).
export const DOC_TAB_KEY = 'logs.docTab';
export function readDocTab(): 'table' | 'json' {
  return getRaw(DOC_TAB_KEY) === 'json' ? 'json' : 'table';
}
function writeDocTab(t: 'table' | 'json') { setRaw(DOC_TAB_KEY, t); }

// Middle-truncate so long pod names like `payment-api-7d6f9b54c5-xkv2m`
// stay scannable in a column (keeps the deployment prefix + the
// random suffix, drops the middle hash).
// KvRow renders one (key, value) row in the expanded log's
// attribute table with Kibana-style "click to filter" affordances
// — small ⊕ + ⊖ icons that show on hover. ⊕ adds `key:value`
// to the parent's filter, ⊖ adds `NOT key:value`. The callbacks
// are optional so surfaces without a filter state (trace detail
// Logs tab) silently omit the buttons.
// v0.10.945 (tablo standardı T1) — `.kv-table` satırı yerine KeyValue
// satırı: ⊕/⊖/▤ eylem yuvasında (hover + klavye odağıyla belirir).
function KvRow({ k, v, colId = k, onAdd, onExclude, onExists, onToggleCol, isCol }: {
  k: string; v: string;
  /** Sütun eyleminin sütun kimliği; null = bu alandan sütun olmaz. */
  colId?: string | null;
  onAdd?: (key: string, value: string) => void;
  onExclude?: (key: string, value: string) => void;
  // 2026-12-31 — "alan var": değerden bağımsız varlık süzgeci (`_exists_:alan`).
  onExists?: (key: string) => void;
  // v0.9.1215 (Kibana paritesi, dilim 6) — doc-viewer'dan alanı tablo
  // sütunu yap/kaldır. Kibana Discover'ın "Toggle column in table"
  // eylemi; toggleColumn makinesi sayfada zaten vardı, kayıp halka
  // keşfin başladığı yerdeki (genişletilmiş satır) düğmeydi.
  onToggleCol?: (key: string) => void;
  isCol?: boolean;
}) {
  // The buttons only render at all when a callback was provided.
  // The KeyValue action slot (hover / focus-within reveal) keeps
  // the list tidy when the operator is just reading.
  const lang = useLang();
  const canFilter = !!(onAdd || onExclude || onExists || (onToggleCol && colId));
  // Değerler öznitelikler olduğu gibi (tam doğruluk) — eski `.kv-table`
  // değer hücresi gibi monospace. v0.10.1794 — ISO/UTC damga yerel saatte
  // gösterilir, ham dize title'da ve süzgeç eylemlerinde kalır.
  const local = isoStampLocal(v);
  return (
    <KeyValueRow k={k} v={local ?? v} title={local ? v : undefined} mono actions={canFilter ? (
      <>
        {onAdd && (
          <IconButton variant="bare" size="xs" className="ib-add"
            onClick={(e) => { e.stopPropagation(); onAdd(k, v); }}
            tooltip={uiT('ui.m.filterFor', { a: k, b: v })}
            aria-label={uiT('ui.m.filterFor', { a: k, b: v })}
            icon="⊕" />
        )}
        {onExclude && (
          <IconButton variant="bare" size="xs" className="ib-not"
            onClick={(e) => { e.stopPropagation(); onExclude(k, v); }}
            tooltip={uiT('ui.m.filterOut', { a: k, b: v })}
            aria-label={uiT('ui.m.filterOut', { a: k, b: v })}
            icon="⊖" />
        )}
        {onExists && (
          <IconButton variant="bare" size="xs" className="ib-add"
            onClick={(e) => { e.stopPropagation(); onExists(k); }}
            tooltip={tf('logs.x.existsTitle', lang, { field: k })}
            aria-label={tf('logs.x.existsTitle', lang, { field: k })}
            icon="∃" />
        )}
        {onToggleCol && colId && (
          <IconButton variant="bare" size="xs" className="ib-add"
            onClick={(e) => { e.stopPropagation(); onToggleCol(colId); }}
            tooltip={isCol ? uiT('ui.m.removeColumn', { a: k }) : uiT('ui.m.addAsColumn', { a: k })}
            aria-label={isCol ? uiT('ui.m.removeColumn', { a: k }) : uiT('ui.m.addAsColumn', { a: k })}
            icon={isCol ? '▣' : '▤'} />
        )}
      </>
    ) : undefined} />
  );
}

// Satırın çekirdek alanı → tablonun yerleşik sütunu. trace / span için sütun yok
// (Trace sütunu sabit çerçevede).
const CORE_COLUMN: Record<string, string> = { 'service.name': 'service', level: 'level' };

// prettyMaybe — v0.5.323. If the body looks like JSON (first
// non-whitespace char is { or [) try JSON.parse + re-stringify
// with 2-space indent. Returns the original body on any
// parse error so non-JSON content (Java stack traces, plain
// text, broken JSON fragments) stays exactly as it was. Cap at
// 200 KB so a pathological log payload doesn't pin the main
// thread on JSON.parse.
function prettyMaybe(body: string): string {
  if (!body || body.length > 200_000) return body;
  const trimmed = body.trimStart();
  if (trimmed.length === 0) return body;
  const first = trimmed.charCodeAt(0);
  // '{' = 123, '[' = 91
  if (first !== 123 && first !== 91) return body;
  try {
    const obj = JSON.parse(trimmed);
    if (obj === null || typeof obj !== 'object') return body;
    return JSON.stringify(obj, null, 2);
  } catch {
    return body;
  }
}

function truncMid(s: string, max: number): string {
  if (s.length <= max) return s;
  const half = Math.floor((max - 1) / 2);
  return s.slice(0, half) + '…' + s.slice(s.length - half);
}


// LogTable — the shared rendering for log lists used by:
//
//   • /logs (Logs.tsx) — full-feature table with the trace
//     column visible so an operator scanning logs can jump
//     to the originating trace in one click.
//   • /trace?id=… Logs tab (Trace.tsx) — same component with
//     hideTraceColumn=true, since every row in that view
//     belongs to the trace the operator is already on.
//
// Keeping these unified means severity colouring, expand-
// row anatomy (body + attributes + resource attrs),
// keyboard nav hookups, and any future log feature land
// consistently in both places — the operator's eye builds
// the same scan pattern across the app.
//
// `nav` is the optional useTableNav wiring from the parent.
// When omitted the rows lose keyboard selection but still
// click-to-expand. Trace detail Logs tab passes nothing;
// /logs passes its useTableNav handle.
//
// `extraExpanded` lets a parent render extra slots inside
// the expanded row (e.g. /logs uses it for the "View in
// trace" deep link). Trace detail tab leaves it default.
export function LogTable({
  logs,
  hideTraceColumn = false,
  columns,
  onRemoveColumn,
  highlightTerms,
  nav,
  expandedIds,
  onToggleExpand,
  extraExpanded,
  onFilterAdd,
  onFilterExclude,
  onToggleColumn,
  onTracePeek,
  onContextOpen,
  permalink,
  wrap = false,
  display,
  sort,
  onReorderColumns,
  state,
  exceptions = false,
  framed = false,
  renderTrace,
  groupHeader,
  busy = false,
  discover = false,
  onFieldExists,
}: {
  /** 2026-12-31 — Loglar sayfası (Discover düzeni): zaman milisaniyeli; açılan
   *  satırda tam zaman, çekirdek alanlar, alan süzme kutusu ve açık duran kaynak
   *  alanları. Yalnız /logs verir; tabloyu kullanan diğer yüzeyler değişmez. */
  discover?: boolean;
  /** Trace'in log sekmesi: milisaniyeli zaman, geniş servis sütunu, hatada kırmızı şerit ve rozet. */
  framed?: boolean;
  /** "Alan var" süzgeci (açılan satırın alan eylemi). */
  onFieldExists?: (key: string) => void;
  /** Yeni sorgunun yanıtı yolda; satırlar önceki sorgudan (soft-wait). */
  busy?: boolean;
  // v0.10.1884 (Log Search Faz 3 dilim 3.5) — grup başlığı: satırdan ÖNCE
  // tam genişlik başlık satırı (null = yok). Yalnız /logs "Trace'e göre grupla".
  groupHeader?: (l: LogRow, prev: LogRow | undefined) => React.ReactNode | null;
  // v0.10.1883 (Log Search Faz 3 dilim 3.4) — Trace hücresinin içeriği (yalnız
  // /logs verir: coremetry/logs/TraceChip + önizleme). Verilmezse bugünkü link +
  // kopyala + 👁 — servis sekmesi / pod / trace panelleri değişmez.
  renderTrace?: (l: LogRow) => React.ReactNode;
  // v0.10.1882 (Log Search Faz 3 dilim 3.3) — mesaj hücresinde exception rozeti
  // + satır içi katlı stack (yalnız /logs verir; servis sekmesi / pod / trace
  // panelleri / anomali çekmecesi değişmez).
  exceptions?: boolean;
  logs: LogRow[];
  hideTraceColumn?: boolean;
  // v0.10.417 (log arama denetimi B5) — mesaj hücresi sarılsın mı; varsayılan
  // KAPALI (tek satır + …), yalnız /logs araç çubuğu açar.
  wrap?: boolean;
  // v0.10.1830 (Log Search Faz 1 dilim 1.7) — görünüm seçenekleri (yalnız
  // /logs geçirir; servis sekmesi / pod / trace panelleri vermez → bugünkü
  // görünüm bayt bayt). rowLines: mesaj hücresi 1 (tek satır + …), 2/3
  // (satır kırpma), 'auto' (tam sarma = eski `wrap`). headerLines: başlık
  // etiketi aynı ölçek. density: tabloya yerel — compact = data-density
  // "compact", normal = genel yoğunluk ayarı, expanded = geniş dolgu.
  // Verilirse `wrap` yok sayılır.
  display?: { rowLines?: LogsLines; headerLines?: LogsLines; density?: LogsDensity };
  // v0.10.1833 (Log Search Faz 1 dilim 1.10) — SUNUCU sıralaması (yalnız
  // /logs geçirir). Başlık etiketi düğme olur (tık birincil, Shift+tık ek
  // anahtar; rozet ↓1 ↑2). Verilmezse başlıklar bugünkü düz etiket — servis
  // sekmesi / pod / trace panelleri / anomali çekmecesi değişmez.
  sort?: { keys: LogsSortKey[]; timeAsc: boolean; onClick: (id: string, shift: boolean) => void };
  // v0.10.1833 — orta kolonların sürükle-bırak sırası (yalnız /logs). Klavye
  // karşılığı Columns ▾ içindeki ↑ ↓. Time / Trace sabit (taşınırsa yok sayılır).
  onReorderColumns?: (ids: string[]) => void;
  // Dynamic middle columns (Discover revamp step 3). Omitted →
  // DEFAULT_LOG_COLUMNS, which preserves the classic anatomy. Ids
  // are well-known (level/service/cluster/pod) or raw attribute /
  // resource-attribute keys.
  columns?: string[];
  // When set, every dynamic column header gets a hover-× that
  // calls back with the column id. Omitted on surfaces without
  // column management (trace detail Logs tab).
  onRemoveColumn?: (id: string) => void;
  // Free-text search terms to <mark> in the message cell
  // (Discover revamp 6/7). The parent extracts bare terms +
  // quoted phrases from its query (field clauses excluded) via
  // extractHighlightTerms. Empty/omitted → plain rendering.
  highlightTerms?: string[];
  nav?: {
    selected: number;
    setSelected: (n: number) => void;
    // v0.9.928 — ebeveynin useTableNav kimliği. Satıra `data-table-id`
    // olarak basılıyor: v0.9.926'nın kapsamlı oto-kaydırma sorgusu bu
    // damga olmadan /logs'ta hiçbir satır bulamıyordu, ve j/k arbitrajı
    // "operatör log tablosuyla etkileşti" sinyalini alamıyordu.
    pageId?: string;
  };
  // Controlled mode: parent owns the expanded set + receives
  // a toggle callback. Used by /logs so the j/k useTableNav
  // hook's Enter handler can drive row expansion. Trace
  // detail Logs tab leaves these undefined and the local
  // state takes over.
  expandedIds?: Set<number>;
  onToggleExpand?: (id: number) => void;
  extraExpanded?: (l: LogRow) => React.ReactNode;
  // Kibana-style "click any field value to filter" (v0.5.229).
  // When set, the expanded row's kv-table renders per-field
  // ⊕ / ⊖ buttons that fold the key:value into the parent's
  // filter state. Omitted on surfaces where the parent has no
  // filter to mutate (e.g. trace detail Logs tab).
  onFilterAdd?: (key: string, value: string) => void;
  onFilterExclude?: (key: string, value: string) => void;
  // v0.9.1215 (Kibana paritesi) — doc-viewer kv satırından alanı tablo
  // sütunu yap/kaldır (Discover "Toggle column in table"). Omitted on
  // surfaces without column state (trace detail Logs tab).
  onToggleColumn?: (key: string) => void;
  // v0.5.398 — trace-id peek drill-in. When set, the trace_id
  // cell renders a small "👁" button alongside the existing
  // "open full trace" link; clicking opens the parent's
  // TracePeekDrawer (inline trace summary + sibling logs).
  // Optional so the trace detail Logs tab can omit it (peek-
  // into-same-trace would be a no-op there).
  onTracePeek?: (traceId: string) => void;
  // v0.5.402 — surrounding-context drill-in. When set, the
  // expanded row gets a "≡ ±50 context" button; clicking opens
  // the parent's LogContextModal with the 50 logs immediately
  // before + after the pivot. Datadog Context tab pattern.
  // Log Search v2 S2 — /logs ve servis Logs sekmesi de geçirir: düğme
  // "Çevre loglar", tık o kaydın çekmecesini çevre bölümü AÇIK açar.
  onContextOpen?: (pivot: LogRow) => void;
  // v0.9.1248 — kalıcı doküman linki üreticisi; yalnız /logs geçirir.
  permalink?: (l: LogRow) => string;
  // v0.10.954 — tablo standardı T12 (VirtualTable `state` emsali): `logs`
  // boşken tablonun İÇİNDE çizilecek durum. Bugünkü çağıranlar boş listeyi
  // kendileri kapıda tutuyor; verilmezse genel boş satırı basılır.
  state?: Omit<DataTableStateProps<LogRow>, 'dt' | 'leading' | 'trailing'>;
}) {
  const [localExpanded, setLocalExpanded] = useState<Set<number>>(new Set());
  const expanded = expandedIds ?? localExpanded;
  const toggle = (id: number) => {
    if (onToggleExpand) {
      onToggleExpand(id);
      return;
    }
    setLocalExpanded(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  };
  // Dynamic middle columns: prop wins, defaults preserve the classic
  // anatomy. Frame ids (time/trace) can't be shadowed; 'message' bir
  // KONUM işaretçisidir (v0.9.489) — listede yoksa sona eklenir, yani
  // eski kullanıcı tercihleri / ?cols= linkleri eski anatomiyle çalışır.
  const colIds = useMemo(() => normalizeLogColumns(columns), [columns]);
  // Stable string key so the memo below doesn't rebuild on every
  // render from a fresh array identity.
  const colKey = colIds.join('\x1f');
  // Resize-only DataTable wiring. No column defines `sortValue`, so
  // dt.sortedRows is `logs` unchanged (server time-desc order preserved)
  // and the headers render as plain resizable labels. Persisted widths
  // live under the 'logs' storageKey, keyed by column id, so a column
  // keeps its width across add/remove. The Trace column joins the set
  // only when its deep-link column is shown.
  const dtColumns = useMemo<DataTableColumn<LogRow>[]>(() => [
    { id: 'time', label: 'Time', width: discover || framed ? 168 : 150, keepWidth: true, priority: 1 },
    ...colIds.map(id => id === 'message'
      ? { id: 'message', label: 'Message', width: 480, minWidth: 290, flex: true, priority: 1 }
      : { id, label: COL_LABELS[id] ?? id, width: framed && id === 'service' ? 225 : COL_WIDTHS[id] ?? 140, minWidth: COL_MIN[id] ?? 110, priority: logColumnPriority(id, colIds) }),
    ...(hideTraceColumn ? [] : [TRACE_COL]),
    // eslint-disable-next-line react-hooks/exhaustive-deps
  ], [colKey, hideTraceColumn, discover, framed]);
  // v0.10.1833 — sürükle-bırak: primitifin opt-in sırası (v0.10.1516). Model
  // tutulmaz (sıra zaten `columns` prop'unda); değişiklik orta kolonlara
  // indirgenip yalnız gerçekten değiştiyse iletilir.
  const columnModel = useMemo(() => (onReorderColumns ? {
    value: null,
    onChange: (m: ColumnModel) => {
      const next = m.order.filter(id => id !== 'time' && id !== 'trace');
      if (next.join('\x1f') !== colKey) onReorderColumns(next);
    },
  } : undefined), [onReorderColumns, colKey]);
  const lang = useLang();
  const dt = useDataTable<LogRow>({ storageKey: 'logs', columns: dtColumns, rows: logs, reorderable: !!onReorderColumns, columnModel });
  // colSpan for the expanded row: Time + (dynamics incl. Message) (+ Trace).
  const cols = 1 + colIds.length + (hideTraceColumn ? 0 : 1);
  // v0.10.1830 — görünüm: `display` verildiyse satır yüksekliği ondan, yoksa
  // eski `wrap` anahtarı (tek satır | sarılı).
  const rowLines: LogsLines = display?.rowLines ?? (wrap ? 'auto' : 1);
  const headerLines: LogsLines = display?.headerLines ?? 1;
  const tableCls = [dt.tableProps.className, 'logtbl-dense',
    display ? `lt-rh-${rowLines}` : '', headerLines !== 1 ? `lt-hh-${headerLines}` : ''].filter(Boolean).join(' ');
  const plainLabel = (c: { label: string }) => (headerLines !== 1 ? <span className="lt-th-label">{c.label}</span> : c.label);
  // v0.10.1833 — sıralanabilir başlık: etiket Button (ghost xs) + rozet.
  // DataTableHead düğmede başlayan basışta sürüklemeyi başlatmaz (v0.10.1516):
  // sürükleme başlığın etiket dışı alanından (dolgu + boşluk) başlar.
  // Klavye: Tab ile odak, Enter/Boşluk sıralar (Shift+Enter ek anahtar değil —
  // klavyede ek anahtar Shift+tık ile aynı: Shift basılıyken Enter).
  const label = (c: { id: string; label: string }) => {
    if (!sort || !isSortableLogColumn(c.id)) return plainLabel(c);
    const timeDefault = c.id === 'time' && sort.keys.length === 0;
    const badge = timeDefault ? (sort.timeAsc ? '↑' : '↓') : logsSortBadge(sort.keys, c.id);
    const aria = timeDefault
      ? tf('logs.x.sortAria', lang, { label: c.label, dir: t(sort.timeAsc ? 'logs.x.sortOld' : 'logs.x.sortNew', lang) })
      : logsSortAriaLabel(sort.keys, c.id, c.label, lang);
    return (
      <Button variant="ghost" size="xs" className="lt-sort" aria-label={aria} title={aria} data-col={c.id}
        data-sorted={badge ? 'true' : undefined}
        onClick={e => { e.stopPropagation(); sort.onClick(c.id, e.shiftKey); }}>
        {plainLabel(c)}
        {badge && <span className="lt-sort-badge" aria-hidden="true">{badge}</span>}
      </Button>
    );
  };
  return (
    <div className={display?.density === 'expanded' ? 'table-wrap soft-wait lt-den-expanded' : 'table-wrap soft-wait'} aria-busy={busy}
      data-density={display?.density === 'compact' ? 'compact' : undefined}>
      <table className={tableCls}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} renderLabel={onRemoveColumn || headerLines !== 1 || sort ? (c) => (
          !onRemoveColumn || NON_REMOVABLE_COL_IDS.has(c.id)
            ? label(c)
            : <>
                {label(c)}
                {/* v0.10.924 — buton bütünlüğü Faz 2: IconButton bare
                    (Explore TracesResult'taki kolon-× ile aynı). `th-remove`
                    yalnız başlık-hover'da belirme (opacity) + boşluk için. */}
                <IconButton variant="bare" size="xs" className="th-remove"
                  onClick={e => { e.stopPropagation(); onRemoveColumn(c.id); }}
                  tooltip={uiT('ui.m.removeTheColumn', { a: c.label })}
                  aria-label={uiT('ui.m.removeTheColumn', { a: c.label })}
                  icon="×" />
              </>
        ) : undefined} />
        <tbody>
          {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...(state ?? { kind: 'empty' })} /> : dt.sortedRows.map((l, idx) => {
            const isExpanded = expanded.has(l.id);
            const isSelected = nav?.selected === idx;
            const head = groupHeader?.(l, idx > 0 ? dt.sortedRows[idx - 1] : undefined);
            return (
              <Fragment key={l.id}>
              {head && (
                <tr className="lt-group" data-testid="log-group-head">
                  <td colSpan={cols}>{head}</td>
                </tr>
              )}
              <LogRow
                key={l.id}
                l={l}
                idx={idx}
                tableId={nav?.pageId}
                cols={cols}
                colIds={colIds}
                highlightTerms={highlightTerms}
                hideTraceColumn={hideTraceColumn}
                selected={isSelected}
                expanded={isExpanded}
                onClick={() => {
                  nav?.setSelected(idx);
                  toggle(l.id);
                }}
                extraExpanded={extraExpanded}
                onFilterAdd={onFilterAdd}
                onFilterExclude={onFilterExclude}
                onToggleColumn={onToggleColumn}
                onTracePeek={onTracePeek}
                onContextOpen={onContextOpen}
                permalink={permalink}
                rowLines={rowLines}
                exceptions={exceptions}
                framed={framed}
                renderTrace={renderTrace}
                discover={discover}
                onFieldExists={onFieldExists}
              />
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// MessageBody — v0.10.1830: satır kırpma (2/3) için iç kap; -webkit-line-clamp
// tablo hücresinin kendisinde çalışmaz (display: table-cell). Kırpma yokken
// sarmalayıcı yok — DOM bugünküyle aynı.
function MessageBody({ clamp, children }: { clamp: boolean; children: React.ReactNode }) {
  return clamp ? <span className="lt-clamp-body">{children}</span> : <>{children}</>;
}

// LogLineExplain — v0.10.1291: açılan satırın ✨'i; özne kurulamıyorsa
// (servis/zaman yok) çizilmez. Ayrı bileşen: router kancaları yalnız açılan
// satırda koşar. v0.10.1407 — çekmecenin açıklama kipi silindi: tık sohbete
// bir tur gönderir, sohbet içindeki tablolarda da görünür.
function LogLineExplain({ l }: { l: LogRow }) {
  const tr = useT(); // v0.10.1338 — "Ask CoSRE" etiketi
  const subject = useMemo(() => logLineSubjectOf(l), [l]);
  if (!subject) return null;
  return (
    <AIExplainButton subject={subject} size="sm" title={tr('ai.askCosreLogHint')}
      label={<><IconSparkles /> <span>{tr('ai.askCosre')}</span></>} />
  );
}

// ContextOpenButton — Log Search v2 S2: açılan satırın "Çevre loglar"ı. Ayrı
// bileşen: dil kancası yalnız açılan satırda koşar (LogLineExplain emsali).
// İstek düğmede DEĞİL, ebeveynin açtığı çevre bölümünde ve yalnız bu tıkla.
function ContextOpenButton({ l, onOpen }: { l: LogRow; onOpen: (pivot: LogRow) => void }) {
  const tr = useT();
  return (
    <Button variant="accent" size="sm" data-testid="log-row-context"
      onClick={e => { e.stopPropagation(); onOpen(l); }}
      title={tr('logs.context.openTitle')}>
      {tr('logs.context.open')}
    </Button>
  );
}

function LogRow({
  l, idx, tableId, cols, colIds, highlightTerms, hideTraceColumn, selected, expanded, onClick, extraExpanded,
  onFilterAdd, onFilterExclude, onToggleColumn, onTracePeek, onContextOpen, permalink, rowLines, exceptions = false, framed, renderTrace,
  discover, onFieldExists,
}: {
  discover: boolean;
  framed: boolean;
  onFieldExists?: (key: string) => void;
  exceptions?: boolean;
  renderTrace?: (l: LogRow) => React.ReactNode;
  l: LogRow;
  idx: number;
  tableId?: string;
  cols: number;
  colIds: string[];
  highlightTerms?: string[];
  hideTraceColumn: boolean;
  selected: boolean;
  expanded: boolean;
  onClick: () => void;
  extraExpanded?: (l: LogRow) => React.ReactNode;
  onFilterAdd?: (key: string, value: string) => void;
  onFilterExclude?: (key: string, value: string) => void;
  onToggleColumn?: (key: string) => void;
  onTracePeek?: (traceId: string) => void;
  onContextOpen?: (pivot: LogRow) => void;
  permalink?: (l: LogRow) => string;
  // v0.10.1830 — 1 tek satır (+ title), 2/3 kırpma, 'auto' tam sarma.
  rowLines: LogsLines;
}) {
  const lang = useLang();
  const wrap = rowLines !== 1;
  const clamp = rowLines === 2 || rowLines === 3;
  // v0.10.1882 — satır içi katlı stack (yalnız `exceptions` açıkken).
  const [stackOpen, setStackOpen] = useState(false);
  const ex = exceptions ? l.exception : undefined;
  // Operatör, 2026-12-31: JSON gövdeden yalnız mesaj; ham gövde ipucunda ve açılan satırda.
  const shownBody = useMemo(() => logMessageText(l.body, highlightTerms), [l.body, highlightTerms]);
  const [needle, setNeedle] = useState('');
  // Alan listesi yalnız açık satırda kurulur; süzme yalnız Loglar sayfasında.
  const fieldRows = (es: [string, string][]) => (needle ? filterFieldEntries(es.map(([k, v]) => [k, String(v)]), needle) : es);
  const core = expanded && discover ? fieldRows(coreFieldEntries(l)) : [];
  const attrs = expanded ? fieldRows(Object.entries(l.attributes ?? {})) : [];
  const res = expanded ? fieldRows(Object.entries(l.resourceAttributes ?? {})) : [];
  // Doc viewer tab (Discover revamp 7/7). Per-row state — sticky
  // across collapse/re-expand of the same row, which matches how
  // Kibana keeps the doc viewer's last tab.
  // v0.10.1502 (/logs Discover dilim 4) — son seçilen sekme tarayıcıda
  // HATIRLANIR (Kibana doc viewer davranışı): her yeni açılış onunla başlar.
  // Okuma görünümü tercihi — URL'e girmez (wrap/narrow gibi).
  const [docTab, setDocTabState] = useState<'table' | 'json'>(readDocTab);
  const setDocTab = (t: 'table' | 'json') => { setDocTabState(t); writeDocTab(t); };
  // Satır bileşeni tablo çizilirken bağlanır, açılırken değil: açılışta saklı
  // sekme yeniden okunur ki başka satırda yapılan seçim burada da geçerli olsun.
  useEffect(() => { if (expanded) setDocTabState(readDocTab()); }, [expanded]);
  // k8s pod + cluster columns. v0.5.224 promoted the operator's
  // actual fields to the front of each chain (kubernetes.pod_name,
  // openshift.labels.cluster) — earlier order had k8s.pod.name
  // first which short-circuited at "" on pipelines that emit
  // BOTH an empty canonical OTel attr AND the real snake_case
  // one. firstNonEmpty also treats "" as missing so an
  // empty-but-present attr doesn't block the fallback.
  // v0.9.1249 — pod zinciri lib/logPod.ts'e taşındı: bağlam modalının
  // "yalnız bu pod" kapsamı AYNI çıkarımı kullanmak zorunda, yoksa
  // kolonda görünen pod filtrenin bulamadığı bir değer olabilir
  // (v0.8.265 sınıfı). Aynı zincir + attributes yedeği + ES'in
  // resource_attributes.* düz alanı.
  const ra = l.resourceAttributes ?? {};
  const pod = podOfLog(l);
  // v0.10.501 (B4) — cluster da pod gibi TAŞIYAN anahtarla (logCluster.ts):
  // hücrenin ⊕/⊖ pill'i o anahtarla yazılır, gösterilen değer süzgecin
  // bulacağı değerdir.
  const ce = clusterEntryOfLog(l);
  const cluster = ce?.value ?? '';
  // pivotCell — v0.10.501 (B4): pod hücresinin ⊕/⊖ kalıbı (v0.10.282)
  // servis / cluster / attribute hücrelerine de; geri çağrı yoksa
  // (trace Logs sekmesi) yalnız değer. Sınıf `.lt-pivot` hover'da açar.
  const canPivot = !!(onFilterAdd || onFilterExclude);
  const pivotCell = (key: string, value: string, shown: React.ReactNode) => (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, maxWidth: '100%', verticalAlign: 'bottom' }}>
      <span className="dt-trunc">{shown}</span>
      {canPivot && value && (
        <span className="kv-actions" style={{ display: 'inline-flex', gap: 2 }}>
          {onFilterAdd && (
            <IconButton variant="bare" size="xs" className="ib-add"
              onClick={(e) => { e.stopPropagation(); onFilterAdd(key, value); }}
              // v0.10.926 — Tooltip. Satır hover'ı artık filter değil zemin
              // tonu (filter `position: fixed`i yakalıyordu); hücrenin kendi
              // title'ı sızmaz (Tooltip boş title basar).
              tooltip={uiT('ui.m.filterFor', { a: key, b: value })}
              aria-label={uiT('ui.m.filterFor', { a: key, b: value })}
              icon="⊕" />
          )}
          {onFilterExclude && (
            <IconButton variant="bare" size="xs" className="ib-not"
              onClick={(e) => { e.stopPropagation(); onFilterExclude(key, value); }}
              tooltip={uiT('ui.m.filterOut', { a: key, b: value })}
              aria-label={uiT('ui.m.filterOut', { a: key, b: value })}
              icon="⊖" />
          )}
        </span>
      )}
    </span>
  );
  return (
    <>
      <tr {...rowActivation(onClick)}
          data-row-idx={idx}
          data-table-id={tableId}
          /* content-visibility lets the browser skip layout/paint of
             off-screen log rows — the table > 100 rows hard constraint
             (v0.7.79). v0.10.945 (T6) — tahmin tek sınıftan: `cv-row`. */
          className={`cv-row${selected ? ' row-selected' : ''}${l.severity >= 17 ? ' log-error' : l.severity >= 13 ? ' log-warn' : ''}${framed && (ex || l.severity >= 17) ? ' log-bad' : ''}`}>
        <td className="mono" title={discover || framed ? tsLongMs(l.timestamp) : tsLong(l.timestamp)}>{discover || framed ? tsCompactMs(l.timestamp) : tsCompact(l.timestamp)}</td>
        {colIds.map(id => {
          if (id === 'message') {
            return (
              // v0.10.945 — satır içi maxWidth sabit düzende etkisizdi (genişlik colgroup'ta).
              <td key={id} className={clamp ? 'lt-clamp' : wrap ? 'lt-wrap' : undefined} title={wrap && shownBody === l.body ? undefined : l.body}>
                <MessageBody clamp={clamp}>
                {ex && <span className="lt-ex-badge"><ExceptionBadge e={ex} asError={framed} /></span>}
                {/* v0.8.407 — span-event pseudo rows (exceptions / log-bridge
                    records riding the trace's spans) are visibly distinct from
                    backend log rows so the merged trace Logs tab stays honest. */}
                {l.origin === 'span-event' && (
                  <span className="badge b-gray" style={{ marginRight: 6, fontSize: 9 }}
                        title={uiT('ui.m.synthesizedFromAnOtelSpanEvent')}>
                    {uiT('ui.m.event')}
                  </span>
                )}
                {/* v0.10.602 — Oracle hata tablosu satırı (audit §4): kaynağı
                    logstore değil, kendi tablosu; rozet "bu bir log değil,
                    bir DB satırı" der. */}
                {l.origin === 'oracle' && (
                  <span className="badge b-info" style={{ marginRight: 6, fontSize: 9 }}
                        title={t('logs.x.oracleRow', lang)}>
                    oracle
                  </span>
                )}
                {highlightTerms && highlightTerms.length > 0
                  ? highlightSegments(shownBody, highlightTerms).map((s, i) =>
                      s.hl ? <mark key={i} className="log-mark">{s.text}</mark> : <span key={i}>{s.text}</span>)
                  : shownBody}
                </MessageBody>
                {ex && ex.frames > 0 && (
                  <span className="lt-ex-stack">
                    <Button variant="ghost" size="xs" aria-expanded={stackOpen}
                      onClick={e => { e.stopPropagation(); setStackOpen(o => !o); }}>
                      {stackOpen ? '▾ stack' : `▸ ${tf('logs.x.frames', lang, { frames: ex.frames, app: ex.appFrames })}`}
                    </Button>
                    {stackOpen && <StackBlock stack={exceptionStackText(l, ex)} appLines={ex.appLines} stopPropagation />}
                  </span>
                )}
              </td>
            );
          }
          if (id === 'level') {
            return (
              <td key={id}>
                <span className={sevClass(l.severity)}>
                  {l.severityText || sevName(l.severity)}
                </span>
              </td>
            );
          }
          if (id === 'service') {
            // v0.10.501 (B4) — pill anahtarı `service.name`: CH derleyicisi
            // service_name kolonuna, ES takma ad listesine çevirir.
            return (
              <td key={id} className={canPivot && l.serviceName ? 'lt-pivot' : undefined}>
                {pivotCell('service.name', l.serviceName || '', (
                  <span className="dt-trunc" title={l.serviceName || undefined} style={{
                    display: 'inline-block', maxWidth: '100%', verticalAlign: 'bottom',
                    fontSize: 12.5, padding: '1px 6px',
                    background: 'var(--bg3)', borderRadius: 3,
                  }}>
                    {l.serviceName || '—'}
                  </span>
                ))}
              </td>
            );
          }
          if (id === 'cluster') {
            return (
              <td key={id} className={'mono cell-muted' + (canPivot && ce ? ' lt-pivot' : '')}
                  title={cluster || uiT('ui.m.noOpenshiftLabelsClusterOpenshiftCluster')}>
                {ce ? pivotCell(ce.key, ce.value, cluster) : '—'}
              </td>
            );
          }
          if (id === 'pod') {
            // v0.10.282 — pod pivotu satır menüsünde: ⊕/⊖ pill'i pod'u
            // TAŞIYAN anahtarla yazılır (podEntryOfLog); geri çağrı yoksa
            // (trace Logs sekmesi) yalnız değer.
            const pe = pod ? podEntryOfLog(l) : null;
            return (
              <td key={id} className={'mono cell-muted' + (canPivot && pe ? ' lt-pivot' : '')}
                  title={pod || uiT('ui.m.noK8sPodNameKubernetesPod')}>
                {pe ? pivotCell(pe.key, pe.value, truncMid(pod, 22)) : '—'}
              </td>
            );
          }
          // Arbitrary mapping field (added from the fields panel):
          // attributes win over resource attributes — same precedence
          // the expanded row's kv-tables imply (attrs listed first).
          const v = (l.attributes ?? {})[id] ?? (l.resourceAttributes ?? {})[id] ?? '';
          return (
            <td key={id} className={'mono cell-muted' + (canPivot && v ? ' lt-pivot' : '')}
                title={v || uiT('ui.m.noAttributeOnThisLog', { a: id })}>
              {v ? pivotCell(id, v, v) : '—'}
            </td>
          );
        })}
        {!hideTraceColumn && (
          <td className="mono">
            {renderTrace ? (l.traceId ? renderTrace(l) : '—') : l.traceId ? (
              <>
                {/* v0.8.332 (pivot Phase 3) — log→trace pivot ?span= ile
                    çekmeceyi açıyordu. v0.10.352 (operatör): "trace açılırken
                    direkt drawer da açılıyor, bunu istemiyoruz" — link artık
                    yalnız trace'e gider; span çekmecesi operatörün tıkına kalır. */}
                <Link to={traceHref(l.traceId)}
                  onClick={e => e.stopPropagation()}>
                  {l.traceId.slice(0, 8)}…
                </Link>
                <CopyButton value={l.traceId} title={uiT('ui.m.copyTraceId')} />
                {/* v0.5.399 — peek button. Opens an inline drawer
                    with the trace summary + sibling logs without
                    leaving /logs. The "open full trace" link
                    above stays for the operator who wants the
                    proper waterfall surface. */}
                {onTracePeek && (
                  <IconButton variant="bare" size="xs" className="ib-accent"
                    onClick={e => { e.stopPropagation(); onTracePeek(l.traceId); }}
                    // v0.10.926 — Tooltip (pivot ⊕/⊖ ile aynı; satır hover'ı zemin tonu).
                    tooltip={uiT('ui.m.peekTraceInlineSummarySiblingLogs')}
                    aria-label={uiT('ui.m.peekTraceInline')}
                    style={{ marginLeft: 4 }}
                    icon="👁" />
                )}
              </>
            ) : '—'}
          </td>
        )}
      </tr>
      {expanded && (
        <tr>
          {/* v0.9.990 (D7.2) — `--bg0` → `--bg2`. Açılan belge satırı bir
              İÇ KUTU: kabı `.table-wrap` (D1'den beri `--bg1`), yani
              sayfa-zemini tokeni burada üç temada üç ayrı anlam taşıyordu
              (dark'ta tablodan koyu, light'ta tablodan AÇIK, redhat'te
              tablodan koyu). `--bg2` uygulamanın "iç kutu / hover"
              kademesi — `.vt-scroll thead th` ve `.empty code` ile aynı.
              v0.10.945 — `row-detail` DEĞİL: dolgu 10px 20px, üst çizgi yok. */}
          <td colSpan={cols} style={{ background: 'var(--bg2)', padding: '10px 20px' }}>
            {/* Doc viewer tabs (Discover revamp 7/7): Table keeps
                the classic anatomy (pretty body + kv-tables with
                ⊕/⊖); JSON is the whole record pretty-printed with
                a copy button. The trace deep-link (extraExpanded)
                and ±50-context actions sit right of the tab strip
                so they're reachable from either tab. */}
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10, marginBottom: 8 }}>
              <TabStrip ariaLabel={t('logs.x.recordView', lang)} value={docTab} onChange={setDocTab} stopPropagation
                tabs={[{ key: 'table', label: uiT('ui.m.table') }, { key: 'json', label: 'JSON' }]} />
              {discover && docTab === 'table' && <LogFieldSearch value={needle} onChange={setNeedle} />}
              <div style={{ flex: 1 }} />
              {/* span-event / Oracle satırı logstore'da yok → çevresi okunamaz, düğme yok. */}
              {onContextOpen && !l.origin && <ContextOpenButton l={l} onOpen={onContextOpen} />}
              {/* v0.10.1291 — ✨ satırı açıkla (sunucu logstore'dan yeniden okur);
                  span-event / Oracle satırları logstore'da yok → buton yok.
                  v0.10.1512 (operatör: "buradaki ask cosre gerek yok") — trace
                  bağlamında (hideTraceColumn: trace sayfası, kiosk, public) yok:
                  sayfanın kendi "CoSRE'ye sor"u trace'i zaten kapsar. */}
              {!l.origin && !hideTraceColumn && <LogLineExplain l={l} />}
              {/* v0.9.1248 — kalıcı doküman linki (Kibana artığı): yalnız
                  /logs geçirir; ts+id çifti mevcut context ucuyla çözülür. */}
              {permalink && (
                <CopyButton value={permalink(l)}
                  title={t('logs.x.permalink', lang)} />
              )}
              {extraExpanded && extraExpanded(l)}
            </div>
            {docTab === 'table' ? (
              <>
                {/* v0.5.323 — if the body looks like JSON (starts
                    with `{` or `[`), pretty-print with 2-space
                    indent. Falls back to raw body on parse error so
                    stack traces / free-form messages keep their
                    original formatting. */}
                <pre style={{
                  fontSize: 12, whiteSpace: 'pre-wrap',
                  overflowWrap: 'anywhere', color: 'var(--text)',
                  marginBottom: attrs.length ? 8 : 0,
                }}>
                  {/* v0.9.1215 — vurgu artık genişletilmiş gövdede de
                      (mesaj hücresiyle aynı yardımcı + aynı 4KB tarama
                      tavanı; saf istemci işi). */}
                  {highlightTerms && highlightTerms.length > 0
                    ? highlightSegments(prettyMaybe(l.body), highlightTerms).map((seg, i) =>
                        seg.hl ? <mark key={i}>{seg.text}</mark> : <span key={i}>{seg.text}</span>)
                    : prettyMaybe(l.body)}
                </pre>
                {/* v0.10.945 (tablo standardı T1) — öznitelikler KeyValue. Detay
                    hücresi `tbody td` tabanından nowrap miras bırakır; etiket
                    sarabilsin (240px sütun) diye liste `normal`e döner. */}
                {(attrs.length > 0 || discover) && (
                  <KeyValue labelWidth="wide" style={{ whiteSpace: 'normal' }}>
                    {discover && <KeyValueRow k="@timestamp" v={tsLongMs(l.timestamp)} title={String(l.timestamp)} mono />}
                    {core.map(([k, v]) => {
                      // Gösterilen ad indekste olmayabilir: süzgeç gerçek alan ve ham değerle yazılır.
                      const f = coreFieldFilter(l, k);
                      return (
                        <KvRow key={`core:${k}`} k={k} v={v} colId={CORE_COLUMN[k] ?? null}
                          onAdd={f && onFilterAdd ? () => onFilterAdd(f.key, f.value) : undefined}
                          onExclude={f && onFilterExclude ? () => onFilterExclude(f.key, f.value) : undefined}
                          onExists={f && onFieldExists ? () => onFieldExists(f.key) : undefined}
                          onToggleCol={onToggleColumn} isCol={colIds.includes(CORE_COLUMN[k] ?? '')} />
                      );
                    })}
                    {attrs.map(([k, v]) => (
                      <KvRow key={k} k={k} v={String(v)}
                        onAdd={onFilterAdd} onExclude={onFilterExclude} onExists={onFieldExists}
                        onToggleCol={onToggleColumn} isCol={colIds.includes(logColumnIdOf(k))} />
                    ))}
                  </KeyValue>
                )}
                {discover && needle.trim() !== '' && core.length === 0 && attrs.length === 0 && res.length === 0 && (
                  <div role="status" className="cell-muted">{tf('logs.x.noFieldMatch', lang, { needle })}</div>
                )}
                {res.length > 0 && (
                  <details open={discover || undefined} style={{ marginTop: 6 }}>
                    <summary style={{ cursor: 'pointer', fontSize: 11, color: 'var(--text2)' }}>
                      Resource ({res.length})
                    </summary>
                    <KeyValue labelWidth="wide" style={{ whiteSpace: 'normal' }}>
                      {res.map(([k, v]) => (
                        <KvRow key={k} k={k} v={String(v)}
                          onAdd={onFilterAdd} onExclude={onFilterExclude} onExists={onFieldExists}
                          onToggleCol={onToggleColumn} isCol={colIds.includes(logColumnIdOf(k))} />
                      ))}
                    </KeyValue>
                  </details>
                )}
              </>
            ) : (() => {
              // Whole record as JSON — the wire shape, so what the
              // operator copies is exactly what the API returned.
              const json = JSON.stringify(l, null, 2);
              return (
                <div style={{ position: 'relative' }}>
                  <div style={{ position: 'absolute', top: 2, right: 2 }}>
                    <CopyButton value={json} title={uiT('ui.m.copyJsonDocument')} />
                  </div>
                  <pre style={{
                    fontSize: 12, whiteSpace: 'pre-wrap',
                    overflowWrap: 'anywhere', color: 'var(--text)',
                    background: 'var(--bg1)', border: '1px solid var(--border)',
                    borderRadius: 6, padding: '8px 10px',
                  }}>
                    {json}
                  </pre>
                </div>
              );
            })()}
          </td>
        </tr>
      )}
    </>
  );
}
