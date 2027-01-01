import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';
import { useOperatorEvents } from '@/lib/queries/events';
import { ErrRate } from '@/components/coremetry/ErrRate';
import { usePivotCtx, withPivotCtx } from '@/lib/pivotContext';
import { useEffect, useMemo, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { trendSparkWidth, nextOpDetail } from './operationsTableLayout';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { Button } from '@/components/ui/Button';
import { SegmentedControl } from '@/components/ui';
import { Sparkline } from '@/components/Sparkline';
import { TrendSpark } from '@/components/TrendSpark'; // v0.10.697
import { MultiLineChart } from '@/components/MultiLineChart';
import { EventMarkers } from '@/components/EventMarkers';
import { fmtNum, timeRangeToNs, rowClickHandlers } from '@/lib/utils';
import { fmtSmart } from '@/lib/chartFmt';
import { sparkBucketWindow, fmtBucketWindow, sparkGridWindow } from '@/lib/sparkline';
import { aggregateTrend, operationSeries, settleOperation } from './operationTrend';
import { encodeFilters, encodeRange, buildQuery } from '@/lib/urlState';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import type { DataTableColumn } from '@/lib/dataTable';
import { opDisplayName } from '@/lib/opDisplayName';
import type { TimeRange, OperationRow, SpanMetricSeries, SpanAgg } from '@/lib/types';
import { opRowKey, opTraceFilters } from './operationRoutes';
import { operationCardHref, operationRowOpCardRef } from '../endpoints/links'; // v0.10.1491
import { t, tf, useLang, type Lang, uiT } from '@/lib/i18n';
import { ScopeNote } from './ScopeNote';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { multiplier } from '@/lib/format/number';
import type { OperationChanges } from './operationChanges';

// OperationsTable — per-operation aggregate (count / err / avg / p50 /
// p95 / p99 / apdex). Click an operation to drill into Traces with
// the service + operation name pre-filtered. Sortable; aggregate
// "All" row at the top mirrors the services page so totals are visible
// without scrolling.
//
// v0.7.54 — adopted the shared sortable + resizable table primitive
// (useDataTable / DataTableHead / DataTableColgroup). The bespoke
// OpSortKey state + OpSortTh header + manual .sort() were replaced by
// the OP_COLS column defs below; client-side FILTER (name substring)
// stays and feeds the hook as `rows`. Default sort preserved: impact
// desc (Elastic-APM's heaviest-cumulative-consumer first). Trend /
// P50 / P95 stay non-sortable (no sortValue) — they had no sort before.
// Split out of the Service.tsx monolith (v0.8.252 refactor) verbatim.
function impactOf(r: OperationRow): number {
  return r.avgDurationMs * r.spanCount;
}

// Elastic-APM's "Impact" = avg_duration × count. Surfaces the
// heaviest cumulative consumers — the operation that's slow OR
// runs a lot. A 5ms operation called 100k times shows up; a
// once-an-hour 30s job doesn't. Default sort so the top of the
// table answers "what should I optimise first" without the
// operator combining columns by eye.

// v0.9.347 — hangi metriğin sparkline'ına basıldığı; detay onunla açılır.
export type OpMetricKey = 'calls' | 'errors' | 'p99';

// Üç mini sparkline tek hücrede; her biri kendi tıklama hedefi.
// v0.9.498 — Trend hücresindeki üç serinin KİMLİK renkleri. Renk metriği
// gösterir, şiddeti değil: aynı seri tablonun her satırında aynı renktir,
// yoksa göz "gri = calls" eşlemesini kuramaz. Şiddet sinyali zaten iki
// yerde var — Err% rozeti ve errors serisinin kendisi.
// Uygulamanın chart-serisi token'ları (globals.css), üç temada da tanımlı.
// v0.9.501 — mini grafik genişliği. Varsayılan 80 üçlü hücrede dardı
// (3×80 = 240px, kolon ekranda ~435px'e geriliyor) ve aradaki fark tek
// bir boşluk olarak görünüyordu. 110 + space-between: içerik kolonun
// çoğunu doldurur, kalan pay üç grafiğin ARASINA eşit dağılır —
// metrikler ayrışır, boşluk kasıtlı durur.
const TREND_W = 160; // v0.10.697 — tek geniş trend grafiği

const TREND_C = {
  calls:  'var(--text3)',
  errors: 'var(--err)',
  p99:    'var(--trend-p99)', // v0.10.2153 — TrendSpark SERIES_C ile aynı
} as const;


// v0.10.1023 — satırın gösterim metni: çıplak fiil + rota ("GET /metrics"),
// Traces listesinin opDisplayName'iyle aynı. Ad sıralaması ve süzgeç de bunu
// okur (operatör ekranda ne görüyorsa onu yazar / sıralar); ham satırda
// route yok → ad aynen.
const opText = (r: OperationRow) => opDisplayName(r.name, r.route);

// `label` katalog anahtarı; opColsFor(lang) çevirir (Trend / P50 / P99 aynen kalır).
const OP_COLS: DataTableColumn<OperationRow>[] = [
  // v0.10.1179 (operatör, prod: "operation isminden sonra çok büyük boşluk") —
  // artan genişliği Operation DEĞİL Trend emer (grafik kolona yayılır, aşağıda
  // trendW); Operation sabit genişlikte, uzun ad kırpılır (title tam ad).
  // v0.10.2153 (operatör: "trend kolonu çok yer kaplıyor, daha dar olabilir") — karar
  // tersine döndü: Trend sabit 220 px, artan genişliği yine Operation emer (uzun adlar
  // kırpılmadan görünür). Trend elle genişletilirse grafik kolona yayılmayı sürdürür.
  { id: 'name',      label: 'opsT.col.op', sortValue: r => opText(r),         naturalDir: 'asc', width: 420, minWidth: 220, flex: true },
  // v0.9.347 — Trend hücresi ÜÇE bölündü (calls · errors · p99).
  //
  // Operatör: "doğrudan sparkline olarak göstersek ve üzerine tıklayınca
  // direkt o metriğe baksak". Eskiden tek bir calls sparkline'ı vardı ve
  // üç metriği görmenin tek yolu modalı açmaktı — yani hangi satırda errors
  // tümseği olduğunu görmek için satırları TEK TEK açman gerekiyordu.
  //
  // Diğer kolonların hiçbiri değişmedi: v0.9.61'de operations tablosunda bir
  // düzen değişikliği canlıda reddedildi (v0.9.67 revert), o yüzden bu sürüm
  // yalnız mevcut Trend hücresini genişletiyor.
  // v0.9.498 — 190px üç sparkline'a yetmiyordu (3×80 + boşluk ≈ 250) ve
  // hangisinin hangi metrik olduğunu söyleyen hiçbir şey yoktu. Genişlik
  // gerçek içeriğe çekildi, her mini grafiğe renk lekesi + etiket eklendi.
  { id: 'trend',     label: 'Trend',     width: 220, minWidth: 160 },
  { id: 'impact',    label: 'opsT.impact', sortValue: r => impactOf(r),       numeric: true,      width: 118 },
  // v0.10.1179 — süre kolonları "1234.5ms" ve başlık + sıralama oku sığsın diye genişledi (kırpılıyordu).
  { id: 'spanCount', label: 'opsT.calls', sortValue: r => r.spanCount,       numeric: true,      width: 104 },
  // v0.10.2153 (operatör: "avg ile err% yer değiştirsin") — Avg önce, Err % sonra.
  { id: 'avg',       label: 'opsT.avg',  sortValue: r => r.avgDurationMs,   numeric: true,      width: 100 },
  { id: 'errorRate', label: 'err.col.span', sortValue: r => r.errorRate,       numeric: true,      width: 104 },
  { id: 'p50',       label: 'P50',       numeric: true,                     width: 100 },
  // v0.10.2153 (operatör: "p95 gerek yok") — P95 kolonu kalktı; sıra Operation · Trend · Impact · Calls · Avg · Err % · P50 · P99.
  { id: 'p99',       label: 'P99',       sortValue: r => r.p99DurationMs,   numeric: true,      width: 100 },
  // v0.9.69 — Apdex kolonu operatör isteğiyle kalktı (klasik düzen
  // korunur, yalnız bu kolon eksik); skor detay modalında yaşamaya
  // devam edebilir gerekirse.
];
const opColsFor = (lang: Lang) => OP_COLS.map(c => ({ ...c, label: t(c.label, lang) }));

export function OperationsTable({ service, rows: rawRows, range, preset, onWiden, normalized, onToggleNormalized, splitVerbs = 0, onZoom, onZoomReset, loading, error, limit, changes }: {
  /** Önceki döneme göre belirgin değişen satırların işaretleri (operationChanges). */
  changes?: OperationChanges;
  service: string;
  // Yeni görünüm (entityTrio): Genel kartında sıralı ilk N satır; verilmezse hepsi.
  limit?: number;
  rows: OperationRow[];
  range: TimeRange;
  // v0.10.1023 — rotalarına bölünen çıplak HTTP fiili satırı sayısı
  // (operationRoutes.expandBareVerbRows); >0 iken sayaç metni bunu söyler.
  splitVerbs?: number;
  // Madde 4 sweep — modal RED grafiklerinin drag-zoom'u sayfa range'ine
  // (Service.tsx handleZoom), çift-tık geri-yığınına (handleZoomReset).
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  // v0.5.292 — when the table comes back empty (typically
  // because the user's 15m default window had no traffic),
  // surface a one-click "widen to 1h" CTA rather than the
  // bare "no operations" message. preset is read to scope
  // the suggestion ("widen to 1h" only makes sense on short
  // windows; on a 7d range, empty really means empty).
  preset?: string;
  onWiden?: () => void;
  // group_id rel C — Raw ⇄ Normalized toggle. normalized reflects
  // the current mode; onToggleNormalized flips it (the parent owns
  // the fetch). loading covers the normalized refetch so the table
  // shows a Spinner instead of flashing the previous mode's rows.
  normalized: boolean;
  onToggleNormalized: (v: boolean) => void;
  loading: boolean;
  // v0.10.2721 — okunamadı: "operasyon görülmedi" / "trafik yok" yerine bu metin.
  error?: string;
}) {
  const lang = useLang();
  const pctx = usePivotCtx(); // v0.10.1233 — env + cluster pivotlara taşınır
  // v0.10.2717 — eksik son dilim hiçbir trendde çizilmez (hücre, "All", satır altı grafik).
  const rows = useMemo(() => rawRows.map(settleOperation), [rawRows]);
  // v0.5.374 — client-side filter. At 500+ operations on a
  // monolith service the scroll-then-eyeball loop fails;
  // typing narrows live with no server round-trip.
  // v0.10.2436 — ?op= süzgeci tohumlar: satırın "bu operasyona süz" ikonu ve
  // eski `?tab=details&op=X` derin linki (Service.tsx Operations'a çevirir)
  // tabloyu o operasyona süzülü açar. Operatör süzgeci değiştirince ?op=
  // düşer (URL ile kutu çelişmesin; replace).
  const [searchParams, setSearchParams] = useSearchParams();
  const opParam = searchParams.get('op') ?? '';
  const [filter, setFilterState] = useState(opParam);
  const [seenOp, setSeenOp] = useState(opParam);
  if (opParam !== seenOp) {
    setSeenOp(opParam);
    if (opParam) setFilterState(opParam);
  }
  const setFilter = (v: string) => {
    setFilterState(v);
    if (opParam && v !== opParam) {
      setSearchParams(prev => { const p = new URLSearchParams(prev); p.delete('op'); return p; }, { replace: true });
    }
  };
  const navigate = useNavigate();
  // Filter input ref — wired into useDataTable's searchRef so the
  // app-wide "/" shortcut focuses it (UX#4 keyboard nav).
  const searchRef = useRef<HTMLInputElement>(null);
  // v0.9.1212 (operatör-bildirimi: "sayfa sağa sığmıyor expand edince") —
  // tablo kendi kabında yatay kaydırıyor (.table-wrap overflow-x) ama
  // genişletilmiş detay satırı colSpan'la TABLONUN tam genişliğine
  // (~1100px+) yayılıyordu: P99 karosunu görmek için sağa kaydırıp sol
  // yarıyı kaybediyordun. Çözüm: panel, kabın GÖRÜNÜR penceresine
  // yapışır (sticky left:0) ve genişliği kabın ölçülen clientWidth'i —
  // üç karo daima görünür alana sığar, tabloyu kaydırmak paneli oynatmaz.
  const wrapRef = useRef<HTMLDivElement>(null);
  const [wrapW, setWrapW] = useState(0);
  useEffect(() => {
    const el = wrapRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const update = () => setWrapW(el.clientWidth);
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  // v0.5.392 — per-row metric drill-in. Clicking the sparkline
  // v0.9.347 — artık satır ALTINDA açılıyor (eskiden Modal). Üç senkron
  // uPlot grafiği aynı (calls, errors,
  // p99) for the same (service, op) tuple. Same pattern the
  // endpoints page uses; here it pulls from the row's stored
  // sparkline + companion errors/p99 sparklines added in the
  // same release.
  const [opDetail, setOpDetail] = useState<OperationRow | null>(null);
  // v0.10.1179 — trend grafiği kolonun genişliğine yayılır (kolon artanı emer).
  const [trendW, setTrendW] = useState(TREND_W);
  const trendHeadRef = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const th = trendHeadRef.current?.closest('th');
    if (!th || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => setTrendW(trendSparkWidth(th.clientWidth)));
    ro.observe(th);
    return () => ro.disconnect();
  }, []);
  // v0.9.347 — tıklanan sparkline hangi metrikse detay onunla açılıyor.
  const [opFocus, setOpFocus] = useState<OpMetricKey>('calls');

  // v0.9.206 review-fix — modal satırının MEVCUT range'e ait taze
  // kopyası. Modal içinden zoom sayfa range'ini yeniden yazınca op
  // taze rows'tan düşebilir (top-N cutoff / zoom diliminde span yok);
  // o durumda bayat opDetail satırına sessiz geri düşmek, seri
  // memo'sunun ESKİ pencere bucket'larını timeRangeToNs(range) ile
  // YENİ eksene yaymasıydı (yanlış zamanlara çizilen değerler, YENİ
  // pencerenin EventMarkers'ıyla yan yana). Kimlik/başlık bayat
  // satırdan kalabilir; time-series üretimini modal opIsStale ile keser.
  // v0.10.1023 — kimlik opRowKey (ad + rota): bölünmüş GET satırları aynı adı paylaşır.
  const freshOpRow = opDetail ? rows.find(x => opRowKey(x) === opRowKey(opDetail)) : undefined;

  // v0.5.313 — Operator-reported: drill-down used to land on
  // /traces (familiar view with the trace list + aggregate
  // tabs). Recent refactor pushed it to /explore which the
  // operator finds less direct. Reverted to /traces with the
  // service pre-selected and the operation name as the search
  // term. /traces' free-text search matches span name out of
  // the box, so an operation like "POST /payment" lands on
  // exactly the traces that touched it.
  // v0.5.317 — Operator-reported: prior link landed on the
  // Aggregated tab (default) where filter+search produced no
  // results, and rootOnly defaulted ON, hiding partial traces.
  // Now: explicit ?view=list&rootOnly=false so the operator
  // lands on the list view with every matching trace visible.
  // v0.10.1023 — satırı alır: bölünmüş çıplak fiil satırı `name = GET`'in
  // yanında `http.route = /metrics` (artık satırda `http.route NOT EXISTS`)
  // taşır, yoksa Traces o fiilin TÜM rotalarını listelerdi. Ham satırda çip
  // listesi bugünküyle aynı (yalnız ad).
  // v0.10.1115 — Normalized kipte satır bir op_group ŞEKLİ: çip `op_group =`
  // (`name = <şekil>` hiçbir span adına eşit değildi → boş liste).
  const opHref = (op: OperationRow) => withPivotCtx(
    `/traces?service=${encodeURIComponent(service)}&filters=${encodeURIComponent(encodeFilters(opTraceFilters(op, !!op.splitResidual, normalized)))}&range=${encodeURIComponent(encodeRange(range))}&view=list&rootOnly=false`,
    pctx, { carry: ['env', 'cluster'] }); // v0.8.488 — kesin isim filtresi (search değil)

  // v0.8.416 (Tempo-parity T4) → v0.10.2436: Metrics sekmesinde operasyon
  // kapsamlı bölüm kalmadı (Latency heatmap kalktı); ikon artık bu sekmeyi o
  // operasyona süzer (?op=, URL kaynak; mevcut parametreler korunur).
  const opFilterSearch = (op: string) => {
    const p = new URLSearchParams(searchParams);
    p.set('tab', 'operations');
    p.set('op', op);
    return `?${p.toString()}`;
  };

  // v0.10.1491 — satır eylemi "Operasyon kartı": /endpoint#opcard (çağrı
  // ağacı). Kimlik: rota varsa rota, yoksa span adı + entry=rpc; Normalized
  // ve rotasız artık satırda yok (operationRowOpCardRef). env/cluster taşınır.
  const opCardHref = (op: OperationRow) => {
    const ref = operationRowOpCardRef(service, op, normalized);
    return ref ? withPivotCtx(operationCardHref(ref, { range: encodeRange(range) }), pctx, { carry: ['env', 'cluster'] }) : null;
  };

  // v0.5.374 — client-side filter. Case-insensitive substring
  // match on the operation name, same idiom as the /endpoints
  // page filter. The shared table primitive (useDataTable below)
  // owns the SORT half; we feed it this filtered array as `rows`.
  // v0.10.1023 — gösterim metni üzerinde ("GET /metrics" yazınca bölünmüş satır bulunur).
  const filtered = useMemo(() => {
    const trimmed = filter.trim().toLowerCase();
    return trimmed ? rows.filter(r => opText(r).toLowerCase().includes(trimmed)) : rows;
  }, [rows, filter]);

  // Same weighted-aggregate scheme as the services page totals row:
  // sum spans/errs, weight avg/apdex by span count, take max for p99.
  const agg = useMemo(() => {
    if (rows.length === 0) return null;
    let totalSpans = 0, totalErrs = 0, wAvg = 0, wApdex = 0, maxP99 = 0;
    for (const r of rows) {
      totalSpans += r.spanCount;
      totalErrs += r.errorCount;
      wAvg += r.avgDurationMs * r.spanCount;
      wApdex += (r.apdex ?? 0) * r.spanCount;
      if (r.p99DurationMs > maxP99) maxP99 = r.p99DurationMs;
    }
    return {
      spans: totalSpans, errs: totalErrs,
      errorRate: totalSpans > 0 ? (totalErrs / totalSpans) * 100 : 0,
      avgMs: totalSpans > 0 ? wAvg / totalSpans : 0,
      p99Ms: maxP99,
      apdex: totalSpans > 0 ? wApdex / totalSpans : 0,
    };
  }, [rows]);

  // "All" satırının trendi: dilim dilim toplam çağrı / hata, en yüksek p99
  // (satırın P99 kolonuyla aynı anlam). Hesap operationTrend.aggregateTrend.
  const agTrend = useMemo(() => aggregateTrend(rows), [rows]);

  // v0.10.1059 (operatör, prod: "üzerine gelince bir şey çıkıyor ama
  // anlaşılmıyor") — Trend okuması kovanın SAATİNİ söyler. v0.10.2717 — saat
  // sunucunun ızgarasından (sparkGridWindow); ızgarasız yanıtta seçili pencere.
  // timeRangeToNs yalnız memo içinde (CLAUDE.md, v0.5.184).
  const trendWin = useMemo(() => {
    const { from, to } = timeRangeToNs(range);
    return { fromMs: from / 1e6, toMs: to / 1e6 };
  }, [range]);

  const aggWin = sparkGridWindow(agTrend.grid, agTrend.calls.length, trendWin);

  // Shared sortable + resizable table primitive (v0.7.54). Feed the
  // FILTERED rows so sorting acts on what's visible; default sort
  // preserved as impact desc. Hook is unconditional + above the
  // empty-state early return (rules-of-hooks).
  // v0.7.x — app-wide keyboard nav (UX#4). onOpen drills the selected
  // operation into /traces (service + name pre-filtered, same as the row
  // Link's opHref); searchRef binds "/" to focus the filter input; j/k move
  // the row selection and Enter/o open. dt.rowProps(i) on each <tr> paints
  // the .row-selected accent + the data-row-idx the auto-scroll needs.
  // 2026-12-19 (audit S4, D1 a) — hata sütunu kaynağını yazar (span payı, 4xx dahil).
  const opCols = useMemo(() => opColsFor(lang), [lang]);
  const dt = useDataTable<OperationRow>({
    storageKey: 'service-operations',
    columns: opCols,
    rows: filtered,
    initialSort: { id: 'impact', dir: 'desc' },
    onOpen: (op) => navigate(opHref(op)),
    searchRef,
  });

  // group_id rel C — the Raw ⇄ Normalized toggle + helper caption.
  // Rendered above EVERY state (loading / empty / populated) so the
  // operator can always flip back to raw — never trap them in a
  // normalized-empty view with no escape. Reuses a shared ui/ atom
  // (the v0.7.54 one-design-language rule); no hand-rolled button
  // styles. Viewer SEES the toggle — read-only data, no gating.
  // v0.10.928 — seçim secondary/ghost farkıyla kodlanıyordu; dolgusuz
  // secondary'de bu yalnız "kenarlık var" farkına iniyordu. Tek seçim →
  // SegmentedControl (radiogroup, accent seçili).
  // v0.10.1336 — data-tour="ops-normalized": rehberli tur adım 3 (Impact sütunu gizliyse yedek hedef).
  const modeToggle = (
    <div data-tour="ops-normalized" style={{ display: 'flex', alignItems: 'center', gap: 10, marginLeft: 'auto' }}>
      <SegmentedControl size="sm" aria-label={t('opsT.namesAria', lang)}
        value={normalized ? 'normalized' : 'raw'}
        onChange={v => onToggleNormalized(v === 'normalized')}
        options={[
          { value: 'raw', label: t('opsT.raw', lang), title: t('opsT.rawTip', lang) },
          { value: 'normalized', label: t('opsT.norm', lang),
            title: t('opsT.normTip', lang) },
        ]} />
      <span style={{ fontSize: 'var(--fs-xs)', color: 'var(--text3)', maxWidth: 320, lineHeight: 1.3 }}>
        {t('opsT.normHelp', lang)} <code>GET /users/:id</code>
      </span>
    </div>
  );

  // v0.10.967 — tablo standardı dilim 5 (T12 + P-1, recipe P3): üç erken
  // dönüş (Spinner / normalize-boş / kısa-pencere önerisi) tablonun İÇİNE
  // taşındı; başlık + Raw⇄Normalized anahtarı eskisi gibi HER durumda
  // üstte, sütun başlıkları artık onlarla birlikte durur. Sıra aynı:
  // `loading` (normalize yeniden çekimi) satırlardan önce gelir — önceki
  // kipin satırları yanıp sönmesin (group_id rel C). Kısa-pencere önerisi
  // mesajda, "Widen to last 1h" CTA'sı detail yuvasında (P-1); düğme
  // gidince (pencere genişledi) odak tablonun kabına döner. Süzgeç
  // hepsini elediyse "eşleşme yok" + Filtreleri temizle (eskiden yalnız
  // "All" satırı kalıyordu, hiçbir şey söylenmiyordu).
  const isShortWindow = !!preset && ['5m', '10m', '15m', '30m'].includes(preset);
  const showRows = !loading && filtered.length > 0;
  const tableState: Omit<DataTableStateProps<OperationRow>, 'dt'> =
    loading ? { kind: 'loading' }
    : error && rows.length === 0 ? { kind: 'error', message: error }
    : rows.length === 0 ? (
      // group_id rel C — normalized-empty is a DIFFERENT story than
      // raw-empty: it's not "no traffic", it's "no op_group shapes in
      // this window yet" (forward-only — grouping starts with newly-
      // ingested spans, so old windows legitimately have none). The
      // toggle stays visible above so the operator flips back to raw.
      normalized ? {
        kind: 'empty',
        message: t('ops.emptyNorm', lang),
      }
      // v0.5.292 — short-window (≤30 min) default hits "no traffic"
      // often enough that operators reported the page as broken: a
      // one-click widen-to-1h instead of the bare-empty message. Wider
      // windows keep the plain empty state ("no ops in 24h" is "no ops").
      : isShortWindow ? {
        kind: 'empty',
        message: tf('ops.emptyShort', lang, { p: preset, svc: service }),
        detail: onWiden && <Button variant="primary" onClick={onWiden}>{t('ops.widen', lang)}</Button>,
      }
      : { kind: 'empty', message: t('ops.empty', lang) }
    )
    : { kind: 'no-match', onClearFilters: () => setFilter(''), returnFocusRef: searchRef };

  return (
    <div style={{ marginTop: 'var(--ops-mt, 18px)' }}>
      <div style={{ marginBottom: 6, display: 'flex', alignItems: 'center', gap: 8 }}>
        <h3 style={{ fontSize: 13, fontWeight: 700 }}>⊙ {t('tab.operations', lang)}</h3>
        <ScopeNote cluster={pctx.cluster} />{/* ortama daralır, cluster'a daralmaz */}
        {modeToggle}
      </div>
      {/* v0.10.967 — sayaç + süzgeç kutusu eskisi gibi yalnız veri varken
          (yüklenirken / boşken "0 distinct span names" okunmasın). */}
      {!loading && rows.length > 0 && (
        <div style={{ marginBottom: 6, display: 'flex', alignItems: 'baseline', gap: 8 }}>
          {/* 2026-12-27 (operatör: "filtre en sağda çıkıyor") — süzgeç solda, sayaç arkasında. */}
          <input ref={searchRef} className="field" value={filter} onChange={e => setFilter(e.target.value)}
            placeholder={t('opsT.filterPh', lang)}
            style={{ width: 320 }} />
          <span style={{ fontSize: 'var(--fs-xs)', color: 'var(--text3)' }}>
            {normalized && <b style={{ color: 'var(--text2)' }}>{t('opsT.normPrefix', lang)}</b>}
            {/* v0.10.1023 — çıplak fiil satırları bölündüyse satırlar artık
                "farklı span adı" değil: sayaç bunu söyler. */}
            {filter.trim()
              ? tf('opsT.matching', lang, { shown: dt.sortedRows.length, total: rows.length })
              : tf(!normalized && splitVerbs > 0 ? 'opsT.countSplit' : normalized ? 'opsT.countShapes' : 'opsT.countNames',
                lang, { n: rows.length, svc: service })}
            {changes?.note && <> · {t(`opsT.cmp.${changes.note}`, lang)}</>}
          </span>
        </div>
      )}
      {/* v0.5.462 — operator-reported: the previous maxHeight:540
          inner-scroll wrapper made even a 50-op service feel
          claustrophobic. Virtualization via content-visibility:auto
          on each row (set below) handles the 500+ op perf case
          per CLAUDE.md's "tables > 100 rows" guidance, so the
          inner scroll isn't earning its keep.
          v0.7.54 — header is now the shared <DataTableHead> (sortable
          + per-column resize); fixed layout via the <colgroup> +
          dt.tableProps (table.dt). Body cell order tracks OP_COLS:
          Operation · Trend · Impact · Calls · Avg · Err% · P50 · P99. */}
      <div className="table-wrap" ref={wrapRef}>
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          {/* v0.9.498 — Trend başlığı üç serinin lejantını taşıyor. Lejant
              satırlara değil BAŞLIĞA konuyor: 79 satırda her satıra
              "CALLS ERRORS P99" yazmak kolonu gürültüye boğardı, oysa
              eşleme tablo boyunca sabit. Renk lekeleri satırdaki
              sparkline renkleriyle birebir. */}
          <DataTableHead dt={dt} renderLabel={c => c.id === 'trend' ? (
            <span ref={trendHeadRef} style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
              <span>{uiT('ui.m.trend')}</span>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontWeight: 400 }}>
                {([[t('opsT.calls', lang), TREND_C.calls], [t('opsT.errors', lang), TREND_C.errors], ['P99', TREND_C.p99]] as const).map(([lbl, col]) => (
                  <span key={lbl} style={{ display: 'inline-flex', alignItems: 'center', gap: 3, color: 'var(--text3)' }}>
                    <span aria-hidden="true" style={{
                      width: 7, height: 7, borderRadius: 1, background: col, flex: 'none',
                    }} />
                    {lbl}
                  </span>
                ))}
              </span>
            </span>
          ) : c.id === 'impact' ? (
            // v0.10.1336 — rehberli tur adım 3 çapası (Impact = avg × count sıralaması).
            <span data-tour="ops-impact-col">{c.label}</span>
          ) : c.label} />
          {/* v0.10.1336 — data-tour="ops-table": tur ilk satırı (data-row-idx="0") hedefler; agg satırında damga yok. */}
          <tbody data-tour="ops-table">
            {!showRows && <DataTableState dt={dt} {...tableState} />}
            {showRows && agg && (
              <tr className="agg-row">
                <td><span style={{ fontWeight: 700 }}>{tf('opsT.all', lang, { count: rows.length })}</span></td>
                <td>
                  {/* Aggregate trend = element-wise sum across all
                      per-operation sparklines so the "All" row
                      shows the service-wide call rate at a glance,
                      using the same window + bucket boundaries as
                      every row beneath it.
                      v0.6.13 — earlier (v0.6.10) wrapped this in a
                      /metrics link, but /metrics needs a *metric
                      name* to render and there's no natural pick
                      from a spans-aggregate sparkline, so the
                      drill landed on a blank page (operator-
                      reported). Reverted to a plain Sparkline —
                      this page is already the service detail, so
                      a self-link wouldn't help anyway. */}
                  {/* v0.10.1059 — kova okuması satırlarla AYNI biçimde (saat +
                      calls · errors · p99, SparkReadout); eski yerel <title>
                      ("bucket 3/40: …") basılmaz. Çizim değişmedi. */}
                  <Sparkline values={agTrend.calls} title={tf('opsT.allTrend', lang, { count: rows.length })}
                    readout={i => {
                      const w = sparkBucketWindow(i, agTrend.calls.length, agTrend.calls.length, aggWin.fromMs, aggWin.toMs);
                      return {
                        title: w ? fmtBucketWindow(w.startMs, w.endMs, w.stepSec) : tf('opsT.bucket', lang, { i: i + 1, total: agTrend.calls.length }),
                        rows: [
                          { label: tf('opsT.callsOf', lang, { count: rows.length }), color: TREND_C.calls, value: fmtNum(agTrend.calls[i] ?? 0) },
                          { label: t('opsT.errors', lang), color: TREND_C.errors, value: fmtNum(agTrend.errs[i] ?? 0) },
                          { label: t('opsT.p99Max', lang), color: TREND_C.p99, value: fmtSmart(agTrend.p99[i], 'ms') },
                        ],
                      };
                    }} />
                </td>
                <td className="num" style={{ fontWeight: 700 }}>
                  {duration(rows.reduce((n, r) => n + impactOf(r), 0), lang)}
                </td>
                <td className="num">{fmtNum(agg.spans)}</td>
                <td className="num">{duration(agg.avgMs, lang)}</td>
                <td className="num">
                  <ErrRate pct={agg.errorRate}>
                    {percent(agg.errorRate, lang, { from: 'pct' })}
                  </ErrRate>
                </td>
                <td className="num cell-faint">—</td>
                <td className="num">{duration(agg.p99Ms, lang)}</td>
              </tr>
            )}
            {showRows && (limit ? dt.sortedRows.slice(0, limit) : dt.sortedRows).map((op, i) => {
              // v0.9.498 — calls sparkline'ı ARTIK şiddet rengiyle
              // boyanmıyor (eski sparkColor kaldırıldı). Üç seri yan yana
              // duruyorsa renk METRİĞİ göstermeli: aynı seri her satırda
              // aynı renkte olmazsa "gri = calls" eşlemesi kurulamaz
              // ve lejant yalan söyler. Şiddet iki yerde zaten okunuyor:
              // Err% rozeti ve errors serisinin kendisi.
              // dt.rowProps(i) → data-row-idx (auto-scroll target) +
              // .row-selected accent when j/k lands here. Index tracks
              // dt.sortedRows (the agg "All" row above is NOT counted).
              const rp = dt.rowProps(i);
              const ch = changes?.of(op);
              /* v0.10.933 (tablo standardı T2) — rp'nin data-row-action işareti
                 satıra el imleci + hover veriyordu ama satırda FARE işleyicisi
                 yoktu (yalnız j/k + Enter/o). rowClickHandlers imleci gerçek
                 kılar: sol tık opHref'e, ⌘/Ctrl/orta tık yeni sekmeye (explore/
                 TracesResult deseni). İçteki Link'ler (tık + orta tık) ve trend
                 düğmesi stopPropagation — tek tık iki kez gezinmesin. */
              /* v0.10.1023 — kimlik opRowKey (ad + rota): bölünmüş GET satırları
                 aynı adı taşır. Gösterim opDisplayName (Traces listesiyle aynı
                 "GET /metrics"); bağlantılar rota çipini taşır (opHref). */
              return (
                <tr key={opRowKey(op)} {...rp}
                    {...rowClickHandlers(opHref(op), () => navigate(opHref(op)))}
                    className={[rp.className, 'cv-row'].filter(Boolean).join(' ')}>
                  <td>
                    <span className="op-name">
                    <Link
                      to={opHref(op)}
                      onClick={e => e.stopPropagation()}
                      onAuxClick={e => e.stopPropagation()}
                      style={{ fontWeight: 500 }}
                      title={normalized
                        ? tf('opsT.openShape', lang, { name: op.name })
                        : op.route
                        ? tf('opsT.openRoute', lang, { name: op.name, route: op.route })
                        : op.splitResidual
                          ? tf('opsT.openNoRoute', lang, { name: op.name })
                          : `${op.name}\n${t('opsT.open', lang)}`}
                    >{opText(op)}</Link>
                    {/* v0.8.422 — raw rows only: in Normalized mode op.name is
                        the op_group TEMPLATE ("GET /users/:id"), which matches
                        no real span name, so ?op= scoping (spanmetrics `name`
                        dim, legacy DSL, heatmap filter) would render three
                        empty panels with no hint why.
                        v0.10.1023 — bölmeden gelen satırlarda da gizli:
                        kapsamlı grafikler yalnız span adıyla daralır, "GET
                        /metrics" satırından ya da rotasız artık "GET"
                        satırından açılan panel TÜM GET'leri gösterirdi
                        (inceleme R5). Bölünmemiş ham satırda kalır. */}
                    {opCardHref(op) && (
                      <Link
                        to={opCardHref(op)!}
                        onClick={e => e.stopPropagation()}
                        onAuxClick={e => e.stopPropagation()}
                        data-testid="op-opcard-link"
                        title={t('opsT.cardTip', lang)}
                        aria-label={tf('opsT.cardAria', lang, { name: opText(op) })}
                        style={{
                          marginLeft: 8, color: 'var(--accent2)',
                          textDecoration: 'none', verticalAlign: 'middle',
                          display: 'inline-flex', fontSize: 12,
                        }}>
                        <span aria-hidden="true">⇄</span>
                      </Link>
                    )}
                    {!normalized && !op.route && !op.splitResidual && (
                      <Link
                        to={{ search: opFilterSearch(op.name) }}
                        onClick={e => e.stopPropagation()}
                        onAuxClick={e => e.stopPropagation()}
                        data-testid="op-filter-link"
                        title={t('opsT.filterTip', lang)}
                        aria-label={tf('opsT.filterAria', lang, { name: op.name })}
                        style={{
                          marginLeft: 8, color: 'var(--accent2)',
                          textDecoration: 'none', verticalAlign: 'middle',
                          display: 'inline-flex',
                        }}>
                        <svg width="13" height="13" viewBox="0 0 24 24" fill="none"
                             stroke="currentColor" strokeWidth="2" strokeLinecap="round"
                             aria-hidden="true">
                          <path d="M3 4h18l-7 8v6l-4 2v-8z" />
                        </svg>
                      </Link>
                    )}
                    </span>
                  </td>
                  {/* v0.9.501 — üç mini grafik FLEX kutuda ve eşit paylı.
                      Operatör-bildirimli: "trend ile diğer kolonlar arasında
                      çok ciddi boşluk var". Sebep table-layout:fixed'in artan
                      genişliği kolonlara ORANSAL dağıtması — kolon 330px
                      tanımlıyken ekranda ~435px'e geriliyordu, içerik 246px
                      sola yaslı kalınca kalan ~190px tek bir boşluk olarak
                      görünüyordu. Sabit içerik genişliği bunu çözmez: kolon
                      genişliği hem ekran boyuna hem operatörün elle
                      boyutlandırmasına (colWidths localStorage'da) göre
                      değişir. flex:1 ile üç grafik kolon NE GENİŞLİKTE OLURSA
                      OLSUN yayılır. */}
                  <td>
                    {/* v0.10.697 (operatör, prod: "sparkline'lar kullanışsız") — üç 30 px
                        mikro grafik yerine TEK geniş trend (TrendSpark): çubuklar çağrı,
                        kırmızı pay hata, çizgi p99, hover'da kova değerleri. Veri aynı
                        (sparkline / errorsSparkline / p99Sparkline, yeni sorgu yok). Tık:
                        modal (calls odağı; errors/p99 sekmeleri modalda). Mockup onaylı;
                        tek commit, geri alması tek adım.
                        v0.10.924 — buton bütünlüğü Faz 2: ham `.btn-bare` sarmalayıcı →
                        Button ghost xs (zeminsiz; hover'da bg2 tıklanabilirliği söyler). */}
                    {/* v0.10.1059 (operatör, prod: "üzerine gelince bir şey
                        çıkıyor ama anlaşılmıyor") — düğmenin `title`ı kalktı:
                        yarıdan kesik kova okumasının yanında ikinci, BAŞKA
                        şey söyleyen yerel ipucu açıyordu (pencere toplamları —
                        zaten satırın kendi kolonlarında). Tek okuma
                        TrendSpark'ın SparkReadout'u: kovanın saati + calls ·
                        errors · p99, son soluk satır "tıkla: grafik". Erişilebilir
                        ad aria-label'da; tık davranışı aynı. */}
                    <Button variant="ghost" size="xs" style={{ padding: '1px 2px', border: 0 }}
                      // v0.10.1179 (operatör: "tekrar basınca kapanmıyor") — aynı satıra ikinci tık kapatır.
                      onClick={e => { e.stopPropagation(); setOpFocus('calls'); setOpDetail(cur => nextOpDetail(cur, op)); }}
                      aria-expanded={!!opDetail && opRowKey(opDetail) === opRowKey(op)}
                      aria-label={tf(opDetail && opRowKey(opDetail) === opRowKey(op) ? 'opsT.trendClose' : 'opsT.trendOpen', lang, { name: opText(op) })}>
                      <TrendSpark calls={op.sparkline ?? []} errors={op.errorsSparkline ?? []} p99={op.p99Sparkline ?? []} width={trendW}
                        {...sparkGridWindow(op, op.sparkline?.length ?? 0, trendWin)} hint={t('opsT.trendHint', lang)} />
                    </Button>
                  </td>
                  <td className="num">
                    <ImpactBar value={impactOf(op)}
                               max={Math.max(...rows.map(impactOf))} />
                  </td>
                  <td className="num">{fmtNum(op.spanCount)}
                    {ch?.calls && <ChangeMark bad={!ch.calls.up}>{ch.calls.up ? '▲' : '▼'} {multiplier(ch.calls.times, lang)}</ChangeMark>}
                  </td>
                  <td className="num">{duration(op.avgDurationMs, lang)}</td>
                  <td className="num">
                    <ErrRate pct={op.errorRate}>
                      {percent(op.errorRate, lang, { from: 'pct' })}
                    </ErrRate>
                    {ch?.errorsWere !== undefined && <ChangeMark bad>{tf('opsT.was', lang, { v: percent(ch.errorsWere, lang, { from: 'pct' }) })}</ChangeMark>}
                  </td>
                  <td className="num">{duration(op.p50DurationMs, lang)}</td>
                  <td className="num">{duration(op.p99DurationMs, lang)}
                    {ch?.p99Times && <ChangeMark bad>▲ {multiplier(ch.p99Times, lang)}</ChangeMark>}
                  </td>
                </tr>
              );
            }).flatMap((rowEl, i) => {
              // v0.9.347 — detay artık MODAL değil, satırın ALTINDA.
              //
              // Modal tabloyu kapatıyordu: "errors neden yükseldi" sorusunu
              // sorarken diğer operasyonların aynı andaki hâlini göremiyordun,
              // ve kapatınca sıralama/kaydırma bağlamı gidiyordu. Genişleme
              // tabloyu yerinde bırakıyor.
              const op = dt.sortedRows[i];
              if (!opDetail || opRowKey(op) !== opRowKey(opDetail)) return [rowEl];
              return [rowEl, (
                <tr key={`${opRowKey(op)}::detail`}>
                  <td colSpan={OP_COLS.length} style={{
                    background: 'var(--bg2)', borderLeft: '2px solid var(--accent)', padding: 0,
                  }}>
                    {/* v0.9.1212 — görünür-pencere sarmalayıcısı (gerekçe
                        wrapRef bildiriminde). wrapW ölçülmeden ilk boyamada
                        genişlik sınırsız kalır ve ilk ResizeObserver
                        tick'inde oturur. */}
                    <div style={{
                      position: 'sticky', left: 0, boxSizing: 'border-box',
                      width: wrapW > 0 ? wrapW - 2 : undefined,
                    }}>
                      <OperationMetricPanel
                        service={service}
                        op={freshOpRow ?? opDetail}
                        opIsStale={!freshOpRow}
                        normalized={normalized}
                        focus={opFocus}
                        onClose={() => setOpDetail(null)}
                        range={range}
                        onZoom={onZoom}
                        onZoomReset={onZoomReset}
                      />
                    </div>
                  </td>
                </tr>
              )];
            })}
          </tbody>
        </table>
      </div>
      {/* Madde 4 sweep — zoom range'i değiştirince modal'daki satır bayat
          kalmasın: aynı operasyonun TAZE kopyası rows'tan yeniden bulunur
          (Endpoints modal deseni).
          v0.9.206 review-fix — taze kopya YOKSA grafikler bayat satırdan
          üretilmez (opIsStale); modal açık kalır, kimlik/başlık durur. */}
      {/* v0.9.347 — modal kaldırıldı; detay yukarıda satır altında
          render ediliyor. Bileşenin gövdesi (üç RED grafiği + Explore
          bağlantıları) aynen korundu, yalnız kabı değişti. */}
    </div>
  );
}

/** Hücrenin ikinci satırı: önceki eş süreli döneme göre belirgin değişim. */
function ChangeMark({ bad, children }: { bad: boolean; children: ReactNode }) {
  const lang = useLang();
  return <div data-testid="op-change" title={t('opsT.cmpTip', lang)} className={`text-xs font-semibold leading-4 ${bad ? 'cell-err' : 'cell-faint'}`}><span className="sr-only">{t('opsT.cmpTip', lang)}: </span>{children}</div>;
}

// OperationMetricPanel — v0.9.347'de OperationMetricModal'dan dönüştü.
// Aynı gövde (üç RED grafiği + Explore bağlantıları), farklı kap: Modal
// yerine tıklanan satırın ALTINDA render ediliyor, ve `focus` tıklanan
// sparkline'ın metriğini öne alıyor.
// Dışa açık (geriye uyumlu): entityTrio prototipinin operasyon tabloları aynı
// paneli satır altında aynen kullanır (işlev eşitleme 2026-11-28).
//
// Eski adıyla: opens on per-op sparkline click. Same
// three-RED-dimensions pattern as the Endpoints modal: calls,
// errors, p99 latency, drawn as full uPlot charts with a synced
// crosshair so the operator correlates spikes across all three
// at one instant. v0.5.392 — applies the metric drill-in pattern
// to /service per-operation rows so the operator gets the same
// reading affordance everywhere they see a sparkline.
export function OperationMetricPanel({
  focus,
  service, op, opIsStale, normalized = false, onClose, range, onZoom, onZoomReset,
}: {
  focus: OpMetricKey;
  service: string;
  op: OperationRow | null;
  // v0.10.1115 — Normalized kip: op.name bir op_group şekli; Traces/Explore
  // bağlantıları `op_group =` çipini taşır (opTraceFilters).
  normalized?: boolean;
  // v0.9.206 review-fix — true = op, MEVCUT range'in sonuçlarında
  // bulunamayan bayat click-time satırı. Kimlik/başlık ondan çizilir
  // ama time-series ondan ÜRETİLMEZ: seri memo'su eski pencere
  // bucket'larına yeni pencereden zaman damgası uydururdu.
  opIsStale?: boolean;
  onClose: () => void;
  range: TimeRange;
  // Madde 4 sweep — tile MLC'lerine iner (drag-zoom → sayfa range'i).
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const pctx = usePivotCtx(); // v0.10.1233
  // Madde 4 sweep — EventMarkers overlay penceresi (Endpoints MetricTile
  // emsali): deploy/incident dikey çizgileri "p99 spike deploy'dan mı"
  // sorusunu modal'dan çıkmadan yanıtlar.
  const bounds = useMemo(() => timeRangeToNs(range), [range]);
  const eventsQ = useOperatorEvents({ from: bounds.from, to: bounds.to, service: service || undefined, limit: 100 });
  const unread = unreadParts([[t('nav.events', lang), eventsQ]], lang);
  const series = useMemo(() => {
    // v0.9.206 review-fix — bayat satırdan seri fabrikasyonu yok;
    // boş seri OpMetricTile'ın "no data" boş hâlini düşürür.
    if (!op || opIsStale) return { calls: [] as SpanMetricSeries[], errors: [] as SpanMetricSeries[], p99: [] as SpanMetricSeries[] };
    const { from, to } = timeRangeToNs(range);
    return operationSeries(op, from, to);
  }, [op, opIsStale, range]);

  if (!op) return null;
  // v0.9.206 review-fix — bayat satırda boş hâl mesajı sebebi söyler.
  const emptyLabel = opIsStale
    ? t('opsT.noDataZoom', lang) : undefined;
  const peakCalls = (op.sparkline ?? []).reduce((m, v) => Math.max(m, v), 0);
  const totalErrs = (op.errorsSparkline ?? []).reduce((s, v) => s + v, 0);
  const maxP99 = (op.p99Sparkline ?? []).reduce((m, v) => Math.max(m, v), 0);
  const errCls = op.errorRate >= 5 ? 'err' : op.errorRate >= 1 ? 'warn' : '';
  // v0.8.488 — operatör-reported: drill link serbest-metin ?search=
  // taşıyordu; arama trace'in HERHANGİ bir yerinde eşleşir ve satır
  // KÖK operasyonu gösterdiğinden listeye başka POST'lar da düşüyordu.
  // Artık KESİN isim filtresi (name = "<op>") gider — yalnız bu
  // operasyonu içeren trace'ler.
  // v0.10.1023 — bölünmüş çıplak fiil satırında rota çipi de gider (opTraceFilters).
  // v0.10.1115 — Normalized kipte `op_group = <şekil>`.
  const opFilters = opTraceFilters(op, !!op.splitResidual, normalized);
  const opLabel = opDisplayName(op.name, op.route);
  const tracesHref = withPivotCtx(
    `/traces?service=${encodeURIComponent(service)}` +
    `&filters=${encodeURIComponent(encodeFilters(opFilters))}` +
    `&range=${encodeURIComponent(encodeRange(range))}` +
    `&view=list&rootOnly=false`, pctx, { carry: ['env', 'cluster'] });

  // v0.8.x — drill from this popup to /explore, operation-scoped.
  // Mirrors the v0.6.55 /services sparkline→/explore pattern
  // (Services.tsx goToExplore) but carries TWO filters: the service
  // pin AND the span name, so the operator lands on the exact metric
  // chart for THIS (service, operation) tuple with the clicked
  // aggregation preselected (Calls→rate, Errors→error_rate, P99→p99).
  // We reuse the SAME legacy ?result=metric URL shape that
  // urlCodec.seedFromLegacyParams decodes — extractScope lifts
  // service.name into the builder scope, `name=` stays a chip
  // (model.pinnedOperation reads it). No new URL scheme invented.
  const exploreHref = (agg: SpanAgg) => {
    const filters = encodeFilters([
      { k: 'service.name', op: '=', v: [service] },
      ...opFilters,
    ]);
    return `/explore?${buildQuery([
      ['range', encodeRange(range)],
      ['filters', filters],
      ['agg', agg],
      ['field', 'duration_ms'],
      ['result', 'metric'],
    ])}`;
  };
  // v0.9.347 — tıklanan metrik ÖNCE geliyor. Diğer ikisi yanında duruyor:
  // "errors neden yükseldi"nin cevabı çoğu zaman calls ya da p99'da, o yüzden
  // odak sıralamayı değiştiriyor ama diğerlerini gizlemiyor.
  const tiles = {
    calls: (
      <OpMetricTile key="calls" label={t('opsT.calls', lang)} big={fmtNum(op.spanCount)}
        sub={tf('opsT.peakBucket', lang, { v: fmtNum(peakCalls) })}
        series={series.calls} emptyLabel={emptyLabel}
        events={eventsQ.data} bounds={bounds} onZoom={onZoom} onZoomReset={onZoomReset} />
    ),
    errors: (
      <OpMetricTile key="errors" label={t('opsT.errors', lang)} big={fmtNum(op.errorCount)}
        sub={tf('opsT.rate', lang, { p: percent(op.errorRate, lang, { from: 'pct' }) })}
        subCls={errCls}
        series={series.errors} emptyLabel={emptyLabel}
        events={eventsQ.data} bounds={bounds} onZoom={onZoom} onZoomReset={onZoomReset} />
    ),
    p99: (
      <OpMetricTile key="p99" label={t('opsT.p99Latency', lang)}
        big={duration(op.p99DurationMs, lang)}
        sub={tf('opsT.peakAvg', lang, { peak: duration(maxP99, lang), avg: duration(op.avgDurationMs, lang) })}
        series={series.p99} unit="ms" emptyLabel={emptyLabel}
        events={eventsQ.data} bounds={bounds} onZoom={onZoom} onZoomReset={onZoomReset} />
    ),
  };
  const order: OpMetricKey[] = [focus, ...(['calls', 'errors', 'p99'] as OpMetricKey[]).filter(k => k !== focus)];

  return (
    <div style={{ padding: '12px 14px 14px' }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 10, marginBottom: 10 }}>
        <span className="mono" style={{ fontSize: 12.5 }}>
          {opLabel}
          <span style={{ color: 'var(--text3)', marginLeft: 8, fontSize: 11 }}>({service})</span>
        </span>
        <Button variant="secondary" size="sm" onClick={onClose}
          style={{ marginLeft: 'auto' }}>{t('opsT.close', lang)}</Button>
      </div>
      {unread && <QueryErrorInline {...unread} />}
      <div className="grid-3" style={{
        display: 'grid', gap: 12, marginBottom: 14,
      }}>
        {order.map(k => tiles[k])}
      </div>
      <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 14 }}>
        {t('opsT.detailHelp', lang)}
        {' '}<strong>{fmtNum(totalErrs)}</strong>.
      </div>
      <div style={{ display: 'flex', gap: 14, alignItems: 'baseline', flexWrap: 'wrap' }}>
        <Link to={tracesHref} style={{ fontSize: 12, color: 'var(--accent2)' }}>
          {t('dd.viewTraces', lang)}
        </Link>
        {/* v0.8.x — open this (service, operation) tuple in Explore,
            carrying the clicked metric's aggregation so the operator
            lands on the exact chart with the full builder toolbar.
            Mirrors the /services sparkline→/explore drill (v0.6.55),
            operation-scoped. */}
        <span style={{ fontSize: 11, color: 'var(--text3)' }}>{uiT('ui.m.explore2')}</span>
        <Link to={exploreHref('rate')} style={{ fontSize: 12, color: 'var(--accent2)' }}
          title={tf('opsT.expCalls', lang, { name: opLabel })}>
          {t('opsT.calls', lang)} →
        </Link>
        <Link to={exploreHref('error_rate')} style={{ fontSize: 12, color: 'var(--accent2)' }}
          title={tf('opsT.expErrors', lang, { name: opLabel })}>
          {t('opsT.errors', lang)} →
        </Link>
        <Link to={exploreHref('p99')} style={{ fontSize: 12, color: 'var(--accent2)' }}
          title={tf('opsT.expP99', lang, { name: opLabel })}>
          P99 →
        </Link>
      </div>
    </div>
  );
}

function OpMetricTile({
  label, big, sub, subCls, series, unit, events, bounds, emptyLabel, onZoom, onZoomReset,
}: {
  label: string; big: string; sub: string; subCls?: string;
  series: SpanMetricSeries[]; unit?: string;
  // Madde 4 sweep — EventMarkers overlay (Endpoints MetricTile emsali) +
  // drag-zoom → sayfa range'i / çift-tık → geri-yığın.
  events?: ComponentProps<typeof EventMarkers>['events']; bounds?: { from: number; to: number };
  // v0.9.206 review-fix — boş hâl mesajı override'ı (bayat-satır hâli).
  emptyLabel?: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  return (
    <div style={{
      padding: '10px 12px', border: '1px solid var(--border)',
      borderRadius: 6, background: 'var(--bg1)',
    }}>
      <div style={{ fontSize: 11, color: 'var(--text2)', marginBottom: 4 }}>{label}</div>
      <div style={{ fontSize: 22, fontWeight: 600, marginBottom: 2 }}>{big}</div>
      <div style={{
        fontSize: 11, marginBottom: 8,
        color: subCls === 'err' ? 'var(--err)' : subCls === 'warn' ? 'var(--warn)' : 'var(--text3)',
      }}>{sub}</div>
      {series.length > 0 && series[0].points.length > 0 ? (
        <div style={{ position: 'relative' }}>
          <MultiLineChart series={series} unit={unit} height={140} syncKey="op-detail"
            onZoom={onZoom} onZoomReset={onZoomReset} />
          {bounds && events && (
            <EventMarkers fromNs={bounds.from} toNs={bounds.to} events={events} />
          )}
        </div>
      ) : (
        <div style={{
          height: 140, display: 'flex', alignItems: 'center',
          justifyContent: 'center', color: 'var(--text3)', fontSize: 11,
        }}>{emptyLabel ?? t('opsT.noData', lang)}</div>
      )}
    </div>
  );
}

// ImpactBar renders a horizontal proportion bar + numeric label —
// Elastic APM's signature pattern in the transaction list. Bar
// width = row impact / max impact across the visible rows so the
// busiest operation always fills the cell. Keeps the heaviest
// cumulative consumer visually obvious without forcing the
// operator to read tabular numbers.
function ImpactBar({ value, max }: { value: number; max: number }) {
  const lang = useLang();
  const pct = max > 0 ? (value / max) * 100 : 0;
  return (
    <div style={{ position: 'relative', minWidth: 90, display: 'inline-block' }}>
      <div style={{
        position: 'absolute', inset: 0, width: `${pct}%`,
        background: 'color-mix(in oklab, var(--accent) 12%, transparent)',
        borderRadius: 3,
      }} />
      <span style={{ position: 'relative', paddingRight: 4 }}>
        {duration(value, lang)}
      </span>
    </div>
  );
}
